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

"""Tests for chasm.buffer."""

import pytest

from chasm._scheduler import Scheduler
from chasm.buffer import Buffer
from chasm.buffer import BufferConfig
from chasm.buffer import StreamEnd


class _Harness:
    """A buffer on a virtual clock, recording its commits."""

    def __init__(self, **config):
        self.sched = Scheduler(0)
        self.buf = Buffer(self.sched, BufferConfig(**config))
        self.commits: list[str] = []
        self.drained: list[int] = []
        self.buf.attach(
            self.commits.append, lambda: self.drained.append(self.sched.now_ms)
        )

    def advance(self, until: int) -> None:
        while (t := self.sched.pop_due(until)) is not None:
            t.fire()
        self.sched.now_ms = until


def test_data_waits_for_next():
    h = _Harness(buffer_size=16, chunk_size=16)
    h.buf.feed(b"abc")
    assert h.commits == []  # Not pulling until next().
    h.buf.next()
    assert h.commits == ["abc"]
    h.buf.feed(b"def")
    assert h.commits == ["abc"]  # Paused after the commit.
    h.buf.next()
    assert h.commits == ["abc", "def"]
    assert h.buf.peek() == ("abcdef", None)


def test_next_while_pulling_resumes_after_the_commit():
    h = _Harness(buffer_size=16, chunk_size=16)
    h.buf.next()
    h.buf.next()  # Remembered.
    h.buf.feed(b"a")
    h.buf.feed(b"b")
    assert h.commits == ["a", "b"]


def test_aggregation_commits_on_size_or_ticker():
    h = _Harness(buffer_size=8, chunk_size=2, chunk_interval_ms=100)
    h.buf.next()
    h.buf.feed(b"abc")
    assert h.commits == []  # 0 + 3 <= 8 - 2: wait for more, or the ticker.
    h.buf.feed(b"defg")
    assert h.commits == ["abcdefg"]  # 7 > 6.
    h.buf.next()
    h.buf.feed(b"x")
    # The window counts too: 7 + 1 > 6, so this commits at once.
    assert h.commits == ["abcdefg", "x"]


def test_ticker_commits_small_reads():
    h = _Harness(buffer_size=64, chunk_size=8, chunk_interval_ms=100)
    h.buf.next()
    h.buf.feed(b"x")
    h.advance(99)
    assert h.commits == []
    h.advance(100)
    assert h.commits == ["x"]


def test_reads_are_at_most_a_chunk():
    h = _Harness(buffer_size=8, chunk_size=2)
    h.buf.next()
    h.buf.feed(b"abcdefghij")
    # Read in pieces of 2 until the window would exceed 8 - 2.
    assert h.commits == ["abcdefgh"]
    h.buf.next()  # The window is full: drop the oldest chunk, then read on.
    # The window counts towards the threshold: 6 + 2 > 6 commits at once.
    assert h.commits == ["abcdefgh", "ij"]
    assert h.buf.peek()[0] == "cdefghij"


def test_full_window_drops_oldest_chunk():
    h = _Harness(buffer_size=4, chunk_size=2)
    h.buf.next()
    h.buf.feed(b"ab")
    h.buf.next()
    h.buf.feed(b"cd")
    assert h.buf.peek()[0] == "abcd"
    h.buf.next()
    assert h.buf.peek()[0] == "cd"


def test_end_of_stream_after_data():
    h = _Harness(buffer_size=16, chunk_size=16)
    h.buf.feed(b"tail")
    h.buf.feed_end(StreamEnd())
    h.buf.next()
    assert h.commits == ["tail"]
    assert h.buf.peek() == ("tail", None)  # The end is not yet committed.
    h.buf.next()
    assert h.commits == ["tail", ""]
    assert h.buf.peek() == ("tail", StreamEnd())


def test_flush_all_discards_in_flight_data_while_draining():
    h = _Harness(buffer_size=16, chunk_size=16, chunk_interval_ms=100)
    h.buf.feed(b"old")
    h.buf.next()
    h.buf.feed(b"queued")
    h.buf.flush_all()
    assert h.buf.peek()[0] == ""
    assert h.buf.draining
    h.advance(150)
    h.buf.feed(b"late")  # Arrives while draining: discarded, drain extended.
    h.advance(349)
    assert h.buf.draining
    h.advance(350)
    assert h.drained == [350]
    h.buf.feed(b"fresh")
    assert h.commits == ["old"]  # Paused until next().
    h.buf.next()
    assert h.commits == ["old", "fresh"]


@pytest.mark.parametrize(
    "field", ["buffer_size", "chunk_size", "chunk_interval_ms"]
)
def test_config_must_be_positive(field):
    with pytest.raises(ValueError, match=field):
        BufferConfig(**{field: 0})
