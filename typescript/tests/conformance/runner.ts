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
 * Language-neutral conformance suite runner for the TypeScript Chasm engine
 * (see `docs/porting_guide.md`, section 7.2).
 */

import * as fs from 'node:fs';
import * as path from 'node:path';

import {FakeClock, flushMicrotasks} from '../../src/clock.js';
import {Engine, ValidationError} from '../../src/engine.js';
import {Transport} from '../../src/transport.js';
import {History, Machine, Result, Variable} from '../../src/types.js';
import {
  CONFORMANCE_CASE_SCHEMA,
  KNOWN_FAILURES_SCHEMA,
  parseTextProto,
} from './textproto.js';

export const EPOCH_MS = 1_767_225_600_000;

export interface ConformanceStep {
  device_send?: string;
  expect_written?: string;
  advance_ms?: number;
  device_close?: boolean;
  cancel?: boolean;
}

export interface ConformanceRunExpectation {
  result?: Result;
  result_message?: string;
  result_message_regex?: string;
  state_path: string[];
  final_variable: Variable[];
  history_excludes: string[];
}

export interface ConformanceExpectation {
  rejected?: {reason?: string};
  run?: ConformanceRunExpectation;
}

export interface ConformanceCase {
  name: string;
  description?: string;
  spec_ref: string[];
  tag: string[];
  machine: Machine;
  input: Variable[];
  env?: {
    chunk_interval_ms?: number;
    chunk_size?: number;
    buffer_size?: number;
  };
  step: ConformanceStep[];
  expect: ConformanceExpectation;
}

export interface LoadedCase {
  filePath: string;
  caseData: ConformanceCase;
}

interface KnownFailuresFile {
  failure: Array<{case: string; reason: string}>;
}

class ScriptedTransport implements Transport {
  private dataCallback: ((data: string) => void) | null = null;
  private closeCallback: (() => void) | null = null;
  private errorCallback: ((err: Error) => void) | null = null;
  written = '';

  async write(data: string): Promise<void> {
    this.written += data;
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
    if (this.closeCallback) {
      this.closeCallback();
    }
  }

  deliver(data: string): void {
    if (this.dataCallback) {
      this.dataCallback(data);
    }
  }

  fail(err: Error): void {
    if (this.errorCallback) {
      this.errorCallback(err);
    }
  }
}

function collectTextProtoFiles(dir: string): string[] {
  const results: string[] = [];
  for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      results.push(...collectTextProtoFiles(full));
    } else if (entry.isFile() && entry.name.endsWith('.textproto')) {
      results.push(full);
    }
  }
  return results.sort();
}

/** Loads all conformance cases under `casesDir`, in sorted path order. */
export function loadCases(casesDir: string): LoadedCase[] {
  const files = collectTextProtoFiles(casesDir);
  return files.map((filePath) => {
    const src = fs.readFileSync(filePath, 'utf8');
    const caseData = parseTextProto<ConformanceCase>(
      src,
      CONFORMANCE_CASE_SCHEMA,
    );
    const rel = path
      .relative(casesDir, filePath)
      .replace(/\.textproto$/, '')
      .split(path.sep)
      .join('/');
    if (caseData.name !== rel) {
      throw new Error(
        `${filePath}: case name "${caseData.name}" does not match its path (want "${rel}")`,
      );
    }
    return {filePath, caseData};
  });
}

/** Loads `known_failures.txtpb` and returns a map of case name -> reason. */
export function loadKnownFailures(filePath: string): Map<string, string> {
  const src = fs.readFileSync(filePath, 'utf8');
  const parsed = parseTextProto<KnownFailuresFile>(src, KNOWN_FAILURES_SCHEMA);
  const map = new Map<string, string>();
  for (const entry of parsed.failure) {
    map.set(entry.case, entry.reason);
  }
  return map;
}

/**
 * Runs a single conformance case against the TypeScript engine.
 * Returns a list of failure descriptions (empty list = pass).
 */
