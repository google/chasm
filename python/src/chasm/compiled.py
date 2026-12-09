# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Static validation, and compilation of a Machine into its executable form.

`compile_machine` checks a Machine definition against the static validation
rules of spec section 8.2, and produces an immutable `CompiledMachine`:
defaults applied, templates parsed, implicit signal handlers added (spec
section 4.4) and cases in evaluation order (spec section 4.2). Validation and
compilation are one pass, so the engine runs exactly what was validated.

The rules follow the Go engine, plus spec rules it does not enforce: unique
variable names, valid static regexps, and a goto on the last case of a
C_SEQUENCE state. All problems are reported, not only the first.
"""

from collections.abc import Mapping
import dataclasses
import enum
import re
import types

from chasm import regex
from chasm.durations import format_duration_ms
from chasm.enums import CaseMode
from chasm.enums import Result
from chasm.enums import Signal
from chasm.template import Template
from chasm.template import TemplateError
from chasm.v1 import chasm_pb2

# Defaults from spec section 3.2.
DEFAULT_START_STATE = "Start"
DEFAULT_STATE_TIMEOUT_MS = 10_000
DEFAULT_GLOBAL_TIMEOUT_MS = 300_000

# The reserved terminal state.
END_STATE = "End"


class ValidationError(ValueError):
    """A Machine definition failed static validation.

    Attributes:
      problems: A description of each validation rule that was broken.
    """

    def __init__(self, problems: list[str]):
        self.problems = list(problems)
        super().__init__(
            "invalid machine:\n" + "\n".join(f"  {p}" for p in self.problems)
        )


class CaseKind(enum.Enum):
    """What a case matches."""

    SIGNAL = "signal"  # A lifecycle signal.
    ALWAYS = "always"  # No match criteria: matches once evaluated.
    REGEXP = "regexp"  # The input buffer.
    MATCH_VAR = "match_var"  # A variable's value.


# Evaluation priority of signal cases (lower first), as in the Go engine.
# Cases that do not match a signal all share one lower priority, so they keep
# their definition order (the Go engine sorts cases before assigning them
# internal signals).
_SIGNAL_PRIORITY = {
    Signal.S_GLOBAL_TIMEOUT: 1,
    Signal.S_ERROR: 2,
    Signal.S_MAX_ATTEMPTS: 3,
    Signal.S_CANCEL: 4,
    Signal.S_EOF: 5,
    Signal.S_TIMEOUT: 6,
}
_NON_SIGNAL_PRIORITY = 100


@dataclasses.dataclass(frozen=True)
class Variable:
    """A declared variable and its initial value."""

    name: str
    value: str = ""
    secret: bool = False


@dataclasses.dataclass(frozen=True)
class CompiledCase:
    """A case, ready to evaluate.

    Attributes:
      index: The position of the case in its state's definition, or -1 for an
        implicit signal handler.
      label: The case label, used in logs.
      kind: What the case matches.
      signal: The signal matched, for SIGNAL cases.
      pattern: The regexp template: `regexp` for REGEXP and MATCH_VAR cases,
        `signal_reason` for SIGNAL cases (None matches any reason).
      match_var: The variable matched, for MATCH_VAR cases.
      pre_sleep_ms: Delay before the actions.
      send: Data to send.
      post_sleep_ms: Delay after sending.
      flush: Whether to discard the input buffer.
      result: The result to set, if not R_UNKNOWN.
      result_message: The result message to set.
      log_message: A message to log.
      set_variables: Variables to set, in order, with their value templates.
      set_timeout_ms: The state timeout to apply, if not 0.
      goto: The state to go to, if any.
    """

    index: int
    label: str
    kind: CaseKind
    signal: Signal | None = None
    pattern: Template | None = None
    match_var: str = ""
    pre_sleep_ms: int = 0
    send: Template | None = None
    post_sleep_ms: int = 0
    flush: bool = False
    result: Result = Result.R_UNKNOWN
    result_message: Template | None = None
    log_message: Template | None = None
    set_variables: tuple[tuple[str, Template], ...] = ()
    set_timeout_ms: int = 0
    goto: str = ""

    @property
    def implicit(self) -> bool:
        """Whether this is an implicit signal handler (spec section 4.4)."""
        return self.index < 0

    @property
    def has_signal_reason(self) -> bool:
        """Whether this is a signal case that requires a matching reason."""
        return self.kind is CaseKind.SIGNAL and self.pattern is not None

    @property
    def priority(self) -> int:
        """The evaluation priority of the case (lower is evaluated first)."""
        if self.kind is CaseKind.SIGNAL:
            return _SIGNAL_PRIORITY.get(self.signal, _NON_SIGNAL_PRIORITY)
        return _NON_SIGNAL_PRIORITY


@dataclasses.dataclass(frozen=True)
class CompiledState:
    """A state, ready to run.

    Attributes:
      name: The state name.
      send_first: Data to send on entry.
      pre_sleep_ms: Delay on entry, before send_first.
      timeout_ms: The effective state timeout.
      mode: How the cases are matched.
      max_attempts: The consecutive match limit, or 0 for none.
      cases: The cases, including implicit handlers, in evaluation order.
    """

    name: str
    send_first: Template | None
    pre_sleep_ms: int
    timeout_ms: int
    mode: CaseMode
    max_attempts: int
    cases: tuple[CompiledCase, ...]


@dataclasses.dataclass(frozen=True)
class CompiledMachine:
    """A validated Machine, ready to run.

    Attributes:
      definition: A copy of the Machine definition that was compiled.
      name: The machine name.
      start_state: The effective initial state.
      default_timeout_ms: The effective default state timeout.
      global_timeout_ms: The effective global timeout.
      variables: The declared variables, by name, in declaration order.
      states: The states, by name, including End.
    """

    definition: chasm_pb2.Machine
    name: str
    start_state: str
    default_timeout_ms: int
    global_timeout_ms: int
    variables: Mapping[str, Variable]
    states: Mapping[str, CompiledState]


def compile_machine(machine: chasm_pb2.Machine) -> CompiledMachine:
    """Validates and compiles a Machine definition.

    Args:
      machine: The definition.

    Returns:
      The compiled machine.

    Raises:
      ValidationError: The definition breaks one or more validation rules.
    """
    compiler = _Compiler(machine)
    compiled = compiler.compile()
    if compiler.problems:
        raise ValidationError(compiler.problems)
    return compiled


def validate(machine: chasm_pb2.Machine) -> list[str]:
    """Returns the static validation problems of a Machine (empty if valid)."""
    compiler = _Compiler(machine)
    compiler.compile()
    return compiler.problems


# Named capture groups, in both the (?P<name>...) and (?<name>...) forms.
_NAMED_GROUP_RE = re.compile(r"\(\?P?<([A-Za-z_][A-Za-z0-9_]*)>")


class _Compiler:
    """Compiles one Machine, collecting validation problems."""

    def __init__(self, machine: chasm_pb2.Machine):
        self._machine = machine
        self.problems: list[str] = []
        self._variables: dict[str, Variable] = {}
        self._state_names: set[str] = set()
        self._global_ms = 0

    def _problem(self, where: str, message: str) -> None:
        self.problems.append(f"{where}: {message}" if where else message)

    def compile(self) -> CompiledMachine:
        """Compiles the machine, recording any problems in self.problems."""
        m = self._machine
        p = m.parameters
        for field in ("default_timeout_ms", "global_timeout_ms"):
            if getattr(p, field) < 0:
                self._problem("parameters", f"{field} must not be negative")
        default_ms = p.default_timeout_ms or DEFAULT_STATE_TIMEOUT_MS
        self._global_ms = p.global_timeout_ms or DEFAULT_GLOBAL_TIMEOUT_MS
        if self._global_ms <= default_ms:
            self._problem(
                "parameters",
                f"the global timeout ({format_duration_ms(self._global_ms)})"
                " must be greater than the default state timeout"
                f" ({format_duration_ms(default_ms)})",
            )
        start = p.start_state or DEFAULT_START_STATE

        for v in p.variable:
            if not v.name:
                self._problem("parameters", "a variable has no name")
            elif v.name in self._variables:
                self._problem(
                    "parameters", f"variable {v.name!r} is declared twice"
                )
            else:
                self._variables[v.name] = Variable(v.name, v.value, v.secret)

        for s in m.state:
            if s.name in self._state_names:
                self._problem("", f"state {s.name!r} is defined more than once")
            self._state_names.add(s.name)
        if start not in self._state_names:
            self._problem("", f"start state {start!r} is not defined")

        states: dict[str, CompiledState] = {}
        for s in m.state:
            compiled = self._compile_state(s, default_ms)
            states.setdefault(s.name, compiled)
        if END_STATE not in states:
            states[END_STATE] = CompiledState(
                name=END_STATE,
                send_first=None,
                pre_sleep_ms=0,
                timeout_ms=default_ms,
                mode=CaseMode.C_ANY,
                max_attempts=0,
                cases=(
                    CompiledCase(
                        index=-1, label="", kind=CaseKind.ALWAYS, goto=END_STATE
                    ),
                ),
            )

        definition = chasm_pb2.Machine()
        definition.CopyFrom(m)
        return CompiledMachine(
            definition=definition,
            name=m.name,
            start_state=start,
            default_timeout_ms=default_ms,
            global_timeout_ms=self._global_ms,
            variables=types.MappingProxyType(dict(self._variables)),
            states=types.MappingProxyType(states),
        )

    def _compile_state(
        self, s: chasm_pb2.State, default_ms: int
    ) -> CompiledState:
        """Compiles a state, with its cases and implicit handlers."""
        where = f"state {s.name!r}"
        if not s.name:
            self._problem("", "a state has no name")
        for field in ("timeout_ms", "pre_sleep_ms"):
            if getattr(s, field) < 0:
                self._problem(where, f"{field} must not be negative")
        if s.max_attempts < 0:
            self._problem(where, "max_attempts must not be negative")
        timeout_ms = s.timeout_ms or default_ms
        if timeout_ms >= self._global_ms:
            self._problem(
                where,
                f"timeout {format_duration_ms(timeout_ms)} must be less than"
                f" the global timeout {format_duration_ms(self._global_ms)}",
            )
        send_first = self._template(where, "send_first", s.send_first)
        mode = CaseMode(s.mode)

        cases = [self._compile_case(where, i, c) for i, c in enumerate(s.case)]
        if s.name != END_STATE:
            cases += _implicit_cases(cases, s.max_attempts)
        # Signal cases first: those with a reason, then by signal priority.
        # Other cases keep their definition order.
        cases.sort(key=_evaluation_order)

        self._check_state(where, s, mode, cases)
        return CompiledState(
            name=s.name,
            send_first=send_first,
            pre_sleep_ms=s.pre_sleep_ms,
            timeout_ms=timeout_ms,
            mode=mode,
            max_attempts=s.max_attempts,
            cases=tuple(cases),
        )

    def _check_state(
        self,
        where: str,
        s: chasm_pb2.State,
        mode: CaseMode,
        cases: list[CompiledCase],
    ) -> None:
        """Checks the rules that concern a state's cases as a whole."""
        data_cases = [c for c in s.case if c.regexp]
        if mode is CaseMode.C_ANY:
            seen: set[str] = set()
            for c in data_cases:
                if c.regexp in seen:
                    self._problem(
                        where,
                        f"regexp {c.regexp!r} is used by more than one case",
                    )
                seen.add(c.regexp)
        else:
            if len(data_cases) < 2:
                self._problem(
                    where, "a C_SEQUENCE state needs at least two regexp cases"
                )
            elif not data_cases[-1].goto:
                self._problem(
                    where,
                    "the last regexp case of a C_SEQUENCE state must have a"
                    " goto",
                )

        signals: set[tuple[Signal, str]] = set()
        for c in cases:
            if c.kind is not CaseKind.SIGNAL:
                continue
            key = (c.signal, c.pattern.source if c.pattern else "")
            if key in signals:
                self._problem(
                    where,
                    f"signal {c.signal.name} with signal_reason {key[1]!r} is"
                    " handled by more than one case",
                )
            signals.add(key)

        if (
            s.name != END_STATE
            and mode is CaseMode.C_ANY
            and not any(c.goto for c in cases)
        ):
            self._problem(
                where,
                "no case has a goto, so the state can never be left (explicit"
                " signal cases without a goto replace the implicit handlers)",
            )

    def _compile_case(
        self, state_where: str, index: int, c: chasm_pb2.Case
    ) -> CompiledCase:
        """Compiles a case, checking the rules that concern it alone."""
        where = f"{state_where}, case {index}"
        if c.label:
            where += f" ({c.label!r})"

        if c.regexp:
            kind = CaseKind.MATCH_VAR if c.match_var else CaseKind.REGEXP
        elif c.HasField("signal") and c.signal != Signal.S_UNKNOWN:
            kind = CaseKind.SIGNAL
        else:
            kind = CaseKind.ALWAYS
        if c.match_var and not c.regexp:
            self._problem(where, "match_var requires a regexp")
        if c.signal_reason and kind is not CaseKind.SIGNAL:
            self._problem(where, "signal_reason requires a signal")
        if c.match_var and c.match_var not in self._variables:
            self._problem(
                where, f"match_var variable {c.match_var!r} is not declared"
            )
        if c.goto and c.goto not in self._state_names and c.goto != END_STATE:
            self._problem(where, f"goto target {c.goto!r} is not defined")
        for field in ("pre_sleep_ms", "post_sleep_ms", "set_timeout_ms"):
            if getattr(c, field) < 0:
                self._problem(where, f"{field} must not be negative")
        if c.set_timeout_ms >= self._global_ms:
            self._problem(
                where,
                f"set_timeout_ms {format_duration_ms(c.set_timeout_ms)} must"
                " be less than the global timeout"
                f" {format_duration_ms(self._global_ms)}",
            )

        pattern_field = "signal_reason" if kind is CaseKind.SIGNAL else "regexp"
        pattern_src = c.signal_reason if kind is CaseKind.SIGNAL else c.regexp
        pattern = self._pattern(where, pattern_field, pattern_src)

        set_variables = []
        names: set[str] = set()
        for v in c.set_variable:
            if v.name not in self._variables:
                self._problem(
                    where, f"set_variable variable {v.name!r} is not declared"
                )
            if v.name in names:
                self._problem(where, f"variable {v.name!r} is set twice")
            names.add(v.name)
            tmpl = self._template(where, f"set_variable {v.name}", v.value)
            set_variables.append((v.name, tmpl or Template("")))

        return CompiledCase(
            index=index,
            label=c.label,
            kind=kind,
            signal=Signal(c.signal) if kind is CaseKind.SIGNAL else None,
            pattern=pattern,
            match_var=c.match_var,
            pre_sleep_ms=c.pre_sleep_ms,
            send=self._template(where, "send", c.send),
            post_sleep_ms=c.post_sleep_ms,
            flush=c.flush,
            result=Result(c.result),
            result_message=self._template(
                where, "result_message", c.result_message
            ),
            log_message=self._template(where, "log_message", c.log_message),
            set_variables=tuple(set_variables),
            set_timeout_ms=c.set_timeout_ms,
            goto=c.goto,
        )

    def _template(self, where: str, field: str, source: str) -> Template | None:
        """Parses a template field, checking its variables are declared."""
        if not source:
            return None
        try:
            tmpl = Template(source)
        except TemplateError as e:
            self._problem(where, f"{field} is not a valid template: {e}")
            return None
        for name in sorted(tmpl.variables - self._variables.keys()):
            self._problem(
                where,
                f"{field} template references variable {name!r}, which is not"
                " declared",
            )
        return tmpl

    def _pattern(self, where: str, field: str, source: str) -> Template | None:
        """Parses a regexp template field, checking its capture groups."""
        tmpl = self._template(where, field, source)
        if tmpl is None:
            return None
        for name in _NAMED_GROUP_RE.findall(source):
            if name not in self._variables:
                self._problem(
                    where,
                    f"{field} capture group {name!r} is not a declared"
                    " variable",
                )
        if "{{" not in source:
            # A static regexp can be checked now; templated ones only once
            # rendered at run time.
            try:
                regex.compile(source)
            except regex.RegexError as e:
                self._problem(where, str(e))
        return tmpl


