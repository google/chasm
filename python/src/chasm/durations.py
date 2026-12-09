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

"""Duration formatting compatible with Go's time.Duration.String().

Engine messages embed durations (for example "state timeout expired (300ms)"),
and the conformance suite asserts them exactly, so every engine must format
durations the way the Go reference engine does.
"""

_MS_PER_SECOND = 1000
_MS_PER_MINUTE = 60 * _MS_PER_SECOND
_MS_PER_HOUR = 60 * _MS_PER_MINUTE


def format_duration_ms(ms: int) -> str:
    """Formats a duration in milliseconds as Go's time.Duration.String() does.

    Examples: 0 -> "0s", 300 -> "300ms", 1000 -> "1s", 1500 -> "1.5s",
    90000 -> "1m30s", 3600000 -> "1h0m0s".

    Args:
      ms: The duration in whole milliseconds. May be negative.

    Returns:
      The formatted duration.
    """
    if ms == 0:
        return "0s"
    sign = "-" if ms < 0 else ""
    ms = abs(ms)
    if ms < _MS_PER_SECOND:
        return f"{sign}{ms}ms"

    hours, rem = divmod(ms, _MS_PER_HOUR)
    minutes, rem = divmod(rem, _MS_PER_MINUTE)
    seconds, millis = divmod(rem, _MS_PER_SECOND)
    text = str(seconds)
    if millis:
        # Go prints the fractional part without trailing zeros.
        text += "." + f"{millis:03d}".rstrip("0")
    text += "s"
    # Larger units are printed, with zero-valued smaller units, once present.
    if hours:
        text = f"{hours}h{minutes}m{text}"
    elif minutes:
        text = f"{minutes}m{text}"
    return sign + text
