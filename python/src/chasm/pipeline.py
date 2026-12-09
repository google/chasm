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

"""Multi-machine pipelines with variable chaining (spec section 7).

A pipeline runs machines in turn over one transport. Variables named as
chained are passed forward: once a machine succeeds, its values for them
override the initial values of later machines that declare them.

As in the Go engine's CLI, a machine succeeds if it ends with R_SUCCESS, or
reaches End without setting a result (R_UNKNOWN), as it did not fail. (Spec
section 7.3 counts R_UNKNOWN as unsuccessful.)

    pipeline = chasm.Pipeline([login, show_version], chained_vars={"hostname"})
    results = pipeline.run(transport, variables={"username": "admin"})
"""

from collections.abc import Callable
from collections.abc import Iterable
from collections.abc import Mapping
from collections.abc import Sequence
import threading
from typing import Literal

from chasm.buffer import BufferConfig
from chasm.compiled import CompiledMachine
from chasm.compiled import ValidationError
from chasm.compiled import compile_machine
from chasm.drivers import EventCallback
from chasm.drivers import ReceiveCallback
from chasm.drivers import Session
from chasm.engine import RunResult
from chasm.enums import Result
from chasm.transport import Transport
from chasm.v1 import chasm_pb2

OnError = Literal["halt", "continue"]


class Pipeline:
    """Machines run in turn over one transport, chaining variables."""

    def __init__(
        self,
        machines: Sequence[chasm_pb2.Machine | CompiledMachine],
        *,
        chained_vars: Iterable[str] = (),
        on_error: OnError = "halt",
        check_chaining: bool = True,
    ):
        """Prepares a pipeline.

        Args:
          machines: The machines, in the order to run them.
          chained_vars: The names of the variables to pass forward.
          on_error: Whether to "halt" at the first machine that does not
            succeed (spec section 7.3's default), or "continue".
          check_chaining: Whether to check the chaining rules (see
            validate()). A caller that sets initial values after checking them,
            as the CLI does for --vars, can skip the check here.

        Raises:
          ValidationError: A machine is invalid, or the pipeline breaks the
            chaining rules (see validate()).
          ValueError: on_error is invalid.
        """
        if on_error not in ("halt", "continue"):
            raise ValueError(
                f"on_error must be 'halt' or 'continue': {on_error!r}"
            )
        self.machines = [
            m if isinstance(m, CompiledMachine) else compile_machine(m)
            for m in machines
        ]
        self.chained_vars = frozenset(chained_vars)
        self.on_error = on_error
        problems = self.validate() if check_chaining else []
        if problems:
            raise ValidationError(problems)

    def validate(self) -> list[str]:
        """Checks the chaining rules of spec section 7.2.

        Every machine declaring a chained variable must give it the same
        secret attribute, and only the first may give it an initial value.

        Returns:
          The problems found (empty if none).
        """
        problems = []
        secret: dict[str, bool] = {}
        for m in self.machines:
            for name in sorted(self.chained_vars & m.variables.keys()):
                v = m.variables[name]
                if name not in secret:
                    secret[name] = v.secret
                    continue
                if v.secret != secret[name]:
                    problems.append(
                        f"machine {m.name!r}: chained variable {name!r} is"
                        f" {'' if v.secret else 'not '}secret, unlike in an"
                        " earlier machine"
                    )
                if v.value:
                    problems.append(
                        f"machine {m.name!r}: chained variable {name!r} has an"
                        " initial value, which only the first machine to"
                        " declare it may have"
                    )
        return problems

    def run(
        self,
        target: Transport | Session,
        *,
        variables: Mapping[str, str] | None = None,
        buffer: BufferConfig | None = None,
        cancel: threading.Event | None = None,
        on_event: EventCallback | None = None,
        on_start: Callable[[CompiledMachine], None] | None = None,
        on_result: Callable[[CompiledMachine, RunResult], None] | None = None,
        on_receive: ReceiveCallback | None = None,
    ) -> list[RunResult]:
        """Runs the machines.

        Args:
          target: The transport, or a session on it.
          variables: Initial variable values, applied to each machine that
            declares them. Chained values take precedence.
          buffer: Input buffer settings, if target is a transport.
          cancel: Setting this event cancels the running machine and stops
            the pipeline.
          on_event: Called with each history event as it is recorded.
          on_start: Called before each machine runs.
          on_result: Called with each machine's result.
          on_receive: Called with each piece of data received, and the
            execution it is for.

        Returns:
          The result of each machine that ran.
        """
        callbacks = (on_event, on_start, on_result, on_receive)
        if isinstance(target, Session):
            return self._run(target, variables, cancel, *callbacks)
        with Session(target, buffer=buffer) as session:
            return self._run(session, variables, cancel, *callbacks)

    def _run(
        self,
        session: Session,
        variables: Mapping[str, str] | None,
        cancel: threading.Event | None,
        on_event: EventCallback | None,
        on_start: Callable[[CompiledMachine], None] | None,
        on_result: Callable[[CompiledMachine, RunResult], None] | None,
        on_receive: ReceiveCallback | None,
    ) -> list[RunResult]:
        results = []
        chained: dict[str, str] = {}
        for m in self.machines:
            values = {
                name: value
                for name, value in {**(variables or {}), **chained}.items()
                if name in m.variables
            }
            if on_start is not None:
                on_start(m)
            result = session.run(
                m,
                variables=values,
                cancel=cancel,
                on_event=on_event,
                on_receive=on_receive,
            )
            results.append(result)
            if on_result is not None:
                on_result(m, result)
            if succeeded(result):
                for name in self.chained_vars & result.variables.keys():
                    chained[name] = result.variables[name]
            if cancel is not None and cancel.is_set():
                break
            if not succeeded(result) and self.on_error == "halt":
                break
        return results


def succeeded(result: RunResult) -> bool:
    """Whether a machine succeeded: R_SUCCESS, or End without a result."""
    return result.result in (Result.R_SUCCESS, Result.R_UNKNOWN)
