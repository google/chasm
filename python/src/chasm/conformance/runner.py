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

"""Runs the language-neutral conformance cases (spec/conformance).

This is the Python engine's runner, as described in porting guide section 7.2.
The engine does no I/O and reads no clock, so the runner drives it directly
with virtual time: a step's effects are complete when the call returns, so
there is no need to wait for the engine to settle.
"""

from collections.abc import Iterator
import dataclasses
import pathlib
import re

from google.protobuf import text_format

from chasm import compiled
from chasm.buffer import BufferConfig
from chasm.conformance.v1 import conformance_pb2
from chasm.engine import Execution
from chasm.enums import Result

# The virtual time at which every case starts: 2026-01-01T00:00:00Z.
EPOCH_MS = 1_767_225_600_000

# The default environment: data is committed as soon as it is received.
DEFAULT_BUFFER_SIZE = 4096
DEFAULT_CHUNK_INTERVAL_MS = 100


@dataclasses.dataclass(frozen=True)
class LoadedCase:
    """A conformance case and the file it was read from."""

    path: pathlib.Path
    case: conformance_pb2.Case


def load_cases(cases_dir: str | pathlib.Path) -> Iterator[LoadedCase]:
    """Loads the cases under cases_dir, in path order.

    Args:
      cases_dir: The directory of cases (spec/conformance/cases).

    Yields:
      Each case.

    Raises:
      ValueError: A case does not parse, or its name does not match its path.
    """
    cases_dir = pathlib.Path(cases_dir)
    for path in sorted(cases_dir.rglob("*.textproto")):
        try:
            case = text_format.Parse(path.read_text(), conformance_pb2.Case())
        except text_format.ParseError as e:
            raise ValueError(f"{path}: {e}") from e
        want = path.relative_to(cases_dir).with_suffix("").as_posix()
        if case.name != want:
            raise ValueError(
                f"{path}: case name {case.name!r} does not match its path"
                f" (want {want!r})"
            )
        yield LoadedCase(path, case)


def load_known_failures(path: str | pathlib.Path) -> dict[str, str]:
    """Loads a known failures file, returning the reason for each case."""
    known = text_format.Parse(
        pathlib.Path(path).read_text(), conformance_pb2.KnownFailures()
    )
    return {f.case: f.reason for f in known.failure}


def run_case(case: conformance_pb2.Case) -> list[str]:
    """Runs a conformance case against the engine.

    Args:
      case: The case.

    Returns:
      A description of each way the engine's behaviour differed from the
      expectation. An empty list means the case passed.
    """
    return _Run(case).execute()


class _Run:
    """One run of a conformance case."""

    def __init__(self, case: conformance_pb2.Case):
        self._case = case
        self._failures: list[str] = []
        self._now = EPOCH_MS
        self._written = ""
        self._consumed = 0
        self._exe: Execution | None = None

    def _fail(self, message: str) -> None:
        self._failures.append(message)

    def execute(self) -> list[str]:
        """Runs the case, returning the failures."""
        c = self._case
        expect = c.expect
        try:
            machine = compiled.compile_machine(c.machine)
        except compiled.ValidationError as e:
            if not expect.HasField("rejected"):
                self._fail(f"machine was rejected by validation: {e}")
            return self._failures
        if expect.HasField("rejected"):
            self._fail(
                "machine was accepted, want it rejected by validation"
                f" ({expect.rejected.reason})"
            )
            return self._failures
        if not expect.HasField("run"):
            self._fail("case has no expectation")
            return self._failures

        env = c.env
        size = env.buffer_size or DEFAULT_BUFFER_SIZE
        config = BufferConfig(
            buffer_size=size,
            chunk_size=env.chunk_size or size,
            chunk_interval_ms=env.chunk_interval_ms
            or DEFAULT_CHUNK_INTERVAL_MS,
        )
        try:
            self._exe = Execution(
                machine,
                variables={v.name: v.value for v in c.input},
                buffer=config,
            )
        except ValueError as e:
            self._fail(f"invalid input: {e}")
            return self._failures

        self._exe.start(self._now)
        for i, step in enumerate(c.step):
            if not self._step(i, step):
                break
        self._check(expect.run)
        return self._failures

    def _step(self, i: int, step: conformance_pb2.Step) -> bool:
        """Performs a step, reporting False if the case cannot continue."""
        exe = self._exe
        kind = step.WhichOneof("step")
        if kind == "device_send":
            exe.feed(step.device_send.encode("utf-8"), self._now)
        elif kind == "expect_written":
            return self._expect_written(i, step.expect_written)
        elif kind == "advance_ms":
            self._now += step.advance_ms
            exe.advance(self._now)
        elif kind == "device_close":
            exe.feed_eof(self._now)
        elif kind == "cancel":
            exe.cancel(self._now)
        else:
            self._fail(f"step {i}: unsupported or empty step")
            return False
        return True

    def _expect_written(self, i: int, want: str) -> bool:
        self._written += self._exe.take_output().decode(
            "utf-8", "surrogateescape"
        )
        got = self._written[self._consumed :]
        if not got.startswith(want):
            self._fail(f"step {i}: machine wrote {got!r}, want {want!r}")
            return False
        self._consumed += len(want)
        return True

    def _check(self, want: conformance_pb2.Run) -> None:
        """Compares the outcome with the expectation."""
        exe = self._exe
        if not exe.done:
            self._fail(
                "machine did not terminate after the last step (virtual time"
                f" {self._now - EPOCH_MS}ms); add steps (e.g. advance_ms or"
                " device_close)"
            )
            return
        res = exe.result()
        if res.result != want.result:
            self._fail(
                f"result = {res.result.name}, want {Result(want.result).name}"
                f" (message {res.result_message!r})"
            )
        which = want.WhichOneof("result_message_match")
        if which == "result_message":
            if res.result_message != want.result_message:
                self._fail(
                    f"result message = {res.result_message!r}, want"
                    f" {want.result_message!r}"
                )
        elif which == "result_message_regex":
            try:
                ok = re.fullmatch(want.result_message_regex, res.result_message)
            except re.error as e:
                self._fail(f"invalid result_message_regex: {e}")
            else:
                if not ok:
                    self._fail(
                        f"result message = {res.result_message!r}, want match"
                        f" for {want.result_message_regex!r}"
                    )
        if want.state_path and list(res.state_path) != list(want.state_path):
            self._fail(
                f"state path = {list(res.state_path)}, want"
                f" {list(want.state_path)}"
            )
        for v in want.final_variable:
            if v.name not in res.variables:
                self._fail(f"final variable {v.name!r} is not declared")
            elif res.variables[v.name] != v.value:
                self._fail(
                    f"final variable {v.name} = {res.variables[v.name]!r}, want"
                    f" {v.value!r}"
                )
        if want.history_excludes:
            text = text_format.MessageToString(res.history)
            for excluded in want.history_excludes:
                if excluded in text:
                    self._fail(
                        f"history contains {excluded!r}, which must not appear"
                    )