def _evaluation_order(case: CompiledCase) -> tuple[int, bool, int]:
    """The sort key that orders a state's cases for evaluation."""
    if case.kind is CaseKind.SIGNAL:
        return (0, not case.has_signal_reason, case.priority)
    return (1, False, case.priority)


def _implicit_cases(
    cases: list[CompiledCase], max_attempts: int
) -> list[CompiledCase]:
    """Returns the implicit signal handlers a state needs (spec section 4.4).

    A handler is added for each signal the state does not handle itself. For
    S_ERROR, only a case without a signal_reason counts as handling it.

    Args:
      cases: The state's own cases.
      max_attempts: The state's max_attempts.

    Returns:
      The implicit handlers to add.
    """
    handled = set()
    for c in cases:
        if c.kind is CaseKind.SIGNAL and not (
            c.signal is Signal.S_ERROR and c.has_signal_reason
        ):
            handled.add(c.signal)
    implicit = []
    for signal, label, result, message in _IMPLICIT_HANDLERS:
        if signal in handled:
            continue
        if signal is Signal.S_MAX_ATTEMPTS and max_attempts <= 0:
            continue
        implicit.append(
            CompiledCase(
                index=-1,
                label=label,
                kind=CaseKind.SIGNAL,
                signal=signal,
                result=result,
                result_message=Template(message),
                goto=END_STATE,
            )
        )
    return implicit


# The implicit handlers, in the order the Go engine appends them.
_IMPLICIT_HANDLERS = (
    (
        Signal.S_GLOBAL_TIMEOUT,
        "Signal_GlobalTimeout",
        Result.R_TIMEOUT,
        "In state '{{{CurrentState}}}': {{{SignalReason}}}",
    ),
    (
        Signal.S_ERROR,
        "Signal_Error",
        Result.R_FAILURE,
        "Error in state '{{{CurrentState}}}': {{{SignalReason}}}",
    ),
    (
        Signal.S_CANCEL,
        "Signal_Cancel",
        Result.R_CANCELLED,
        "Cancel signal received",
    ),
    (
        Signal.S_EOF,
        "Signal_EOF",
        Result.R_FAILURE,
        "EOF received in state '{{{CurrentState}}}'",
    ),
    (
        Signal.S_TIMEOUT,
        "Signal_Timeout",
        Result.R_TIMEOUT,
        "Timeout in state '{{{CurrentState}}}': {{{SignalReason}}}",
    ),
    (
        Signal.S_MAX_ATTEMPTS,
        "Signal_MaxAttempts",
        Result.R_LOOPING,
        "In state '{{{CurrentState}}}': {{{SignalReason}}}",
    ),
)
