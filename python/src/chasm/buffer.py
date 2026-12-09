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

"""The sliding window input buffer (porting guide section 2), without I/O.

This is a port of the Go engine's Buffer (go/chasm/buffer.go). Data received
from the device waits in a queue, and is committed to the window the machine
matches against only when the machine asks for more (`next`), so the machine
sees data at the same pace as with the Go engine:

* Received data is pulled from the queue in pieces of at most `chunk_size`,
  and committed once the window would exceed `buffer_size - chunk_size`, or
  when a `chunk_interval_ms` ticker fires. With `chunk_size == buffer_size`,
  data is committed as soon as it is pulled.
* Each commit pauses pulling until the next `next()`. A `next()` made while
  pulling is remembered, and resumes pulling straight after the next commit.
* A full window drops its oldest `chunk_size` characters on `next()`.
* `flush_all()` discards the window and everything received but not yet
  committed, then keeps discarding data until none has arrived for two chunk
  intervals (the in-flight data a real transport may still deliver).

Received bytes are decoded as UTF-8 incrementally, so a character split across
reads is decoded correctly. Invalid bytes are kept as lone surrogates
(`errors="surrogateescape"`), which encode back to the original bytes.
"""

import codecs
from collections import deque
from collections.abc import Callable
import dataclasses

from chasm._scheduler import Scheduler
from chasm._scheduler import Timer

# Defaults, as in the Go engine.
DEFAULT_BUFFER_SIZE = 1024
DEFAULT_CHUNK_SIZE = 128
DEFAULT_CHUNK_INTERVAL_MS = 100


@dataclasses.dataclass(frozen=True)
class BufferConfig:
    """Input buffer settings.

    Attributes:
      buffer_size: The maximum size of the window, in characters.
      chunk_size: How much to read at a time, and how much a full window
        drops.
      chunk_interval_ms: How long received data may wait before it is
        committed.
    """

    buffer_size: int = DEFAULT_BUFFER_SIZE
    chunk_size: int = DEFAULT_CHUNK_SIZE
    chunk_interval_ms: int = DEFAULT_CHUNK_INTERVAL_MS

    def __post_init__(self):
        for field in dataclasses.fields(self):
            if getattr(self, field.name) <= 0:
                raise ValueError(f"{field.name} must be positive")


@dataclasses.dataclass(frozen=True)
class StreamEnd:
    """The end of the input stream.

    Attributes:
      reason: A description, for example "EOF" or an error message.
      error: Whether the stream ended with an error rather than EOF.
    """

    reason: str = "EOF"
    error: bool = False


