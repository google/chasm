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
import * as path from 'node:path';
import {describe, it} from 'node:test';
import {fileURLToPath} from 'node:url';

import {loadCases, loadKnownFailures, runCase} from './runner.js';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

// dist-test/tests/conformance -> repo root is 4 levels up.
const REPO_ROOT = path.resolve(__dirname, '..', '..', '..', '..');
const CASES_DIR = path.join(REPO_ROOT, 'spec', 'conformance', 'cases');
const KNOWN_FAILURES_PATH = path.join(
  REPO_ROOT,
  'typescript',
  'tests',
  'conformance',
  'known_failures.txtpb',
);

const cases = loadCases(CASES_DIR);
const knownFailures = loadKnownFailures(KNOWN_FAILURES_PATH);

describe('Chasm specification conformance suite', () => {
  it('loads all conformance cases', () => {
    assert.ok(cases.length > 0, 'Expected at least one conformance case');
    const names = new Set(cases.map((c) => c.caseData.name));
    for (const known of knownFailures.keys()) {
      assert.ok(
        names.has(known),
        `known_failures.txtpb lists unknown case "${known}"`,
      );
    }
  });

  for (const {caseData} of cases) {
    it(caseData.name, async () => {
      const failures = await runCase(caseData);
      const knownReason = knownFailures.get(caseData.name);

      if (knownReason !== undefined) {
        if (failures.length === 0) {
          assert.fail(
            `Case "${caseData.name}" passed, but is listed in known_failures.txtpb (${knownReason}); remove it from known_failures.txtpb.`,
          );
        }
        return;
      }

      assert.deepEqual(
        failures,
        [],
        `Case "${caseData.name}" failed:\n  - ${failures.join('\n  - ')}`,
      );
    });
  }
});
