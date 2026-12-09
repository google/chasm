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

"""Testing machines without devices or real time (spec section 8.1).

`DualHarness` runs a machine under test (the client) against a machine that
emulates a device, connected in memory, on virtual time. A run takes
milliseconds however long the machines' timeouts and delays, and is
deterministic:

    harness = DualHarness(
        chasm.load_machine("samples/cisco_show_version.yaml"),
        chasm.load_machine("examples/mockdevice/cisco.yaml"),
        client_variables={"username": "admin", "password": "hunter2"},
    )
    client, device = harness.run()
    assert client.result is chasm.Result.R_SUCCESS
"""

from collections.abc import Mapping
import dataclasses

from chasm.buffer import BufferConfig
from chasm.compiled import CompiledMachine
from chasm.engine import Execution
from chasm.engine import RunResult
from chasm.v1 import chasm_pb2

# Commit received data immediately, so runs do not wait for chunk intervals.
IMMEDIATE = BufferConfig(buffer_size=4096, chunk_size=4096)

# The virtual time at which runs start: 2026-01-01T00:00:00Z.
EPOCH_MS = 1_767_225_600_000


@dataclasses.dataclass(frozen=True)
class HarnessResult:
    """The outcome of a DualHarness run.

    Attributes:
      client: The client machine's result.
      device: The device machine's result. Each machine's input is closed
        (EOF) once the other ends.
      elapsed_ms: The virtual time the client took.
    """

    client: RunResult
    device: RunResult
    elapsed_ms: int

    def __iter__(self):
        return iter((self.client, self.device))


class DualHarness:
    """Runs a client machine against a device machine. See the module."""

    def __init__(
        self,
        client: chasm_pb2.Machine | CompiledMachine,
        device: chasm_pb2.Machine | CompiledMachine,
        *,
        client_variables: Mapping[str, str] | None = None,
        device_variables: Mapping[str, str] | None = None,
        buffer: BufferConfig = IMMEDIATE,
    ):
        """Prepares a run.

        Args:
          client: The machine under test.
          device: The machine emulating the device.
          client_variables: Initial variable values for the client.
          device_variables: Initial variable values for the device.
          buffer: Input buffer settings for both machines.
        """
        self.client = Execution(
            client, variables=client_variables, buffer=buffer
        )
        self.device = Execution(
            device, variables=device_variables, buffer=buffer
        )

    def run(self, *, limit_ms: int = 3_600_000) -> HarnessResult:
        """Runs both machines until the client ends.

        Args:
          limit_ms: The most virtual time to allow.

        Returns:
          The results.

        Raises:
          TimeoutError: The client did not end within limit_ms.
          RuntimeError: Both machines are waiting for each other, with no
            timer that could end the wait.
        """
        now = EPOCH_MS
        client, device = self.client, self.device
        device.start(now)
        client.start(now)
        device_closed = False
        while not client.done:
            if self._exchange(now):
                continue
            if device.done and not device_closed:
                # The device has ended, so the client's input closes (EOF).
                device_closed = True
                client.feed_eof(now)
                continue
            deadlines = [
                d
                for d in (client.next_deadline(), device.next_deadline())
                if d is not None
            ]
            if not deadlines:
                raise RuntimeError("the machines are waiting for each other")
            now = max(now, min(deadlines))
            if now - EPOCH_MS > limit_ms:
                raise TimeoutError(
                    f"the client did not end within {limit_ms}ms"
                )
            device.advance(now)
            client.advance(now)
        # Deliver the client's final output, then close the device's input.
        self._exchange(now)
        while not device.done:
            device.feed_eof(now)
            if device.done:
                break
            deadline = device.next_deadline()
            if deadline is None or deadline - EPOCH_MS > limit_ms:
                device.cancel(now, "the client ended")
                break
            now = max(now, deadline)
            device.advance(now)
        return HarnessResult(client.result(), device.result(), now - EPOCH_MS)

    def _exchange(self, now: int) -> bool:
        """Delivers each machine's output to the other; reports any moved."""
        moved = False
        data = self.client.take_output()
        if data and not self.device.done:
            self.device.feed(data, now)
            moved = True
        data = self.device.take_output()
        if data and not self.client.done:
            self.client.feed(data, now)
            moved = True
        return moved
