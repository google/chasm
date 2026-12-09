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

"""Tests for chasm.durations."""

import pytest

from chasm import format_duration_ms


@pytest.mark.parametrize(
    ("ms", "want"),
    [
        (0, "0s"),
        (1, "1ms"),
        (200, "200ms"),
        (300, "300ms"),
        (999, "999ms"),
        (1000, "1s"),
        (1001, "1.001s"),
        (1500, "1.5s"),
        (1230, "1.23s"),
        (2000, "2s"),
        (10_000, "10s"),
        (60_000, "1m0s"),
        (61_000, "1m1s"),
        (90_000, "1m30s"),
        (90_500, "1m30.5s"),
        (300_000, "5m0s"),
        (3_600_000, "1h0m0s"),
        (3_661_001, "1h1m1.001s"),
        (90_000_000, "25h0m0s"),
        (-300, "-300ms"),
        (-1500, "-1.5s"),
    ],
)
def test_format_duration_ms_matches_go(ms, want):
    """Expected values are the output of Go's time.Duration.String()."""
    assert format_duration_ms(ms) == want
