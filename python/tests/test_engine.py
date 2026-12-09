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

"""Tests for chasm.engine, beyond what the conformance suite covers."""

from google.protobuf import text_format
import pytest

from chasm import Result
from chasm import pb
from chasm.buffer import BufferConfig
from chasm.engine import Execution

T0 = 1_000_000
# Commit data as soon as it is received, as the conformance runner does.
IMMEDIATE = BufferConfig(buffer_size=4096, chunk_size=4096)


def _start(text: str, **kwargs) -> Execution:
    kwargs.setdefault("buffer", IMMEDIATE)
    exe = Execution(text_format.Parse(text, pb.Machine()), **kwargs)
    exe.start(T0)
    return exe


def test_harvested_secret_is_redacted_everywhere():
    exe = _start(
        """
        parameters { variable { name: "token" secret: true } }
        state {
          name: "Start"
          case {
            regexp: "token=(?P<token>\\\\w+)"
            send: "use {{{V.token.Value}}}\\n"
            log_message: "got {{{V.token.Value}}}"
            result: R_SUCCESS
            result_message: "token {{{V.token.Value}}}"
            goto: "End"
          }
        }
        """
    )
    exe.feed(b"login ok token=s3cr3tvalue\n", T0)
    assert exe.take_output() == b"use s3cr3tvalue\n"
    res = exe.result()
    assert res.variables["token"] == "s3cr3tvalue"
    assert res.result_message == "token s3cr3tvalue"  # The true value.
    text = text_format.MessageToString(res.history)
    assert "s3cr3tvalue" not in text
    match = next(e for e in res.history.event if e.HasField("case_match"))
    assert match.case_match.changed_variable[0].value == "<secret_redacted>"
    assert match.case_match.sent == "use <secret_redacted>\n"
    assert match.log_message == "got <secret_redacted>"


def test_template_error_raises_s_error():
    # A section that renders a variable lookup on a non-existent field.
    exe = _start(
        """
        parameters { variable { name: "x" } }
        state {
          name: "Start"
          case { regexp: "go" send: "{{V.x.Nope}}" goto: "End" }
        }
        """
    )
    exe.feed(b"go", T0)
    res = exe.result()
    assert res.result is Result.R_FAILURE
    assert res.result_message.startswith(
        "Error in state 'Start': Failed to run send template"
    )


def test_invalid_utf8_round_trips():
    exe = _start(
        """
        parameters { variable { name: "raw" } }
        state {
          name: "Start"
          case {
            regexp: "<(?P<raw>[^>]*)>"
            send: "{{{V.raw.Value}}}"
            result: R_SUCCESS
            goto: "End"
          }
        }
        """
    )
    exe.feed(b"<\xff\xfe\xc3\xa9>", T0)  # Invalid bytes, then a valid "é".
    assert exe.take_output() == b"\xff\xfe\xc3\xa9"
    res = exe.result()
    assert res.history.buffer == "<\\xff\\xfeé>"


def test_character_split_across_reads():
    exe = _start(
        'state { name: "Start" case { regexp: "café" result: R_SUCCESS'
        ' goto: "End" } }'
    )
    data = "café".encode()
    exe.feed(data[:-1], T0)
    assert not exe.done
    exe.feed(data[-1:], T0)
    assert exe.result().result is Result.R_SUCCESS


def test_chunk_aggregation_waits_for_the_interval():
    exe = _start(
        'state { name: "Start" case { regexp: "Username:" result: R_SUCCESS'
        ' goto: "End" } }',
        buffer=BufferConfig(
            buffer_size=1024, chunk_size=128, chunk_interval_ms=100
        ),
    )
    exe.feed(b"Username:", T0 + 10)
    assert not exe.done
    assert exe.next_deadline() == T0 + 100  # The chunk ticker.
    exe.advance(T0 + 99)
    assert not exe.done
    exe.advance(T0 + 100)
    assert exe.result().result is Result.R_SUCCESS


def test_optional_group_leaves_variable_unchanged():
    exe = _start(
        """
        parameters {
          variable { name: "a" value: "keep" }
          variable { name: "b" }
        }
        state {
          name: "Start"
          case { regexp: "x(?P<a>A)?(?P<b>B)" goto: "End" }
        }
        """
    )
    exe.feed(b"xB", T0)
    assert exe.result().variables == {"a": "keep", "b": "B"}


