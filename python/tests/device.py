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

"""A scripted device for tests that run machines over real transports."""

from collections.abc import Callable
import os
import threading
import time


class ScriptedDevice(threading.Thread):
    """Plays a device: waits for expected input, then replies.

    The script is a list of (expect, reply) steps. Each step waits until the
    machine has written `expect` (if not None), then writes `reply` (if not
    None). Afterwards the device optionally closes its output (EOF).
    """

    def __init__(
        self,
        read: Callable[[], bytes],
        write: Callable[[bytes], None],
        script: list[tuple[str | None, str | None]],
        *,
        close: Callable[[], None] | None = None,
        timeout: float = 10.0,
    ):
        super().__init__(daemon=True)
        self._read = read
        self._write = write
        self._script = script
        self._close = close
        self._timeout = timeout
        self.received = ""
        self.error: Exception | None = None

    def run(self) -> None:
        try:
            pos = 0
            deadline = time.monotonic() + self._timeout
            for expect, reply in self._script:
                if expect is not None:
                    while expect not in self.received[pos:]:
                        if time.monotonic() > deadline:
                            raise TimeoutError(
                                f"device never received {expect!r};"
                                f" got {self.received!r}"
                            )
                        data = self._read()
                        if not data:
                            raise EOFError(f"EOF waiting for {expect!r}")
                        self.received += data.decode("utf-8", "replace")
                    pos = self.received.index(expect, pos) + len(expect)
                if reply is not None:
                    self._write(reply.encode())
            if self._close is not None:
                self._close()
        except Exception as e:  # Reported by the test via check().
            self.error = e

    def check(self) -> None:
        """Waits for the device to finish, raising any error it hit."""
        self.join(self._timeout)
        if self.error is not None:
            raise self.error


def pipe_pair():
    """Connects a machine and a device with two pipes.

    Returns:
      (machine_read_fd, machine_write_fd, device_read, device_write,
      device_close).
    """
    to_machine_r, to_machine_w = os.pipe()
    to_device_r, to_device_w = os.pipe()

    def device_read() -> bytes:
        return os.read(to_device_r, 4096)

    def device_write(data: bytes) -> None:
        os.write(to_machine_w, data)

    def device_close() -> None:
        os.close(to_machine_w)

    return to_machine_r, to_device_w, device_read, device_write, device_close
