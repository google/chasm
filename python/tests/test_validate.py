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

"""Tests for static validation and compilation (chasm.compiled)."""

from google.protobuf import text_format
import pytest

import chasm
from chasm import Result
from chasm import Signal
from chasm import pb
from chasm.compiled import CaseKind
from chasm.compiled import compile_machine
from chasm.conformance.v1 import conformance_pb2


def _machine(text: str) -> pb.Machine:
    return text_format.Parse(text, pb.Machine())


_VALID = """
  parameters { variable { name: "x" } variable { name: "pw" secret: true } }
  state { name: "Start" case { regexp: "#" goto: "End" } }
"""


def test_valid_machine():
    assert chasm.validate(_machine(_VALID)) == []


@pytest.mark.parametrize(
    ("text", "problem"),
    [
        (
            "parameters { default_timeout_ms: 5000 global_timeout_ms: 5000 }"
            ' state { name: "Start" case { goto: "End" } }',
            "global timeout (5s) must be greater than the default state"
            " timeout (5s)",
        ),
        (
            'parameters { variable { name: "x" } variable { name: "x" } }'
            ' state { name: "Start" case { goto: "End" } }',
            "variable 'x' is declared twice",
        ),
        (
            'state { name: "Start" case { regexp: "a" goto: "End" }'
            ' case { regexp: "b" goto: "End" match_var: "nope" } }',
            "match_var variable 'nope' is not declared",
        ),
        (
            'state { name: "Start" case { match_var: "x" goto: "End" } }',
            "match_var requires a regexp",
        ),
        (
            'state { name: "Start" case { regexp: "a" signal_reason: "b"'
            ' goto: "End" } }',
            "signal_reason requires a signal",
        ),
        (
            'state { name: "Start" case { regexp: "(" goto: "End" } }',
            "invalid regexp",
        ),
        (
            'state { name: "Start" case { send: "{{/x}}" goto: "End" } }',
            "send is not a valid template",
        ),
        (
            'state { name: "Start" send_first: "{{V.u.Value}}"'
            ' case { goto: "End" } }',
            "send_first template references variable 'u'",
        ),
        (
            'state { name: "Start" case { signal: S_EOF signal_reason:'
            ' "(?P<why>.*)" goto: "End" } }',
            "signal_reason capture group 'why' is not a declared variable",
        ),
        (
            'state { name: "Start" max_attempts: -1 case { goto: "End" } }',
            "max_attempts must not be negative",
        ),
        (
            'state { name: "Start" case { set_timeout_ms: 300000'
            ' goto: "End" } }',
            "set_timeout_ms 5m0s must be less than the global timeout 5m0s",
        ),
        (
            'state { name: "Start" mode: C_SEQUENCE case { regexp: "a"'
            ' goto: "End" } case { regexp: "b" } }',
            "last regexp case of a C_SEQUENCE state must have a goto",
        ),
        (
            'state { name: "Start" case { signal: S_EOF goto: "End" }'
            ' case { signal: S_EOF goto: "End" } }',
            "signal S_EOF with signal_reason '' is handled by more than one",
        ),
    ],
)
def test_problems(text, problem):
    problems = chasm.validate(_machine(text))
    assert any(problem in p for p in problems), problems


def test_reports_every_problem():
    m = _machine(
        'state { name: "Start" case { goto: "Nowhere" }'
        ' case { send: "{{V.a.Value}}" goto: "End" } }'
    )
    problems = chasm.validate(m)
    assert len(problems) == 2, problems
    assert "case 0" in problems[0]


def test_compile_raises_validation_error():
    with pytest.raises(chasm.ValidationError) as e:
        compile_machine(_machine('state { name: "NotStart" case {} }'))
    assert any("start state 'Start'" in p for p in e.value.problems)


def test_defaults_and_implicit_handlers():
    m = compile_machine(_machine(_VALID))
    assert (m.start_state, m.default_timeout_ms, m.global_timeout_ms) == (
        "Start",
        10_000,
        300_000,
    )
    assert list(m.variables) == ["x", "pw"]
    assert m.variables["pw"].secret
    start = m.states["Start"]
    assert start.timeout_ms == 10_000
    signals = [c.signal for c in start.cases if c.implicit]
    # No max attempts handler, as max_attempts is not set.
    assert signals == [
        Signal.S_GLOBAL_TIMEOUT,
        Signal.S_ERROR,
        Signal.S_CANCEL,
        Signal.S_EOF,
        Signal.S_TIMEOUT,
    ]
    timeout = start.cases[-2]
    assert timeout.result is Result.R_TIMEOUT and timeout.goto == "End"
    # End is added, with a single case that ends the machine.
    assert [c.goto for c in m.states["End"].cases] == ["End"]


def test_evaluation_order():
    m = compile_machine(
        _machine(
            'parameters { variable { name: "x" } }'
            ' state { name: "Start" max_attempts: 3'
            ' case { match_var: "x" regexp: "v" goto: "End" }'
            ' case { regexp: "r" goto: "End" }'
            ' case { log_message: "always" }'
            ' case { signal: S_TIMEOUT goto: "End" }'
            ' case { signal: S_ERROR signal_reason: "boom" goto: "End" } }'
        )
    )
    order = [(c.kind, c.signal, c.implicit) for c in m.states["Start"].cases]
    assert order == [
        # A signal case with a reason comes first.
        (CaseKind.SIGNAL, Signal.S_ERROR, False),
        (CaseKind.SIGNAL, Signal.S_GLOBAL_TIMEOUT, True),
        # An S_ERROR case with a reason does not replace the implicit one.
        (CaseKind.SIGNAL, Signal.S_ERROR, True),
        (CaseKind.SIGNAL, Signal.S_MAX_ATTEMPTS, True),
        (CaseKind.SIGNAL, Signal.S_CANCEL, True),
        (CaseKind.SIGNAL, Signal.S_EOF, True),
        (CaseKind.SIGNAL, Signal.S_TIMEOUT, False),
        # Other cases keep their definition order.
        (CaseKind.MATCH_VAR, None, False),
        (CaseKind.REGEXP, None, False),
        (CaseKind.ALWAYS, None, False),
    ]


def test_user_defined_end_state_is_kept():
    m = compile_machine(
        _machine(
            'state { name: "Start" case { goto: "End" } }'
            ' state { name: "End" send_first: "bye" case { goto: "End" } }'
        )
    )
    end = m.states["End"]
    assert end.send_first.source == "bye"
    assert not any(c.implicit for c in end.cases)


def test_load_machine_validates(tmp_path):
    path = tmp_path / "bad.yaml"
    path.write_text(
        "state:\n  - name: Start\n    case:\n      - goto: Nowhere\n"
    )
    with pytest.raises(chasm.ValidationError, match="Nowhere"):
        chasm.load_machine(path)


def test_samples_are_valid(samples_dir):
    for path in sorted(samples_dir.glob("*.yaml")):
        assert chasm.validate(chasm.read_machine(path)) == [], path


def test_conformance_validation(spec_dir):
    """Rejected cases fail validation; every other case's machine passes."""
    cases_dir = spec_dir / "conformance" / "cases"
    for path in sorted(cases_dir.rglob("*.textproto")):
        case = text_format.Parse(path.read_text(), conformance_pb2.Case())
        problems = chasm.validate(case.machine)
        if case.expect.HasField("rejected"):
            assert problems, f"{case.name}: accepted, want rejected"
        else:
            assert not problems, f"{case.name}: rejected: {problems}"
