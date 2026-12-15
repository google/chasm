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

import {FakeClock, flushMicrotasks} from '../src/clock.js';
import {Engine, ValidationError} from '../src/engine.js';
import {Transport} from '../src/transport.js';
import {Machine} from '../src/types.js';

class TestTransport implements Transport {
  private dataCallback: ((data: string) => void) | null = null;
  private closeCallback: (() => void) | null = null;
  private errorCallback: ((err: Error) => void) | null = null;
  sentData: string[] = [];

  async write(data: string): Promise<void> {
    this.sentData.push(data);
  }

  onData(callback: (data: string) => void): void {
    this.dataCallback = callback;
  }

  onError(callback: (err: Error) => void): void {
    this.errorCallback = callback;
  }

  onClose(callback: () => void): void {
    this.closeCallback = callback;
  }

  async close(): Promise<void> {
    if (this.closeCallback) this.closeCallback();
  }

  simulateData(data: string) {
    if (this.dataCallback) this.dataCallback(data);
  }

  simulateError(err: Error) {
    if (this.errorCallback) this.errorCallback(err);
  }
}

describe('Engine', () => {
  it('rejects unknown fields in static validation', () => {
    const machine = {
      name: 'bad-field',
      unknown_top_field: true,
      state: [{name: 'Start', case: [{goto: 'End'}]}],
    } as unknown as Machine;
    const engine = new Engine(machine, new TestTransport());
    assert.throws(() => engine.validate(), ValidationError);
  });

  it('renders built-in F.Upper and F.Lower template functions', async () => {
    const clock = new FakeClock();
    const transport = new TestTransport();
    const machine: Machine = {
      name: 'template-funcs',
      parameters: {variable: [{name: 'host', value: 'Router1'}]},
      state: [
        {
          name: 'Start',
          send_first:
            '{{#F.Upper}}{{{V.host.Value}}}{{/F.Upper}} {{#F.Lower}}{{{V.host.Value}}}{{/F.Lower}}\n',
          case: [{regexp: 'ok', result: 'R_SUCCESS', goto: 'End'}],
        },
      ],
    };

    const engine = new Engine(machine, transport, {clock});
    const runPromise = engine.run();
    await flushMicrotasks();

    assert.deepEqual(transport.sentData, ['ROUTER1 router1\n']);
    transport.simulateData('ok\n');
    const history = await runPromise;

    assert.equal(engine.getResult().result, 'R_SUCCESS');
    assert.equal(history.event.at(-1)?.type, 'MachineEnd');
  });

  it('handles transport errors via S_ERROR', async () => {
    const clock = new FakeClock();
    const transport = new TestTransport();
    const machine: Machine = {
      name: 'error-handling',
      state: [
        {
          name: 'Start',
          case: [{regexp: 'ok', result: 'R_SUCCESS', goto: 'End'}],
        },
      ],
    };

    const engine = new Engine(machine, transport, {clock});
    const runPromise = engine.run();
    await flushMicrotasks();

    transport.simulateError(new Error('serial disconnected'));
    await runPromise;

    const {result, resultMessage} = engine.getResult();
    assert.equal(result, 'R_FAILURE');
    assert.match(resultMessage, /serial disconnected/);
  });

  it('matches signal_reason regex on explicit signal cases', async () => {
    const clock = new FakeClock();
    const transport = new TestTransport();
    const machine: Machine = {
      name: 'signal-reason',
      state: [
        {
          name: 'Start',
          case: [
            {
              signal: 'S_ERROR',
              signal_reason: 'permission denied',
              result: 'R_FAILURE',
              result_message: 'auth error',
              goto: 'End',
            },
            {regexp: 'ok', result: 'R_SUCCESS', goto: 'End'},
          ],
        },
      ],
    };

    const engine = new Engine(machine, transport, {clock});
    const runPromise = engine.run();
    await flushMicrotasks();

    transport.simulateError(new Error('permission denied on port'));
    await runPromise;

    assert.deepEqual(engine.getResult(), {
      result: 'R_FAILURE',
      resultMessage: 'auth error',
    });
  });

  it('redacts secrets in onLog, onBufferUpdate, and history', async () => {
    const clock = new FakeClock();
    const transport = new TestTransport();
    const logs: string[] = [];
    const bufferUpdates: string[] = [];

    const machine: Machine = {
      name: 'redact-callbacks',
      parameters: {
        variable: [{name: 'secret_tok', value: 's3cr3t!', secret: true}],
      },
      state: [
        {
          name: 'Start',
          send_first: 'auth {{{V.secret_tok.Value}}}\n',
          case: [
            {
              regexp: 'ok',
              log_message: 'used {{{V.secret_tok.Value}}}',
              result: 'R_SUCCESS',
              goto: 'End',
            },
          ],
        },
      ],
    };

    const engine = new Engine(machine, transport, {clock});
    engine.onLog = (m) => logs.push(m);
    engine.onBufferUpdate = (b) => bufferUpdates.push(b);

    const runPromise = engine.run();
    await flushMicrotasks();

    transport.simulateData('echo s3cr3t! ok\n');
    const history = await runPromise;

    assert.ok(!logs.join('\n').includes('s3cr3t!'));
    assert.ok(!bufferUpdates.join('\n').includes('s3cr3t!'));
    assert.ok(!JSON.stringify(history).includes('s3cr3t!'));
    assert.equal(transport.sentData[0], 'auth s3cr3t!\n');
  });
});