class Buffer:
    """The input buffer. See the module docstring."""

    def __init__(
        self,
        scheduler: Scheduler,
        config: BufferConfig | None = None,
    ):
        self.config = config or BufferConfig()
        self._scheduler = scheduler
        # The consumer's callbacks (see attach()), and data committed while
        # no consumer was attached.
        self._on_commit: Callable[[str], None] | None = None
        self._on_drained: Callable[[], None] | None = None
        self._unclaimed: list[str] = []

        self._window = ""
        self._end: StreamEnd | None = None  # Committed end of stream.

        self._decoder = codecs.getincrementaldecoder("utf-8")("surrogateescape")
        self._queue: deque[str] = deque()  # Received, not yet pulled.
        self._queue_end: StreamEnd | None = None  # Received end of stream.
        self._end_pulled = False
        self._chunks: list[str] = []  # Pulled, not yet committed.
        self._chunks_size = 0
        self._pending_end: StreamEnd | None = None

        self._pulling = False
        self._resume = False  # A next() arrived while pulling.

        self._drain_timer: Timer | None = None
        self._ticker = scheduler.ticker(
            self._tick, self.config.chunk_interval_ms
        )

    @property
    def scheduler(self) -> Scheduler:
        """The scheduler whose clock the buffer runs on."""
        return self._scheduler

    # The consumer's view.

    def attach(
        self, on_commit: Callable[[str], None], on_drained: Callable[[], None]
    ) -> None:
        """Attaches a consumer, such as a machine execution.

        `on_commit` is called with each piece of data committed to the window,
        starting with any committed while no consumer was attached, and
        `on_drained` when a flush_all() has finished draining.

        Args:
          on_commit: Called with committed data.
          on_drained: Called when draining finishes.
        """
        self._on_commit = on_commit
        self._on_drained = on_drained
        unclaimed, self._unclaimed = self._unclaimed, []
        for data in unclaimed:
            on_commit(data)

    def detach(self) -> None:
        """Detaches the consumer, keeping data committed meanwhile."""
        self._on_commit = None
        self._on_drained = None

    @property
    def draining(self) -> bool:
        """Whether a flush_all() is still discarding in-flight data."""
        return self._drain_timer is not None

    def peek(self) -> tuple[str, StreamEnd | None]:
        """Returns the window, and the end of stream if it has been reached.

        Callers should process the returned data before acting on the end of
        stream.
        """
        return self._window, self._end

    def next(self) -> None:
        """Asks for more data, first dropping the oldest data if full."""
        if len(self._window) >= self.config.buffer_size:
            self.flush(self.config.chunk_size)
        if self._pulling:
            self._resume = True
        else:
            self._pulling = True
        self._pump()

    def flush(self, n: int) -> None:
        """Discards the oldest n characters of the window."""
        self._window = self._window[n:]

    def flush_all(self) -> None:
        """Discards the window and in-flight data, then drains (see above).

        `draining` is True until the drain completes, when the consumer's
        `on_drained` is called and pulling pauses until the next `next()`.
        """
        self._window = ""
        self._discard_received()
        self._pulling = True
        self._restart_drain()

    # The producer's view.

    def feed(self, data: bytes) -> None:
        """Receives data from the device."""
        self._receive(self._decoder.decode(data))

    def feed_end(self, end: StreamEnd) -> None:
        """Receives the end of the stream (EOF or an error)."""
        if self._queue_end is not None:
            return
        self._receive(self._decoder.decode(b"", final=True))
        self._queue_end = end
        self._pump()

    def close(self) -> None:
        """Stops the buffer's timers."""
        self._ticker.stop()
        if self._drain_timer is not None:
            self._drain_timer.stop()
            self._drain_timer = None

    # Internals.

    def _receive(self, text: str) -> None:
        if not text:
            return
        if self.draining:
            self._restart_drain()  # Discard it, and keep draining.
            return
        self._queue.append(text)
        self._pump()

    def _pump(self) -> None:
        """Pulls and commits data, as far as the pacing allows."""
        if self.draining:
            self._discard_received()
            return
        size = self.config.buffer_size - self.config.chunk_size
        while self._pulling:
            if self._end_pulled:
                # No more data will arrive: commit what there is (perhaps
                # nothing), so the consumer sees the end of stream.
                self._commit()
            elif self._queue:
                head = self._queue.popleft()
                piece, rest = (
                    head[: self.config.chunk_size],
                    head[self.config.chunk_size :],
                )
                if rest:
                    self._queue.appendleft(rest)
                self._chunks.append(piece)
                self._chunks_size += len(piece)
                if len(self._window) + self._chunks_size > size:
                    self._commit()
            elif self._queue_end is not None:
                self._end_pulled = True
                self._pending_end = self._queue_end
            else:
                return

    def _commit(self) -> None:
        data = "".join(self._chunks)
        self._chunks.clear()
        self._chunks_size = 0
        if self._pending_end is not None:
            self._end = self._pending_end
        self._window += data
        self._pulling = self._resume
        self._resume = False
        if self._on_commit is not None:
            self._on_commit(data)
        else:
            self._unclaimed.append(data)

    def _tick(self) -> None:
        if self._pulling and self._chunks and not self.draining:
            self._commit()
            self._pump()

    def _discard_received(self) -> None:
        """Discards data received but not committed, keeping any end."""
        self._queue.clear()
        self._chunks.clear()
        self._chunks_size = 0
        if self._queue_end is not None:
            self._end = self._queue_end
            self._end_pulled = True

    def _restart_drain(self) -> None:
        if self._drain_timer is None:
            self._drain_timer = self._scheduler.timer(
                self._drained, 2 * self.config.chunk_interval_ms
            )
        else:
            self._drain_timer.reset(2 * self.config.chunk_interval_ms)

    def _drained(self) -> None:
        self._drain_timer = None
        self._discard_received()
        self._window = ""
        self._pulling = False
        self._resume = False
        if self._on_drained is not None:
            self._on_drained()
