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

"""Human-readable views of machines and run histories.

These match the views of the Go `chasm` command (`chasm dump`, and
`chasm run --output`), so either engine's CLI shows a run the same way:

    events   Chronological event stream: state changes, case matches, logs
    buffer   Raw device buffer captured during the run
    result   Final result and result message
    vars     Variables and their values (secret values redacted)
    mermaid  Mermaid state diagram of states and transitions
    raw      The Protobuf text of the input (not redacted)
    all      All views except raw

A saved run (`--save`) is JSON Lines: one History per line, in JSON with the
schema's field names.
"""

from collections.abc import Iterable
import dataclasses
import datetime
import json
import os
from typing import TextIO

from google.protobuf import json_format
from google.protobuf import text_format

from chasm.durations import format_duration_ms
from chasm.enums import Result
from chasm.enums import Signal
from chasm.v1 import chasm_pb2

REDACTED = "<secret_redacted>"

_RULE = "=" * 40

_VIEW_NAMES = {
    "events": "events",
    "event": "events",
    "buffer": "buffer",
    "buf": "buffer",
    "result": "result",
    "res": "result",
    "vars": "vars",
    "var": "vars",
    "variables": "vars",
    "raw": "raw",
    "proto": "raw",
    "mermaid": "mermaid",
    "graph": "mermaid",
    "diagram": "mermaid",
}


@dataclasses.dataclass(frozen=True)
class Views:
    """The views to render."""

    events: bool = False
    buffer: bool = False
    result: bool = False
    vars: bool = False
    raw: bool = False
    mermaid: bool = False


DEFAULT_VIEWS = Views(result=True, vars=True, events=True)


def parse_views(values: Iterable[str]) -> Views:
    """Parses view names, each possibly a comma-separated list.

    Args:
      values: The names, for example ["events,vars", "buffer"]. None or empty
        selects the default views: result, vars and events.

    Returns:
      The selected views.

    Raises:
      ValueError: A name is not a view.
    """
    selected: set[str] = set()
    given = False
    for value in values or ():
        given = True
        for part in value.split(","):
            name = part.strip().lower()
            if not name:
                continue
            if name == "all":
                selected |= {"events", "buffer", "result", "vars", "mermaid"}
            elif name in _VIEW_NAMES:
                selected.add(_VIEW_NAMES[name])
            else:
                raise ValueError(
                    f"unknown output view {part.strip()!r} (expected events,"
                    " buffer, result, vars, mermaid, raw or all)"
                )
    if not given:
        return DEFAULT_VIEWS
    return Views(**{name: True for name in selected})


def render_histories(
    out: TextIO, histories: list[chasm_pb2.History], views: Views
) -> None:
    """Writes the selected views of each history of a run in turn."""
    if views.raw:
        for h in histories:
            out.write(text_format.MessageToString(h) + "\n")
    for i, h in enumerate(histories):
        _render_history(out, h, views, i, len(histories))


def render_machine(out: TextIO, m: chasm_pb2.Machine, views: Views) -> None:
    """Writes the selected views of a machine definition."""
    if views.raw:
        out.write(text_format.MessageToString(m) + "\n")
    out.write(f"Machine: {m.name}\n")
    if m.description:
        out.write(f"Description: {m.description}\n")
    if views.vars:
        _render_variables(out, m)
    if views.mermaid:
        out.write("=== Mermaid Diagram:\n" + generate_mermaid(m) + "\n")


def _render_history(
    out: TextIO, h: chasm_pb2.History, views: Views, index: int, total: int
) -> None:
    name = h.machine.name or f"Machine #{index + 1}"
    if total > 1:
        out.write(f"\n{_RULE}\n  MACHINE: {name}\n{_RULE}\n")
    if views.result:
        result, message = Result.R_UNKNOWN, ""
        for e in h.event:
            if e.HasField("machine_end"):
                result = Result(e.machine_end.result)
                message = e.machine_end.result_message
        out.write(f"Result: {result.name}\n")
        if message:
            out.write(f"Result Message: {message}\n")
        if h.start_time_ms > 0 and h.end_time_ms > 0:
            out.write(
                "Duration:"
                f" {format_duration_ms(h.end_time_ms - h.start_time_ms)}"
                f" (Start: {clock_time(h.start_time_ms)},"
                f" End: {clock_time(h.end_time_ms)})\n"
            )
    if views.vars:
        _render_variables(out, h.machine)
    if views.events:
        out.write("=== Events:\n")
        for e in h.event:
            out.write(format_event(e))
    if views.buffer:
        out.write("=== BEGIN BUFFER ===\n")
        out.write(h.buffer)
        if not h.buffer.endswith("\n"):
            out.write("\n")
        out.write("=== END BUFFER ===\n")
    if views.mermaid and h.HasField("machine"):
        out.write("=== Mermaid Diagram:\n" + generate_mermaid(h.machine) + "\n")


def _render_variables(out: TextIO, m: chasm_pb2.Machine) -> None:
    """Writes run-time variable values if present, else the declared ones."""
    out.write("=== Variables:\n")
    variables = list(m.runtime.variable) or list(m.parameters.variable)
    if not variables:
        out.write("  (none)\n")
        return
    for v in sorted(variables, key=lambda v: v.name):
        out.write(f"  {v.name}: {REDACTED if v.secret else v.value}\n")


