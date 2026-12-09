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

"""The Chasm engine: executes a Machine, without doing any I/O itself.

An `Execution` is one run of a machine. Its owner (a driver) feeds it the data
received from the device and tells it the time; it returns the data to send
and the time it next needs attention. It never blocks, sleeps or reads a
clock, so the same engine serves blocking and asyncio drivers, and tests and
the conformance runner drive it with virtual time.

    exe = Execution(machine, variables={"username": "admin"})
    exe.start(now_ms)
    while not exe.done:
        transport.write(exe.take_output())
        data = transport.read(timeout=exe.next_deadline() - now_ms)
        exe.feed(data, now_ms)  # Or feed_eof(), cancel() or advance().
    result = exe.result()

The state machine is a port of the Go engine's (go/chasm/machine.go), whose
observable behaviour defines the conformance suite. Internally it is a
generator, so delays such as pre_sleep_ms suspend it mid-case until the owner
advances time past them.
"""

from collections import deque
from collections.abc import Callable
from collections.abc import Generator
from collections.abc import Mapping
import dataclasses
import enum
import logging
from typing import Any

from chasm import regex
from chasm._scheduler import Scheduler
from chasm._scheduler import Timer
from chasm.buffer import Buffer
from chasm.buffer import BufferConfig
from chasm.buffer import StreamEnd
from chasm.compiled import END_STATE
from chasm.compiled import CaseKind
from chasm.compiled import CompiledCase
from chasm.compiled import CompiledMachine
from chasm.compiled import CompiledState
from chasm.compiled import compile_machine
from chasm.durations import format_duration_ms
from chasm.enums import CaseMode
from chasm.enums import Result
from chasm.enums import Signal
from chasm.template import Template
from chasm.template import TemplateError
from chasm.template import TemplateVariable
from chasm.template import make_context
from chasm.v1 import chasm_pb2

logger = logging.getLogger("chasm")

# The default replacement for secret values in histories and logs.
REDACTION = "<secret_redacted>"


class _Internal(enum.Enum):
    """Engine-internal signals, alongside the schema's Signal values."""

    NO_SIGNAL = "no_signal"  # Evaluates cases without match criteria.
    DATA_AVAILABLE = "data_available"  # The buffer has new data.
    VARIABLE = "variable"  # Evaluates match_var cases.


@dataclasses.dataclass(frozen=True)
class _Signal:
    kind: Signal | _Internal
    reason: str = ""


@dataclasses.dataclass(frozen=True)
class RunResult:
    """The outcome of a machine execution.

    Attributes:
      result: The final result.
      result_message: The final result message.
      variables: The final variable values (including secrets), by name.
      history: The execution history, with secrets redacted.
      state_path: The states entered, in order, excluding End.
    """

    result: Result
    result_message: str
    variables: Mapping[str, str]
    history: chasm_pb2.History
    state_path: tuple[str, ...]

    @property
    def succeeded(self) -> bool:
        """Whether the machine ended with R_SUCCESS."""
        return self.result is Result.R_SUCCESS


class _Sleep:
    """The generator waits until its timer fires."""

    __slots__ = ("fired",)

    def __init__(self):
        self.fired = False


# What the generator can wait for, besides a _Sleep.
_WAIT_SIGNAL = object()
_WAIT_DRAIN = object()


class _CaseAbortedError(Exception):
    """A case's actions could not complete (an S_ERROR has been raised)."""


