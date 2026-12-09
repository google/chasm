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

"""Drivers: run machines over real transports, in real time.

The engine (`chasm.engine.Execution`) does no I/O. A driver connects it to a
transport and the clock:

    with chasm.transport.spawn("bash") as t:
        result = chasm.run(machine, t, variables={"username": "admin"})

`Session` runs several machines in turn over one transport, sharing its input
buffer, so output a machine has not consumed is seen by the next. `run_async`
is the asyncio equivalent of `run`, for asyncio streams.
"""

import asyncio
from collections.abc import Callable
from collections.abc import Mapping
import queue
import selectors
import threading
import time

from chasm._scheduler import Scheduler
from chasm.buffer import Buffer
from chasm.buffer import BufferConfig
from chasm.buffer import StreamEnd
from chasm.compiled import CompiledMachine
from chasm.engine import Execution
from chasm.engine import RunResult
from chasm.transport import Transport
from chasm.v1 import chasm_pb2

# How much to read from a transport at a time.
_READ_SIZE = 65536
# How often to check a cancellation event, at most.
_CANCEL_POLL_S = 0.05

Machine = chasm_pb2.Machine | CompiledMachine
EventCallback = Callable[[chasm_pb2.Event], None]
# Called with each piece of data received, and the execution it is for.
ReceiveCallback = Callable[[bytes, Execution], None]


class RealClock:
    """Milliseconds since the epoch, which never go backwards.

    Timestamps start at the wall-clock time, and advance with the monotonic
    clock, so timers are unaffected by changes to the system clock.
    """

    def __init__(self):
        self._epoch_ms = time.time_ns() // 1_000_000
        self._start = time.monotonic_ns()

    def __call__(self) -> int:
        return self._epoch_ms + (time.monotonic_ns() - self._start) // 1_000_000


class Session:
    """A transport on which machines run in turn, sharing one input buffer.

    The transport is not closed by the session.
    """

    def __init__(
        self,
        transport: Transport,
        *,
        buffer: BufferConfig | None = None,
        clock: Callable[[], int] | None = None,
    ):
        """Prepares a session.

        Args:
          transport: The transport.
          buffer: Input buffer settings.
          clock: The time in milliseconds; defaults to a RealClock.
        """
        self._transport = transport
        self._clock = clock or RealClock()
        self._buffer = Buffer(Scheduler(self._clock()), buffer)
        self._buffer.next()
        fileno = transport.fileno()
        self._source: _Source = (
            _SelectorSource(transport, fileno)
            if fileno is not None
            else _ThreadSource(transport)
        )

    def __enter__(self) -> "Session":
        return self

    def __exit__(self, *exc_info) -> None:
        self.close()

    def close(self) -> None:
        """Stops the session's buffer and reader."""
        self._buffer.close()
        self._source.close()

    def run(
        self,
        machine: Machine,
        *,
        variables: Mapping[str, str] | None = None,
        cancel: threading.Event | None = None,
        on_event: EventCallback | None = None,
        on_receive: ReceiveCallback | None = None,
    ) -> RunResult:
        """Runs a machine to End.

        Pressing Ctrl-C (KeyboardInterrupt) cancels the machine, which then
        runs its S_CANCEL handling; a second Ctrl-C propagates.

        Args:
          machine: The machine.
          variables: Initial variable values (each must be declared).
          cancel: Setting this event cancels the machine (S_CANCEL).
          on_event: Called with each history event as it is recorded.
          on_receive: Called with each piece of data received from the
            device, before the machine sees it.

        Returns:
          The outcome.

        Raises:
          ValidationError: The machine definition is invalid.
          ValueError: A variable is not declared by the machine.
        """
        exe = Execution(
            machine, variables=variables, buffer=self._buffer, on_event=on_event
        )
        exe.start(self._clock())
        cancelled = False
        while not exe.done:
            try:
                self._flush(exe)
                if exe.done:
                    break
                now = self._clock()
                if cancel is not None and cancel.is_set() and not cancelled:
                    cancelled = True
                    exe.cancel(now)
                    continue
                item = self._source.wait(self._timeout(exe, now, cancel))
                now = self._clock()
                if isinstance(item, bytes):
                    if on_receive is not None:
                        on_receive(item, exe)
                    exe.feed(item, now)
                elif isinstance(item, StreamEnd):
                    if item.error:
                        exe.feed_eof(now, item.reason)
                    else:
                        exe.feed_eof(now)
                else:
                    exe.advance(now)
            except KeyboardInterrupt:
                if cancelled:
                    raise
                cancelled = True
                if cancel is not None:
                    cancel.set()
                exe.cancel(self._clock(), "interrupted")
        self._flush(exe)  # Data sent by the final case.
        return exe.result()

    def _flush(self, exe: Execution) -> None:
        data = exe.take_output()
        if not data:
            return
        try:
            self._transport.write(data)
        except OSError as e:
            if not exe.done:
                exe.write_failed(self._clock(), str(e))

    @staticmethod
    def _timeout(
        exe: Execution, now: int, cancel: threading.Event | None
    ) -> float | None:
        deadline = exe.next_deadline()
        timeout = None if deadline is None else max(0, deadline - now) / 1000
        if cancel is not None:
            timeout = (
                _CANCEL_POLL_S
                if timeout is None
                else min(timeout, _CANCEL_POLL_S)
            )
        return timeout