def clock_time(ms: int) -> str:
    """Formats an epoch time in milliseconds as local HH:MM:SS.mmm."""
    t = datetime.datetime.fromtimestamp(ms / 1000)
    return t.strftime("%H:%M:%S.") + f"{t.microsecond // 1000:03d}"


def format_event(e: chasm_pb2.Event) -> str:
    """Formats an event as one or more timestamped lines."""
    ts = clock_time(e.timestamp_ms) if e.timestamp_ms > 0 else "--:--:--.---"
    p = f"[{ts}]"
    lines = []
    kind = e.WhichOneof("event")
    if kind == "machine_start":
        lines.append(f"{p} Machine started")
    elif kind == "state_change":
        sc = e.state_change
        lines.append(f"{p} Entered state {_quote(sc.state_name)}")
        if sc.sent:
            lines.append(f"{p} Sent initial: {_quote(sc.sent)}")
    elif kind == "case_match":
        cm = e.case_match
        label = cm.case_label or "(unlabelled)"
        lines.append(f"{p} Matched case {label} on {_quote(cm.matched_string)}")
        for v in cm.changed_variable:
            value = REDACTED if v.secret else v.value
            lines.append(
                f"{p} Variable {_quote(v.name)} set to {_quote(value)}"
            )
        if cm.sent:
            lines.append(f"{p} Sent: {_quote(cm.sent)}")
    elif kind == "machine_end":
        result = Result(e.machine_end.result).name
        lines.append(f"{p} Machine ended (Result: {result})")
    if e.log_message:
        lines.append(f"{p} Log: {e.log_message}")
    return "".join(line + "\n" for line in lines)


def _quote(s: str) -> str:
    """Quotes a string with escapes, like Go's %q."""
    return json.dumps(s, ensure_ascii=False)


def generate_mermaid(m: chasm_pb2.Machine) -> str:
    """Returns a Mermaid stateDiagram-v2 of the machine's transitions.

    Cases that set a result without a goto are drawn as transitions to [*].

    Args:
      m: The machine.

    Returns:
      The diagram.
    """
    lines = ["stateDiagram-v2"]
    if m.name:
        lines.append(f"    %% Machine: {m.name}")
    start = m.parameters.start_state or (m.state[0].name if m.state else "")
    if start:
        lines.append(f"    [*] --> {_mermaid_id(start)}")
    for s in m.state:
        source = _mermaid_id(s.name)
        if not source:
            continue
        for c in s.case:
            label = _case_label(c)
            if c.goto:
                target = _mermaid_id(c.goto)
                suffix = f": {_mermaid_label(label)}" if label else ""
                lines.append(f"    {source} --> {target}{suffix}")
            elif c.result != Result.R_UNKNOWN:
                result = Result(c.result).name
                full = f"{label} ({result})" if label else result
                lines.append(f"    {source} --> [*]: {_mermaid_label(full)}")
    return "\n".join(lines) + "\n"


def _case_label(c: chasm_pb2.Case) -> str:
    if c.label:
        return c.label
    if c.regexp:
        return "/" + _truncate(c.regexp, 30) + "/"
    if c.HasField("signal") and c.signal != Signal.S_UNKNOWN:
        return Signal(c.signal).name
    return ""


def _truncate(s: str, limit: int) -> str:
    return s if len(s) <= limit else s[: limit - 3] + "..."


def _mermaid_id(s: str) -> str:
    return s.translate(str.maketrans({" ": "_", "-": "_", ".": "_", "/": "_"}))


def _mermaid_label(s: str) -> str:
    for old, new in (
        (":", " -"),
        ("\n", " "),
        ('"', "'"),
        ("[", "("),
        ("]", ")"),
    ):
        s = s.replace(old, new)
    return s


def save_run(path: str, histories: list[chasm_pb2.History]) -> None:
    """Saves a run's histories as JSON Lines, readable by `chasm dump`."""
    lines = [
        json_format.MessageToJson(
            h, preserving_proto_field_name=True, indent=None
        )
        for h in histories
    ]
    with open(path, "w", encoding="utf-8", opener=_private) as f:
        f.write("".join(line + "\n" for line in lines))


def _private(path: str, flags: int) -> int:
    return os.open(path, flags, 0o600)  # The run may hold device output.


def parse_run(data: bytes) -> list[chasm_pb2.History]:
    """Parses a saved run (JSON Lines of Histories).

    Args:
      data: The file contents.

    Returns:
      The histories.

    Raises:
      ValueError: data is not a saved run.
    """
    histories = []
    for n, line in enumerate(data.decode("utf-8").splitlines(), 1):
        if not line.strip():
            continue
        h = chasm_pb2.History()
        try:
            json_format.Parse(line, h)
        except (json_format.ParseError, ValueError) as e:
            raise ValueError(f"line {n}: {e}") from e
        if not (h.event or h.HasField("machine")):
            raise ValueError(f"line {n}: not a History")
        histories.append(h)
    if not histories:
        raise ValueError("no histories found")
    return histories
