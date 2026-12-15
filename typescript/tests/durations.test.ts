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

import * as assert from 'node:assert/strict';
import {describe, it} from 'node:test';

import {formatDurationMs} from '../src/durations.js';

describe('formatDurationMs', () => {
  it('matches Go time.Duration.String() formatting', () => {
    assert.equal(formatDurationMs(0), '0s');
    assert.equal(formatDurationMs(1), '1ms');
    assert.equal(formatDurationMs(300), '300ms');
    assert.equal(formatDurationMs(999), '999ms');
    assert.equal(formatDurationMs(1000), '1s');
    assert.equal(formatDurationMs(1500), '1.5s');
    assert.equal(formatDurationMs(1050), '1.05s');
    assert.equal(formatDurationMs(1005), '1.005s');
    assert.equal(formatDurationMs(60_000), '1m0s');
    assert.equal(formatDurationMs(90_000), '1m30s');
    assert.equal(formatDurationMs(3_600_000), '1h0m0s');
    assert.equal(formatDurationMs(-500), '-500ms');
  });
});