class Execution:
    """One run of a machine. See the module docstring."""

    def __init__(
        self,
        machine: chasm_pb2.Machine | CompiledMachine,
        *,
        variables: Mapping[str, str] | None = None,
        buffer: Buffer | BufferConfig | None = None,
        on_event: Callable[[chasm_pb2.Event], None] | None = None,
        redaction: str = REDACTION,
    ):
        """Prepares an execution.

        Args:
          machine: The machine. A Machine definition is validated and compiled
            first.
          variables: Initial variable values, overriding the declared values.
            Each must be declared by the machine.
          buffer: The input buffer to read from (shared, for example, by
            machines run in turn on one transport), or the settings for a new
            one.
          on_event: Called with each history event as it is recorded.
          redaction: The replacement for secret values in the history.

        Raises:
          ValidationError: The machine definition is invalid.
          ValueError: A variable is not declared by the machine.
        """
        if isinstance(machine, chasm_pb2.Machine):
            machine = compile_machine(machine)
        self._m = machine
        self._on_event = on_event
        self._redaction = redaction

        self._values = {name: v.value for name, v in machine.variables.items()}
        for name, value in (variables or {}).items():
            if name not in self._values:
                raise ValueError(
                    f"machine {machine.name!r} does not declare variable"
                    f" {name!r}"
                )
            self._values[name] = value
        self._secrets = [v.name for v in machine.variables.values() if v.secret]

        # A shared buffer brings its clock; otherwise both are created at
        # start(), at the time the caller gives.
        self._buffer_arg = buffer
        self._buffer: Buffer | None = None
        self._sched: Scheduler | None = None
        if isinstance(buffer, Buffer):
            self._buffer = buffer
            self._sched = buffer.scheduler

        # Runtime state (spec section 5.1).
        self._current_state = ""
        self._buffer_state = ""
        self._buffer_before = ""
        self._signal_reason = ""
        self._attempts = 0
        self._result = Result.R_UNKNOWN
        self._result_message = ""
        self._result_message_log = ""

        self._signals: deque[_Signal] = deque()
        self._output = bytearray()
        self._history_buffer: list[str] = []
        self._events: list[chasm_pb2.Event] = []
        self._timers: list[Timer] = []
        self._start_ms = 0

        # Per state residency.
        self._state: CompiledState | None = None
        self._state_timer: Timer | None = None
        self._current_timeout = 0
        self._regexps: dict[int, Any] = {}  # Case position -> compiled regexp.
        self._var_matched: set[int] = set()  # match_var cases already matched.

        self._gen: Generator[Any, None, None] | None = None
        self._waiting: Any = None
        self._pumping = False
        self._done = False
        self._run_result: RunResult | None = None

    # The owner's interface.

    @property
    def done(self) -> bool:
        """Whether the machine has run to End."""
        return self._done

    @property
    def machine(self) -> CompiledMachine:
        """The compiled machine."""
        return self._m

    def start(self, now_ms: int) -> None:
        """Starts the machine. It runs until it needs input or time to pass."""
        if self._gen is not None or self._done:
            raise RuntimeError("the execution has already been started")
        if self._buffer is None:
            self._sched = Scheduler(now_ms)
            self._buffer = Buffer(self._sched, self._buffer_arg)
            self._buffer.next()  # As a driver does after starting a buffer.
        self._advance_clock(now_ms)
        self._buffer.attach(self._on_commit, self._pump)
        self._gen = self._run()
        self._pump()

    def feed(self, data: bytes, now_ms: int) -> None:
        """Delivers data received from the device."""
        self.advance(now_ms)
        self._buffer.feed(data)
        self._pump()

    def feed_eof(self, now_ms: int, error: str | None = None) -> None:
        """Reports that the input stream has ended, with EOF or an error."""
        self.advance(now_ms)
        self._buffer.feed_end(
            StreamEnd(error, error=True) if error else StreamEnd()
        )
        self._pump()

    def write_failed(self, now_ms: int, error: str) -> None:
        """Reports that writing to the device failed (raises S_ERROR)."""
        self.advance(now_ms)
        self._inject(Signal.S_ERROR, error)
        self._pump()

    def cancel(self, now_ms: int, reason: str = "cancelled") -> None:
        """Requests cancellation (raises S_CANCEL)."""
        self.advance(now_ms)
        if not self._done:
            self._inject(Signal.S_CANCEL, reason)
            self._pump()

    def advance(self, now_ms: int) -> None:
        """Advances time, firing each timer that is due in turn."""
        self._check_started()
        while not self._done:
            t = self._sched.pop_due(now_ms)
            if t is None:
                break
            t.fire()
            self._pump()
        self._advance_clock(now_ms)

    def next_deadline(self) -> int | None:
        """Returns when the execution next needs advance(), if ever."""
        self._check_started()
        return None if self._done else self._sched.next_deadline()

    def take_output(self) -> bytes:
        """Returns the data the machine has written since the last call."""
        data = bytes(self._output)
        self._output.clear()
        return data

    def result(self) -> RunResult:
        """Returns the outcome. Raises RuntimeError if not done."""
        if self._run_result is None:
            raise RuntimeError("the machine has not finished")
        return self._run_result

    # Driving the generator.

    def _check_started(self) -> None:
        if self._sched is None:
            raise RuntimeError("the execution has not been started")

    def _advance_clock(self, now_ms: int) -> None:
        self._sched.now_ms = max(self._sched.now_ms, now_ms)

    def _pump(self) -> None:
        """Runs the machine until it waits for something yet to happen."""
        if self._pumping:
            return  # Re-entered from a callback; the outer loop continues.
        self._pumping = True
        try:
            while self._gen is not None:
                w = self._waiting
                if w is _WAIT_SIGNAL and not self._signals:
                    return
                if isinstance(w, _Sleep) and not w.fired:
                    return
                if w is _WAIT_DRAIN and self._buffer.draining:
                    return
                try:
                    self._waiting = self._gen.send(None)
                except StopIteration:
                    self._gen = None
                    self._finish()
        finally:
            self._pumping = False

    def _sleep(self, ms: int) -> Generator[Any, None, None]:
        if ms <= 0:
            return
        wait = _Sleep()

        def wake():
            wait.fired = True

        self._timers.append(self._sched.timer(wake, ms))
        yield wait

    def _inject(self, kind: Signal | _Internal, reason: str = "") -> None:
        self._signals.append(_Signal(kind, reason))

    def _on_commit(self, data: str) -> None:
        if self._done:
            return
        self._history_buffer.append(data)
        self._buffer_state += data
        self._inject(_Internal.DATA_AVAILABLE)

    def _write(self, text: str) -> None:
        self._output += text.encode("utf-8", "surrogateescape")

    # The machine.

    def _run(self) -> Generator[Any, None, None]:
        """Runs the machine from its start state to End."""
        self._start_ms = self._sched.now_ms
        self._add_event(
            chasm_pb2.Event(
                log_message=f"Machine [{self._m.name}] started",
                machine_start=chasm_pb2.MachineStartEvent(),
            )
        )
        global_ms = self._m.global_timeout_ms
        self._timers.append(
            self._sched.timer(
                lambda: self._inject(
                    Signal.S_GLOBAL_TIMEOUT,
                    "Global Timeout expired after"
                    f" {format_duration_ms(global_ms)}",
                ),
                global_ms,
            )
        )
        next_state = self._m.start_state
        while True:
            state = self._m.states[next_state]
            self._current_state = state.name
            next_state = yield from self._process_state(state)
            if state.name == END_STATE or not next_state:
                return

    def _process_state(self, s: CompiledState) -> Generator[Any, None, str]:
        """Runs one state residency, returning the next state."""
        self._state = s
        self._buffer_state = ""
        self._attempts = 0
        self._rebuild_cases()

        yield from self._sleep(s.pre_sleep_ms)

        self._current_timeout = s.timeout_ms
        self._state_timer = self._sched.timer(self._state_timeout, s.timeout_ms)
        try:
            sent_log = ""
            if s.send_first is not None:
                try:
                    data = self._render(s.send_first)
                except TemplateError as e:
                    self._inject(
                        Signal.S_ERROR,
                        "Failed to run 'send_initial' template for state"
                        f" {s.name}: {e}",
                    )
                    data = ""
                sent_log = self._render(s.send_first, sanitized=True, safe=True)
                if data:
                    self._write(data)
            self._add_event(
                chasm_pb2.Event(
                    state_change=chasm_pb2.StateChangeEvent(
                        state_name=s.name, sent=sent_log
                    )
                )
            )

            seq_index = 0
            # Drain the state's own entry signals before leftovers on the shared
            # queue (e.g. an S_EOF queued during the previous state's goto).
            entry: deque[_Signal] = deque()
            if self._buffer.peek()[0]:
                entry.append(_Signal(_Internal.DATA_AVAILABLE))
            for c in s.cases:
                if c.kind is CaseKind.ALWAYS:
                    entry.append(_Signal(_Internal.NO_SIGNAL))
                elif c.kind is CaseKind.MATCH_VAR:
                    entry.append(_Signal(_Internal.VARIABLE))

            sequenced = s.mode is CaseMode.C_SEQUENCE
            while True:
                if entry:
                    sig = entry.popleft()
                else:
                    yield _WAIT_SIGNAL
                    sig = self._signals.popleft()
                self._signal_reason = sig.reason

                processed_data = False
                matched = False
                match_case = None
                seq = -1
                for pos, c in enumerate(s.cases):
                    if c.kind is CaseKind.REGEXP:
                        processed_data = True
                    if sequenced and c.kind is not CaseKind.SIGNAL:
                        seq += 1
                        if seq != seq_index:
                            continue
                    event = chasm_pb2.CaseMatchEvent(
                        state_name=s.name,
                        case_label=c.label,
                        sequence_number=seq_index,
                    )
                    matched = yield from self._match(pos, c, sig, event)
                    if matched:
                        match_case = c
                        # Only a match restarts the state timer.
                        self._state_timer.reset(self._current_timeout)
                        self._attempts += 1
                        if 0 < s.max_attempts <= self._attempts:
                            self._inject(
                                Signal.S_MAX_ATTEMPTS,
                                f"max attempts reached ({s.max_attempts})",
                            )
                        if sequenced and c.kind is not CaseKind.SIGNAL:
                            seq_index += 1
                        break
                    if sequenced and c.kind is CaseKind.MATCH_VAR:
                        # A match_var case is evaluated once, then the
                        # sequence moves on whether or not it matched.
                        seq_index += 1
                        break
                if processed_data or (matched and match_case.flush):
                    self._buffer.next()
                elif sig.kind not in (Signal.S_EOF, Signal.S_ERROR):
                    # Raise the stream's end only for a signal that is not
                    # already one, so handling S_EOF/S_ERROR without a goto
                    # does not spin _pump() and starve timers.
                    end = self._buffer.peek()[1]
                    if end is not None:
                        self._inject_end(end)
                if matched and match_case.goto:
                    return match_case.goto
        finally:
            self._state_timer.stop()

    def _state_timeout(self) -> None:
        self._inject(
            Signal.S_TIMEOUT,
            "state timeout expired"
            f" ({format_duration_ms(self._current_timeout)})",
        )

    def _inject_end(self, end: StreamEnd) -> None:
        self._inject(Signal.S_ERROR if end.error else Signal.S_EOF, end.reason)

    def _rebuild_cases(self) -> None:
        """Renders and compiles the state's regexp templates."""
        self._var_matched.clear()
        for pos, c in enumerate(self._state.cases):
            if c.kind is CaseKind.ALWAYS:
                continue
            if c.pattern is None:
                self._regexps[pos] = regex.compile("")
                continue
            try:
                pattern = self._render(c.pattern)
                compiled = regex.compile(pattern)
                for name in compiled.groupindex:
                    if name not in self._values:
                        raise regex.RegexError(
                            f"regexp capture group '{name}' must be a declared"
                            " variable"
                        )
            except (TemplateError, regex.RegexError) as e:
                self._regexps.pop(pos, None)
                self._inject(
                    Signal.S_ERROR, f"Failed to build regex for case {pos}: {e}"
                )
                continue
            self._regexps[pos] = compiled

    def _match(
        self,
        pos: int,
        c: CompiledCase,
        sig: _Signal,
        event: chasm_pb2.CaseMatchEvent,
    ) -> Generator[Any, None, bool]:
        """Evaluates a case against a signal, running its actions on a match."""
        kind = sig.kind
        if c.kind is CaseKind.REGEXP:
            if kind is not _Internal.DATA_AVAILABLE:
                return False
            buf, end = self._buffer.peek()
            matched = False
            pattern = self._regexps.get(pos)
            m = pattern.search(buf) if pattern is not None else None
            if m is not None:
                self._buffer_before = buf
                self._buffer.flush(m.end())
                if len(buf) > m.end():
                    self._inject(_Internal.DATA_AVAILABLE)
                self._harvest(pattern, m, event)
                buffer_log = self.redact(buf)
                matched = yield from self._handle_match(c, event, buffer_log)
            if end is not None:
                self._inject_end(end)
            return matched

        if c.kind is CaseKind.SIGNAL:
            if kind is not c.signal:
                return False
            pattern = self._regexps.get(pos)
            m = pattern.search(sig.reason) if pattern is not None else None
            if m is None:
                return False
            self._harvest(pattern, m, event)
            return (yield from self._handle_match(c, event))

        if c.kind is CaseKind.MATCH_VAR:
            if pos in self._var_matched or kind not in (
                _Internal.NO_SIGNAL,
                _Internal.VARIABLE,
                _Internal.DATA_AVAILABLE,
            ):
                return False
            try:
                pattern = self._regexps.get(pos)
                value = self._values[c.match_var]
                m = pattern.search(value) if pattern is not None else None
                if m is None:
                    return False
                self._harvest(pattern, m, event)
                self._var_matched.add(pos)
                return (yield from self._handle_match(c, event))
            finally:
                if self._state.mode is CaseMode.C_SEQUENCE:
                    self._inject(_Internal.VARIABLE)

        # CaseKind.ALWAYS
        if kind is not _Internal.NO_SIGNAL:
            return False
        return (yield from self._handle_match(c, event))

    def _harvest(
        self, pattern: Any, m: Any, event: chasm_pb2.CaseMatchEvent
    ) -> None:
        """Stores a match's named capture groups in their variables.

        A group that did not participate in the match leaves its variable
        unchanged (spec section 4.3).

        Args:
          pattern: The compiled regexp.
          m: The regexp match.
          event: The event to record the match and the changes in.
        """
        event.matched_string = _proto_str(self.redact(m.group(0)))
        groups = sorted(pattern.groupindex.items(), key=lambda kv: kv[1])
        for name, index in groups:
            value = m.group(index)
            if value is None or name not in self._values:
                continue
            self._set_variable(name, value, event)

    def _set_variable(
        self, name: str, value: str, event: chasm_pb2.CaseMatchEvent
    ) -> None:
        self._values[name] = value
        logged = self._redaction if name in self._secrets else value
        for v in event.changed_variable:
            if v.name == name:
                v.value = _proto_str(logged)
                return
        event.changed_variable.add(name=name, value=_proto_str(logged))

    def _handle_match(
        self,
        c: CompiledCase,
        event: chasm_pb2.CaseMatchEvent,
        buffer_log: str | None = None,
    ) -> Generator[Any, None, bool]:
        """Runs a matched case's actions, in the Go engine's order."""
        if buffer_log is None:
            buffer_log = self.redact(self._buffer.peek()[0])
        if c.kind is not CaseKind.REGEXP:
            self._buffer_before = self._buffer.peek()[0]
        log_message = ""
        try:
            yield from self._sleep(c.pre_sleep_ms)

            if c.send is not None:
                data = self._render_or_abort(c.send, "send")
                if data:
                    event.sent = _proto_str(
                        self._render(c.send, sanitized=True)
                    )
                    self._write(data)

            yield from self._sleep(c.post_sleep_ms)

            if c.flush:
                self._buffer.flush_all()
                yield _WAIT_DRAIN

            if c.result is not Result.R_UNKNOWN:
                self._result = c.result
            if c.result_message is not None:
                self._result_message = self._render_or_abort(
                    c.result_message, "result_message"
                )
                self._result_message_log = self._render(
                    c.result_message, sanitized=True
                )
            if c.log_message is not None:
                self._render_or_abort(c.log_message, "log_message")
                log_message = self._render(c.log_message, sanitized=True)
                logger.info("[%s] %s", self._m.name, log_message)

            for name, tmpl in c.set_variables:
                value = self._render_or_abort(tmpl, f"set_variable {name}")
                self._set_variable(name, value, event)
            if c.set_variables:
                self._rebuild_cases()
        except _CaseAbortedError:
            return False

        if c.set_timeout_ms:
            self._current_timeout = c.set_timeout_ms
        if c.signal is Signal.S_MAX_ATTEMPTS:
            self._attempts = 0

        self._add_event(
            chasm_pb2.Event(
                log_message=_proto_str(log_message),
                buffer=_proto_str(buffer_log),
                case_match=event,
            )
        )
        return True

    # Templates and redaction.

    def _context(self, sanitized: bool) -> dict[str, Any]:
        variables = [
            TemplateVariable(
                name,
                self._redaction
                if sanitized and name in self._secrets
                else value,
                name in self._secrets,
            )
            for name, value in self._values.items()
        ]
        return make_context(
            variables,
            current_state=self._current_state,
            signal_reason=self._signal_reason,
            buffer_state=self._buffer_state,
            buffer_before=self._buffer_before,
            state_attempts=self._attempts,
        )

    def _render(
        self, tmpl: Template, *, sanitized: bool = False, safe: bool = False
    ) -> str:
        """Renders a template; with safe, a failure renders as ""."""
        try:
            text = tmpl.render(self._context(sanitized))
        except TemplateError:
            if safe:
                return ""
            raise
        return self.redact(text) if sanitized else text

    def _render_or_abort(self, tmpl: Template, field: str) -> str:
        """Renders a case template, raising S_ERROR and aborting on failure."""
        try:
            return self._render(tmpl)
        except TemplateError as e:
            self._inject(Signal.S_ERROR, f"Failed to run {field} template: {e}")
            raise _CaseAbortedError() from e

    def secret_values(self) -> list[str]:
        """Returns the secret variable values, longest first.

        These are the declared values and the current ones, which may have
        been supplied at the start or harvested from the device.
        """
        values = set()
        for name in self._secrets:
            values.add(self._m.variables[name].value)
            values.add(self._values[name])
        values.discard("")
        return sorted(values, key=len, reverse=True)

    def redact(self, text: str) -> str:
        """Replaces secret variable values in text (spec section 6.1.2).

        Both the declared and the current values are redacted, as secrets are
        often supplied at run time or harvested from the device.

        Args:
          text: The text to redact.

        Returns:
          The redacted text.
        """
        # Longest first, so a secret containing another is redacted whole.
        for value in self.secret_values():
            text = text.replace(value, self._redaction)
        return text

    # History.

    def _add_event(self, event: chasm_pb2.Event) -> None:
        event.timestamp_ms = self._sched.now_ms
        _redact_message(event, self.redact)
        self._events.append(event)
        if self._on_event is not None:
            self._on_event(event)

    def _finish(self) -> None:
        """Records the end of the machine, and builds the result."""
        for t in self._timers:
            t.stop()
        if not isinstance(self._buffer_arg, Buffer):
            self._buffer.close()
        end_ms = self._sched.now_ms
        result_log = self.redact(self._result_message_log)
        self._add_event(
            chasm_pb2.Event(
                log_message=f"Machine [{self._m.name}] terminated",
                machine_end=chasm_pb2.MachineEndEvent(
                    result=self._result, result_message=_proto_str(result_log)
                ),
            )
        )
        self._done = True
        self._buffer.detach()

        # Redact everything again with the final secret values, as a secret
        # may have been harvested after it was first seen.
        for event in self._events:
            _redact_message(event, self.redact)

        machine = chasm_pb2.Machine()
        machine.CopyFrom(self._m.definition)
        for v in machine.parameters.variable:
            if v.secret and v.value:
                v.value = self._redaction
        machine.runtime.CopyFrom(
            chasm_pb2.Runtime(
                current_state=self._current_state,
                variable=[
                    chasm_pb2.Variable(
                        name=name,
                        value=_proto_str(
                            self._redaction if name in self._secrets else value
                        ),
                        secret=name in self._secrets,
                    )
                    for name, value in self._values.items()
                ],
                result=self._result,
                result_message=_proto_str(result_log),
                state_attempts=self._attempts,
            )
        )
        history = chasm_pb2.History(
            machine=machine,
            start_time_ms=self._start_ms,
            end_time_ms=end_ms,
            event=self._events,
            buffer=_proto_str(self.redact("".join(self._history_buffer))),
        )
        state_path = tuple(
            e.state_change.state_name
            for e in self._events
            if e.HasField("state_change")
            and e.state_change.state_name != END_STATE
        )
        self._run_result = RunResult(
            result=self._result,
            result_message=self._result_message,
            variables=dict(self._values),
            history=history,
            state_path=state_path,
        )