def run(
    machine: Machine,
    transport: Transport,
    *,
    variables: Mapping[str, str] | None = None,
    buffer: BufferConfig | None = None,
    cancel: threading.Event | None = None,
    on_event: EventCallback | None = None,
    clock: Callable[[], int] | None = None,
) -> RunResult:
    """Runs a machine to End over a transport. See `Session.run`.

    Args:
      machine: The machine.
      transport: The transport (not closed afterwards).
      variables: Initial variable values (each must be declared).
      buffer: Input buffer settings.
      cancel: Setting this event cancels the machine (S_CANCEL).
      on_event: Called with each history event as it is recorded.
      clock: The time in milliseconds; defaults to a RealClock.

    Returns:
      The outcome.
    """
    with Session(transport, buffer=buffer, clock=clock) as session:
        return session.run(
            machine, variables=variables, cancel=cancel, on_event=on_event
        )


async def run_async(
    machine: Machine,
    reader: asyncio.StreamReader,
    writer: asyncio.StreamWriter,
    *,
    variables: Mapping[str, str] | None = None,
    buffer: BufferConfig | None = None,
    cancel: asyncio.Event | None = None,
    on_event: EventCallback | None = None,
    clock: Callable[[], int] | None = None,
) -> RunResult:
    """Runs a machine to End over asyncio streams.

    Args:
      machine: The machine.
      reader: The stream to read device output from.
      writer: The stream to write to (not closed afterwards).
      variables: Initial variable values (each must be declared).
      buffer: Input buffer settings.
      cancel: Setting this event cancels the machine (S_CANCEL).
      on_event: Called with each history event as it is recorded.
      clock: The time in milliseconds; defaults to a RealClock.

    Returns:
      The outcome.
    """
    clock = clock or RealClock()
    exe = Execution(
        machine, variables=variables, buffer=buffer, on_event=on_event
    )
    exe.start(clock())
    read_task: asyncio.Future[bytes] | None = None
    cancel_task: asyncio.Future[bool] | None = None
    ended = False

    async def flush() -> None:
        data = exe.take_output()
        if not data:
            return
        try:
            writer.write(data)
            await writer.drain()
        except (ConnectionError, OSError) as e:
            if not exe.done:
                exe.write_failed(clock(), str(e))

    try:
        if cancel is not None:
            cancel_task = asyncio.ensure_future(cancel.wait())
        while not exe.done:
            await flush()
            if exe.done:
                break
            if read_task is None and not ended:
                read_task = asyncio.ensure_future(reader.read(_READ_SIZE))
            waits = {t for t in (read_task, cancel_task) if t is not None}
            deadline = exe.next_deadline()
            timeout = (
                None if deadline is None else max(0, deadline - clock()) / 1000
            )
            done, _ = await asyncio.wait(
                waits, timeout=timeout, return_when=asyncio.FIRST_COMPLETED
            )
            now = clock()
            if read_task is not None and read_task in done:
                task, read_task = read_task, None
                try:
                    data = task.result()
                except (ConnectionError, OSError) as e:
                    ended = True
                    exe.feed_eof(now, str(e))
                else:
                    if data:
                        exe.feed(data, now)
                    else:
                        ended = True
                        exe.feed_eof(now)
            elif cancel_task is not None and cancel_task in done:
                cancel_task = None
                exe.cancel(now)
            else:
                exe.advance(now)
        await flush()
    finally:
        for task in (read_task, cancel_task):
            if task is not None and not task.done():
                task.cancel()
    return exe.result()


class _Source:
    """Waits for data from a transport."""

    def wait(self, timeout: float | None) -> bytes | StreamEnd | None:
        """Returns data, the end of the stream, or None on timeout."""
        raise NotImplementedError

    def close(self) -> None:
        """Stops waiting for data."""


class _SelectorSource(_Source):
    """Waits with selectors, for transports with a file descriptor."""

    def __init__(self, transport: Transport, fileno: int):
        self._transport = transport
        self._selector = selectors.DefaultSelector()
        self._selector.register(fileno, selectors.EVENT_READ)
        self._ended = False

    def wait(self, timeout: float | None) -> bytes | StreamEnd | None:
        if self._ended:
            # Nothing more will arrive; just let the time pass.
            time.sleep(timeout if timeout is not None else _CANCEL_POLL_S)
            return None
        if not self._selector.select(timeout):
            return None
        try:
            data = self._transport.read(_READ_SIZE)
        except OSError as e:
            self._ended = True
            return StreamEnd(str(e) or type(e).__name__, error=True)
        if not data:
            self._ended = True
            return StreamEnd()
        return data

    def close(self) -> None:
        self._selector.close()


class _ThreadSource(_Source):
    """Reads in a background thread, for transports without a descriptor."""

    def __init__(self, transport: Transport):
        self._transport = transport
        self._queue: queue.Queue[bytes | StreamEnd] = queue.Queue()
        self._ended = False
        self._thread = threading.Thread(
            target=self._read, name="chasm-reader", daemon=True
        )
        self._thread.start()

    def _read(self) -> None:
        while True:
            try:
                data = self._transport.read(_READ_SIZE)
            except OSError as e:
                self._queue.put(
                    StreamEnd(str(e) or type(e).__name__, error=True)
                )
                return
            if not data:
                self._queue.put(StreamEnd())
                return
            self._queue.put(data)

    def wait(self, timeout: float | None) -> bytes | StreamEnd | None:
        if self._ended:
            time.sleep(timeout if timeout is not None else _CANCEL_POLL_S)
            return None
        try:
            item = self._queue.get(timeout=timeout)
        except queue.Empty:
            return None
        if isinstance(item, StreamEnd):
            self._ended = True
        return item
