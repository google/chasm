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

import {Buffer} from '../src/buffer.js';

describe('Buffer', () => {
  it('starts empty', () => {
    const buf = new Buffer();
    assert.equal(buf.length, 0);
    assert.equal(buf.peek(), '');
  });

  it('appends data', () => {
    const buf = new Buffer();
    buf.append('hello');
    assert.equal(buf.length, 5);
    assert.equal(buf.peek(), 'hello');
    buf.append(' world');
    assert.equal(buf.length, 11);
    assert.equal(buf.peek(), 'hello world');
  });

  it('flushes partial data from the front', () => {
    const buf = new Buffer();
    buf.append('abcdef');
    buf.flush(3);
    assert.equal(buf.length, 3);
    assert.equal(buf.peek(), 'def');
  });

  it('flushes all data when n is -1', () => {
    const buf = new Buffer();
    buf.append('abcdef');
    buf.flush(-1);
    assert.equal(buf.length, 0);
    assert.equal(buf.peek(), '');
  });

  it('flushes all data when n exceeds length', () => {
    const buf = new Buffer();
    buf.append('abc');
    buf.flush(10);
    assert.equal(buf.length, 0);
    assert.equal(buf.peek(), '');
  });

  it('clears the buffer', () => {
    const buf = new Buffer();
    buf.append('abc');
    buf.clear();
    assert.equal(buf.length, 0);
    assert.equal(buf.peek(), '');
  });
});