def _proto_str(text: str) -> str:
    """Makes text safe to store in a proto string field.

    Invalid bytes from the device are held as lone surrogates, which protobuf
    cannot store; they are written as backslash escapes instead.

    Args:
      text: The text.

    Returns:
      The text, with any lone surrogates escaped.
    """
    try:
        text.encode("utf-8")
        return text
    except UnicodeEncodeError:
        return text.encode("utf-8", "surrogateescape").decode(
            "utf-8", "backslashreplace"
        )


def _redact_message(msg: Any, redact: Callable[[str], str]) -> None:
    """Redacts every string field of a proto message, recursively."""
    for field, value in msg.ListFields():
        if field.type == field.TYPE_STRING:
            if _is_repeated(field):
                msg_field = getattr(msg, field.name)
                msg_field[:] = [redact(v) for v in value]
            else:
                setattr(msg, field.name, redact(value))
        elif field.type == field.TYPE_MESSAGE:
            if _is_repeated(field):
                for item in value:
                    _redact_message(item, redact)
            else:
                _redact_message(value, redact)


def _is_repeated(field: Any) -> bool:
    """Reports whether a field is repeated, across protobuf versions."""
    is_repeated = getattr(field, "is_repeated", None)
    if is_repeated is not None:
        return bool(is_repeated)
    return field.label == field.LABEL_REPEATED
