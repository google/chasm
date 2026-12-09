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

"""Timers for the sans-IO engine.

The engine never reads a clock. Its owner reports the time with each call, and
the scheduler fires the timers that are due, in deadline order (ties in the
order they were armed), as the Go engine's virtual clock does.
"""

from collections.abc import Callable
import heapq
import itertools


class Timer:
    """A one-shot or periodic timer, created by a Scheduler."""

    __slots__ = (
        "_callback",
        "_scheduler",
        "active",
        "deadline",
        "period",
        "seq",
    )

    def __init__(
        self, scheduler: "Scheduler", callback: Callable[[], None], period: int
    ):
        self._scheduler = scheduler
        self._callback = callback
        self.period = period
        self.active = False
        self.deadline = 0
        self.seq = 0

    def reset(self, delay_ms: int) -> None:
        """(Re)arms the timer to fire delay_ms from now."""
        self._scheduler.arm(self, delay_ms)

    def stop(self) -> None:
        """Stops the timer, if it is active."""
        self.active = False

    def fire(self) -> None:
        """Runs the timer's callback."""
        self._callback()


class Scheduler:
    """Tracks virtual time and the timers armed against it."""

    def __init__(self, now_ms: int):
        self.now_ms = now_ms
        self._heap: list[tuple[int, int, Timer]] = []
        self._seq = itertools.count()

    def timer(self, callback: Callable[[], None], delay_ms: int) -> Timer:
        """Creates and arms a one-shot timer."""
        t = Timer(self, callback, 0)
        t.reset(delay_ms)
        return t

    def ticker(self, callback: Callable[[], None], period_ms: int) -> Timer:
        """Creates and arms a timer that fires every period_ms."""
        if period_ms <= 0:
            raise ValueError("ticker period must be positive")
        t = Timer(self, callback, period_ms)
        t.reset(period_ms)
        return t

    def next_deadline(self) -> int | None:
        """Returns the deadline of the next active timer, if any."""
        self._prune()
        return self._heap[0][0] if self._heap else None

    def pop_due(self, until_ms: int) -> Timer | None:
        """Returns the next timer due at or before until_ms, advancing time.

        The current time moves to the timer's deadline (never backwards). A
        one-shot timer is deactivated; a periodic one is re-armed for its next
        period. The caller fires the returned timer.

        Args:
          until_ms: The time up to which timers are due.

        Returns:
          The due timer, or None if no timer is due.
        """
        self._prune()
        if not self._heap or self._heap[0][0] > until_ms:
            return None
        _, _, t = heapq.heappop(self._heap)
        self.now_ms = max(self.now_ms, t.deadline)
        if t.period:
            t.deadline += t.period
            heapq.heappush(self._heap, (t.deadline, t.seq, t))
        else:
            t.active = False
        return t

    def arm(self, t: Timer, delay_ms: int) -> None:
        """(Re)arms a timer to fire delay_ms from now."""
        t.active = True
        t.deadline = self.now_ms + max(delay_ms, 0)
        t.seq = next(self._seq)
        heapq.heappush(self._heap, (t.deadline, t.seq, t))

    def _prune(self) -> None:
        """Drops heap entries for stopped or re-armed timers."""
        heap = self._heap
        while heap:
            deadline, seq, t = heap[0]
            if t.active and t.deadline == deadline and t.seq == seq:
                return
            heapq.heappop(heap)
