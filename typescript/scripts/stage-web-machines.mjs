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

// Copies JSON machine samples from the repository's top-level samples/
// directory into examples/web/machines/ and generates index.json for the
// browser demo.

import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const tsRoot = path.resolve(scriptDir, '..');
const samplesDir = path.resolve(tsRoot, '..', 'samples');
const outDir = path.resolve(tsRoot, 'examples', 'web', 'machines');

fs.rmSync(outDir, {recursive: true, force: true});
fs.mkdirSync(outDir, {recursive: true});

const machineFiles = fs
  .readdirSync(samplesDir, {withFileTypes: true})
  .filter(
    (entry) =>
      entry.isFile() &&
      entry.name.endsWith('.json') &&
      entry.name !== 'index.json',
  )
  .map((entry) => entry.name)
  .sort();

for (const filename of machineFiles) {
  fs.copyFileSync(
    path.join(samplesDir, filename),
    path.join(outDir, filename),
  );
}

fs.writeFileSync(
  path.join(outDir, 'index.json'),
  `${JSON.stringify(machineFiles, null, 2)}\n`,
);

console.log(
  `Staged ${machineFiles.length} machine(s) into ${path.relative(tsRoot, outDir)}`,
);
