// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

/**
 * Duration formatting compatible with Go's time.Duration.String().
 *
 * Engine messages embed durations (for example "state timeout expired (300ms)"),
 * and the conformance suite asserts them exactly, so every engine must format
 * durations the way the Go reference engine does.
 */

const MS_PER_SECOND = 1000;
const MS_PER_MINUTE = 60 * MS_PER_SECOND;
const MS_PER_HOUR = 60 * MS_PER_MINUTE;

/**
 * Formats a duration in whole milliseconds as Go's time.Duration.String() does.
 *
 * Examples:
 * - 0 -> "0s"
 * - 300 -> "300ms"
 * - 1000 -> "1s"
 * - 1500 -> "1.5s"
 * - 90000 -> "1m30s"
 * - 3600000 -> "1h0m0s"
 */
export function formatDurationMs(ms: number): string {
  if (ms === 0) {
    return '0s';
  }
  const sign = ms < 0 ? '-' : '';
  const absMs = Math.abs(ms);
  if (absMs < MS_PER_SECOND) {
    return `${sign}${absMs}ms`;
  }

  const hours = Math.floor(absMs / MS_PER_HOUR);
  let rem = absMs % MS_PER_HOUR;
  const minutes = Math.floor(rem / MS_PER_MINUTE);
  rem = rem % MS_PER_MINUTE;
  const seconds = Math.floor(rem / MS_PER_SECOND);
  const millis = rem % MS_PER_SECOND;

  let text = String(seconds);
  if (millis > 0) {
    const frac = String(millis).padStart(3, '0').replace(/0+$/, '');
    text += `.${frac}`;
  }
  text += 's';

  if (hours > 0) {
    text = `${hours}h${minutes}m${text}`;
  } else if (minutes > 0) {
    text = `${minutes}m${text}`;
  }
  return sign + text;
}