export async function runCase(c: ConformanceCase): Promise<string[]> {
  const failures: string[] = [];
  const expect = c.expect;

  const clock = new FakeClock(EPOCH_MS);
  const transport = new ScriptedTransport();
  const inputVars: Record<string, string> = {};
  for (const v of c.input) {
    inputVars[v.name] = v.value ?? '';
  }

  const engine = new Engine(c.machine, transport, {
    clock,
    variables: inputVars,
  });

  // 1. Static validation check
  try {
    engine.validate();
  } catch (err: unknown) {
    if (err instanceof ValidationError) {
      if (!expect.rejected) {
        failures.push(`machine was rejected by validation: ${err.message}`);
      }
      return failures;
    }
    failures.push(`unexpected error during validation: ${String(err)}`);
    return failures;
  }

  if (expect.rejected) {
    failures.push(
      `machine was accepted, want it rejected by validation (${expect.rejected.reason ?? ''})`,
    );
    return failures;
  }

  if (!expect.run) {
    failures.push('case has no expectation');
    return failures;
  }

  // 2. Execute machine with scripted steps
  let done = false;
  let history: History | null = null;
  let runError: unknown = null;

  const runPromise = engine.run().then(
    (h) => {
      history = h;
      done = true;
    },
    (err) => {
      runError = err;
      done = true;
    },
  );

  // Let initial state entry and any immediate always-match transitions settle.
  await flushMicrotasks();

  let consumedWritten = 0;

  for (let i = 0; i < c.step.length; i++) {
    const step = c.step[i];
    if (step.device_send !== undefined) {
      transport.deliver(step.device_send);
      await flushMicrotasks();
    } else if (step.expect_written !== undefined) {
      await flushMicrotasks();
      const got = transport.written.slice(consumedWritten);
      if (!got.startsWith(step.expect_written)) {
        failures.push(
          `step ${i}: machine wrote ${JSON.stringify(got)}, want ${JSON.stringify(step.expect_written)}`,
        );
        break;
      }
      consumedWritten += step.expect_written.length;
    } else if (step.advance_ms !== undefined) {
      await clock.advance(step.advance_ms);
    } else if (step.device_close) {
      await transport.close();
      await flushMicrotasks();
    } else if (step.cancel) {
      engine.cancel();
      await flushMicrotasks();
    } else {
      failures.push(`step ${i}: unsupported or empty step`);
      break;
    }
  }

  await flushMicrotasks();

  if (runError) {
    failures.push(`engine threw runtime error: ${String(runError)}`);
    return failures;
  }

  if (!done || !history) {
    engine.cancel('conformance runner cleanup');
    await runPromise;
    failures.push(
      `machine did not terminate after the last step (virtual time ${clock.now() - EPOCH_MS}ms)`,
    );
    return failures;
  }

  await runPromise;

  // 3. Verify expectations
  const want = expect.run;
  const wantResult: Result = want.result ?? 'R_UNKNOWN';
  const gotResult = engine.getResult();

  if (gotResult.result !== wantResult) {
    failures.push(
      `result = ${gotResult.result}, want ${wantResult} (message ${JSON.stringify(gotResult.resultMessage)})`,
    );
  }

  if (want.result_message !== undefined) {
    if (gotResult.resultMessage !== want.result_message) {
      failures.push(
        `result message = ${JSON.stringify(gotResult.resultMessage)}, want ${JSON.stringify(want.result_message)}`,
      );
    }
  } else if (want.result_message_regex !== undefined) {
    const re = new RegExp(`^(?:${want.result_message_regex})$`);
    if (!re.test(gotResult.resultMessage)) {
      failures.push(
        `result message = ${JSON.stringify(gotResult.resultMessage)}, want match for ${JSON.stringify(want.result_message_regex)}`,
      );
    }
  }

  if (want.state_path.length > 0) {
    const gotPath = engine.getStatePath();
    if (
      gotPath.length !== want.state_path.length ||
      gotPath.some((s, idx) => s !== want.state_path[idx])
    ) {
      failures.push(
        `state path = ${JSON.stringify(gotPath)}, want ${JSON.stringify(want.state_path)}`,
      );
    }
  }

  const finalVars = engine.getVariables();
  for (const v of want.final_variable) {
    if (!finalVars[v.name]) {
      failures.push(`final variable ${JSON.stringify(v.name)} is not declared`);
    } else if ((finalVars[v.name].value ?? '') !== (v.value ?? '')) {
      failures.push(
        `final variable ${v.name} = ${JSON.stringify(finalVars[v.name].value)}, want ${JSON.stringify(v.value)}`,
      );
    }
  }

  if (want.history_excludes.length > 0) {
    const serializedHistory = JSON.stringify(history);
    for (const excluded of want.history_excludes) {
      if (serializedHistory.includes(excluded)) {
        failures.push(
          `history contains ${JSON.stringify(excluded)}, which must not appear`,
        );
      }
    }
  }

  return failures;
}