def test_user_defined_end_state_runs():
    exe = _start(
        """
        state { name: "Start" case { regexp: "bye" goto: "End" } }
        state { name: "End" send_first: "exit\\n" case { goto: "End" } }
        """
    )
    exe.feed(b"bye", T0)
    assert exe.done
    assert exe.take_output() == b"exit\n"


def test_eof_after_data_is_matched_first():
    exe = _start(
        'state { name: "Start" case { regexp: "last" result: R_SUCCESS'
        ' goto: "End" } }'
    )
    exe.feed(b"the last line", T0)
    exe.feed_eof(T0)
    assert exe.result().result is Result.R_SUCCESS


def test_entry_signals_precede_leftover_eof():
    # Data and EOF committed together: Start matches and transitions to Finish
    # with S_EOF still queued; Finish's entry NO_SIGNAL must run before S_EOF.
    exe = _start(
        """
        state { name: "Start" case { regexp: "bye" goto: "Finish" } }
        state { name: "Finish" case { result: R_SUCCESS goto: "End" } }
        """,
        buffer=BufferConfig(
            buffer_size=1024, chunk_size=128, chunk_interval_ms=100
        ),
    )
    exe.feed(b"bye", T0 + 10)
    exe.feed_eof(T0 + 10)
    exe.advance(T0 + 100)
    assert exe.result().result is Result.R_SUCCESS


def test_eof_handled_without_goto_does_not_stall():
    # A state with no regexp cases that handles S_EOF without a goto must not
    # re-inject S_EOF in a tight loop; the state timer must still fire.
    exe = _start(
        """
        state {
          name: "Start"
          timeout_ms: 500
          case { signal: S_EOF log_message: "saw eof" }
          case { signal: S_TIMEOUT result: R_SUCCESS goto: "End" }
        }
        """
    )
    exe.feed_eof(T0)
    assert not exe.done
    exe.advance(T0 + 500)
    assert exe.result().result is Result.R_SUCCESS


def test_stream_error_raises_s_error():
    exe = _start('state { name: "Start" case { regexp: "x" goto: "End" } }')
    exe.feed_eof(T0, error="connection reset")
    res = exe.result()
    assert res.result is Result.R_FAILURE
    assert res.result_message == "Error in state 'Start': connection reset"


def test_write_failure_raises_s_error():
    exe = _start('state { name: "Start" case { regexp: "x" goto: "End" } }')
    exe.write_failed(T0, "broken pipe")
    assert exe.result().result_message == "Error in state 'Start': broken pipe"


def test_signal_reason_matching_and_capture():
    exe = _start(
        """
        parameters { variable { name: "why" } }
        state {
          name: "Start"
          case { regexp: "x" goto: "End" }
          case {
            signal: S_ERROR
            signal_reason: "reset by (?P<why>\\\\w+)"
            result: R_FAILURE
            result_message: "peer: {{{V.why.Value}}}"
            goto: "End"
          }
        }
        """
    )
    exe.feed_eof(T0, error="connection reset by peer")
    res = exe.result()
    assert res.result_message == "peer: peer"
    assert res.variables["why"] == "peer"


def test_events_are_reported_as_they_happen():
    events = []
    exe = _start(
        'state { name: "Start" case { regexp: "x" goto: "End" } }',
        on_event=events.append,
    )
    kinds = [e.WhichOneof("event") for e in events]
    assert kinds == ["machine_start", "state_change"]
    exe.feed(b"x", T0 + 5)
    kinds = [e.WhichOneof("event") for e in events]
    assert kinds == [
        "machine_start",
        "state_change",
        "case_match",
        "state_change",
        "case_match",
        "machine_end",
    ]
    assert events[2].timestamp_ms == T0 + 5
    assert exe.result().state_path == ("Start",)


def test_api_errors():
    exe = Execution(
        text_format.Parse(
            'state { name: "Start" case { regexp: "x" goto: "End" } }',
            pb.Machine(),
        )
    )
    with pytest.raises(RuntimeError):
        exe.advance(T0)
    with pytest.raises(RuntimeError):
        exe.result()
    with pytest.raises(ValueError, match="does not declare variable"):
        Execution(exe.machine, variables={"nope": "1"})
    exe.start(T0)
    with pytest.raises(RuntimeError):
        exe.start(T0)
