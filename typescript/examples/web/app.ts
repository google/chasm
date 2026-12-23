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

import {
  Engine,
  type Event,
  type History,
  type Machine,
  type MockRule,
  MockTransport,
  type SerialPort,
  type Transport,
  type Variable,
  WebSerialTransport,
} from '../../src/index.js';
import {getMockScenariosForMachine, type MockScenario} from './mocks.js';

// Pre-initialize global debugging containers on window
if (typeof window !== 'undefined') {
  const g = window as unknown as {
    chasmHistory?: History | null;
    chasmHistories?: {[name: string]: History};
  };
  if (g.chasmHistory === undefined) g.chasmHistory = null;
  if (!g.chasmHistories) g.chasmHistories = {};
}

// DOM Elements
const machineSelect = document.getElementById(
  'machine-select',
) as HTMLSelectElement;
const modeSelect = document.getElementById('mode-select') as HTMLSelectElement;
const baudGroup = document.getElementById('baud-group') as HTMLDivElement;
const baudSelect = document.getElementById('baud-select') as HTMLSelectElement;
const startBtn = document.getElementById('start-btn') as HTMLButtonElement;
const stopBtn = document.getElementById('stop-btn') as HTMLButtonElement;

const currentStateBadge = document.getElementById(
  'current-state',
) as HTMLSpanElement;
const fsmResultBadge = document.getElementById('fsm-result') as HTMLSpanElement;
const resultMessageText = document.getElementById(
  'result-message',
) as HTMLSpanElement;
const variablesTableBody = document.querySelector(
  '#variables-table tbody',
) as HTMLTableSectionElement;

const terminalLog = document.getElementById('terminal-log') as HTMLDivElement;
const clearTermBtn = document.getElementById(
  'clear-term-btn',
) as HTMLButtonElement;
const bufferDisplay = document.getElementById(
  'buffer-display',
) as HTMLDivElement;
const clearBufBtn = document.getElementById(
  'clear-buf-btn',
) as HTMLButtonElement;

const mockPanel = document.getElementById('mock-panel') as HTMLDivElement;
const mockScriptGroup = document.getElementById(
  'mock-script-group',
) as HTMLDivElement;
const mockInboundInput = document.getElementById(
  'mock-inbound-input',
) as HTMLInputElement;
const mockSendBtn = document.getElementById(
  'mock-send-btn',
) as HTMLButtonElement;
const deviceIoLog = document.getElementById('device-io-log') as HTMLDivElement;

const fsmJsonEditor = document.getElementById(
  'fsm-json-editor',
) as HTMLTextAreaElement;
const verifyLoadBtn = document.getElementById(
  'verify-load-btn',
) as HTMLButtonElement;
const editorStatus = document.getElementById(
  'editor-status',
) as HTMLSpanElement;

const uploadFileInput = document.getElementById(
  'upload-file-input',
) as HTMLInputElement;
const editorUploadInput = document.getElementById(
  'editor-upload-input',
) as HTMLInputElement;

// Application State
let activeMachine: Machine | null = null;

// App State
let activeEngine: Engine | null = null;
let activeTransport: Transport | null = null;

// UI Helpers
function logToTerminal(
  msg: string,
  type: 'system' | 'log' | 'in' | 'out' | 'error' | 'transition' = 'system',
) {
  const el = document.createElement('div');
  el.className = `term-line ${type}-line`;
  const time = new Date().toLocaleTimeString();
  el.textContent = `[${time}] ${msg}`;
  terminalLog.appendChild(el);
  terminalLog.scrollTop = terminalLog.scrollHeight;
}

function logToDeviceIo(msg: string, direction: 'TX' | 'RX') {
  const el = document.createElement('div');
  el.className = `term-line ${direction === 'TX' ? 'out-line' : 'in-line'}`;
  const time = new Date().toLocaleTimeString();
  // Escape newlines for visible trace
  const escapedMsg = msg.replace(/\r/g, '\\r').replace(/\n/g, '\\n');
  el.textContent = `[${time}] ${direction}: "${escapedMsg}"`;
  deviceIoLog.appendChild(el);
  deviceIoLog.scrollTop = deviceIoLog.scrollHeight;
}

function extractVariables(machine: Machine | null): {[key: string]: Variable} {
  if (!machine || !machine.parameters) {
    return {};
  }
  const result: {[key: string]: Variable} = {};
  const vars = machine.parameters.variable;
  if (!vars || !Array.isArray(vars)) {
    return {};
  }
  for (const v of vars) {
    if (v && v.name) {
      result[v.name] = {
        name: v.name,
        value: v.value || '',
        secret: !!v.secret,
      };
    }
  }
  return result;
}

function updateVariablesTable(
  vars: {[key: string]: Variable},
  editable: boolean = false,
) {
  variablesTableBody.innerHTML = '';
  const entries = Object.entries(vars);

  if (entries.length === 0) {
    variablesTableBody.innerHTML =
      '<tr><td colspan="3" class="text-center text-muted">No variables loaded</td></tr>';
    return;
  }

  for (const [k, v] of entries) {
    const tr = document.createElement('tr');

    const tdName = document.createElement('td');
    tdName.textContent = k;
    tr.appendChild(tdName);

    const tdVal = document.createElement('td');
    if (editable) {
      const input = document.createElement('input');
      input.type = v.secret ? 'password' : 'text';
      input.value = v.value || '';
      input.className = 'var-input';
      input.placeholder = v.secret ? 'Enter secret...' : 'Enter value...';
      input.addEventListener('input', () => {
        const newVal = input.value;
        v.value = newVal;

        // Sync edited variable value into activeMachine and JSON editor
        if (
          activeMachine &&
          activeMachine.parameters &&
          activeMachine.parameters.variable
        ) {
          const mVars = activeMachine.parameters.variable;
          if (Array.isArray(mVars)) {
            const found = mVars.find((item) => item.name === k);
            if (found) found.value = newVal;
          }
          fsmJsonEditor.value = JSON.stringify(activeMachine, null, 2);
        }
      });
      tdVal.appendChild(input);
    } else {
      const displayVal = v.secret
        ? v.value
          ? '<secret_redacted>'
          : ''
        : v.value || '';
      tdVal.textContent = displayVal;
      if (v.secret) {
        tdVal.className = 'text-muted';
      }
    }
    tr.appendChild(tdVal);

    const tdFlags = document.createElement('td');
    const flags: string[] = [];
    if (v.secret) flags.push('secret');
    tdFlags.textContent = flags.join(', ') || '-';
    tdFlags.className = 'text-muted';
    tr.appendChild(tdFlags);

    variablesTableBody.appendChild(tr);
  }
}

function setBadgeStatus(
  badge: HTMLSpanElement,
  statusClass: string,
  text: string,
) {
  badge.className = 'value badge';
  badge.classList.add(statusClass);
  badge.textContent = text;
}

// Mode Selection Handler
function syncModeUI() {
  const mode = modeSelect.value;
  if (mode === 'serial') {
    baudGroup.style.display = 'flex';
    mockPanel.style.display = 'none';
  } else {
    baudGroup.style.display = 'none';
    mockPanel.style.display = 'block';
  }
}

modeSelect.addEventListener('change', syncModeUI);
syncModeUI();
if (!('serial' in navigator)) {
  logToTerminal(
    'WebSerial API is not supported in this browser; using Mock Device mode (Chrome or Edge over HTTPS is required for physical serial ports).',
    'system',
  );
}

// Clear Terminal
clearTermBtn.addEventListener('clear', () => {
  terminalLog.innerHTML = '';
});
clearTermBtn.addEventListener('click', () => {
  terminalLog.innerHTML = '';
});
clearBufBtn.addEventListener('click', () => {
  bufferDisplay.textContent = '';
});

// Active mock script rules (auto-populated per loaded machine)
let activeScriptRules: MockRule[] = [];
let activeScenarioLabel = 'None';

function setMockScenarioButtonsDisabled(disabled: boolean) {
  const buttons = mockScriptGroup.querySelectorAll<HTMLButtonElement>('button');
  for (const btn of Array.from(buttons)) {
    btn.disabled = disabled;
  }
}

function selectMockScenario(
  scenario: MockScenario,
  clickedBtn: HTMLButtonElement,
  logSelection: boolean,
) {
  activeScriptRules = scenario.rules;
  activeScenarioLabel = scenario.label;

  const buttons = mockScriptGroup.querySelectorAll<HTMLButtonElement>('button');
  for (const btn of Array.from(buttons)) {
    btn.classList.remove('btn-primary');
    btn.classList.add('btn-secondary');
  }
  clickedBtn.classList.add('btn-primary');
  clickedBtn.classList.remove('btn-secondary');

  if (logSelection) {
    logToTerminal(`Loaded mock script: ${scenario.label}`, 'system');
  }
}

function updateMockScenariosUI(machine: Machine | null) {
  const scenarios = getMockScenariosForMachine(machine?.name ?? '');
  mockScriptGroup.innerHTML = '<span class="label">Quick Scripts:</span>';

  scenarios.forEach((scenario, idx) => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'btn btn-sm btn-secondary';
    btn.textContent = scenario.label;
    btn.addEventListener('click', () => {
      selectMockScenario(scenario, btn, true);
    });
    mockScriptGroup.appendChild(btn);

    if (idx === 0) {
      selectMockScenario(scenario, btn, false);
    }
  });

  logToTerminal(`Auto-selected mock script: ${activeScenarioLabel}`, 'system');
}

// Inbound Simulation
mockSendBtn.addEventListener('click', simulateManualSend);
mockInboundInput.addEventListener('keypress', (e) => {
  if (e.key === 'Enter') {
    simulateManualSend();
  }
});

function simulateManualSend() {
  const data = mockInboundInput.value;
  if (
    !data ||
    !activeTransport ||
    !(activeTransport instanceof MockTransport)
  ) {
    return;
  }

  // Append standard newline if user didn't specify raw backslashes
  const processedData = data.replace(/\\n/g, '\n').replace(/\\r/g, '\r');

  logToTerminal(`Simulating manual input: "${data}"`, 'system');
  logToDeviceIo(processedData, 'RX');
  activeTransport.simulateInbound(processedData);
  mockInboundInput.value = '';
}

// Start FSM Engine
startBtn.addEventListener('click', async () => {
  logToTerminal('Initializing FSM Execution...', 'system');
  deviceIoLog.innerHTML = '';
  bufferDisplay.textContent = '';

  // Reset badges
  setBadgeStatus(currentStateBadge, 'state-badge', 'Idle');
  setBadgeStatus(fsmResultBadge, 'result-badge', 'R_UNKNOWN');
  resultMessageText.textContent = '-';
  variablesTableBody.innerHTML =
    '<tr><td colspan="3" class="text-center text-muted">No variables loaded</td></tr>';

  try {
    if (!activeMachine) {
      throw new Error(
        'No state machine loaded. Please select or verify content first.',
      );
    }
    const machine = activeMachine;
    logToTerminal(`Loaded state machine: "${machine.name}"`, 'system');

    // Create Transport
    const connectionMode = modeSelect.value;
    if (connectionMode === 'serial') {
      logToTerminal('Requesting Serial Port access from browser...', 'system');
      if (!('serial' in navigator)) {
        throw new Error(
          'WebSerial API is not supported by your browser. Please use Chrome/Edge or Mock mode.',
        );
      }
      const serialNavigator = navigator as unknown as {
        serial: {requestPort(): Promise<SerialPort>};
      };
      const port = await serialNavigator.serial.requestPort();
      const baudRate = Number(baudSelect.value);

      const serialTrans = new WebSerialTransport(port);
      logToTerminal(`Opening serial port at ${baudRate} baud...`, 'system');
      await serialTrans.open(baudRate);
      activeTransport = serialTrans;
    } else {
      logToTerminal('Initializing Mock Transport...', 'system');
      // Instantiate MockTransport with selected script rules
      const mockTrans = new MockTransport(activeScriptRules);

      // Wire up raw write callback to view device IO
      mockTrans.onWrite = (data: string) => {
        logToDeviceIo(data, 'TX');
      };

      activeTransport = mockTrans;
    }

    // Initialize engine
    activeEngine = new Engine(machine, activeTransport);

    // Setup Engine callbacks
    activeEngine.onStateChange = (stateName: string) => {
      setBadgeStatus(currentStateBadge, 'state-running', stateName);
      logToTerminal(`Entered state: "${stateName}"`, 'transition');

      // Refresh variables in table
      if (activeEngine) {
        const currentVars = activeEngine.getVariables();
        syncHarvestedVariables(currentVars);
        updateVariablesTable(currentVars, false);
      }
    };

    activeEngine.onCaseMatch = (label: string, matchedStr: string) => {
      const displayLabel = label ? `"${label}"` : 'unlabeled';
      logToTerminal(
        `Matched case ${displayLabel} on string: "${matchedStr}"`,
        'log',
      );

      // Refresh variables in table (for harvesting updates)
      if (activeEngine) {
        const currentVars = activeEngine.getVariables();
        syncHarvestedVariables(currentVars);
        updateVariablesTable(currentVars, false);
      }
    };

    activeEngine.onLog = (msg: string) => {
      logToTerminal(`[User Log] ${msg}`, 'log');
    };

    activeEngine.onBufferUpdate = (content: string) => {
      bufferDisplay.textContent = content;
      bufferDisplay.scrollTop = bufferDisplay.scrollHeight;
    };

    // Update UI controls status
    startBtn.disabled = true;
    stopBtn.disabled = false;
    machineSelect.disabled = true;
    modeSelect.disabled = true;
    baudSelect.disabled = true;

    if (connectionMode === 'mock') {
      mockInboundInput.disabled = false;
      mockSendBtn.disabled = false;
      setMockScenarioButtonsDisabled(true); // disable switching during run
    }

    // Run Engine
    logToTerminal('Starting engine lifecycle loop...', 'system');
    const runPromise = activeEngine.run();

    // Periodically update variables table just in case of async updates
    const varInterval = setInterval(() => {
      if (activeEngine) {
        const currentVars = activeEngine.getVariables();
        syncHarvestedVariables(currentVars);
        updateVariablesTable(currentVars, false);
      }
    }, 500);

    const history = await runPromise;
    clearInterval(varInterval);

    // Handle normal termination
    logToTerminal('Lifecycle loop terminated cleanly.', 'system');
    await handleRunCompletion(history);
  } catch (err: unknown) {
    const msg = err instanceof Error ? err.message : String(err);
    logToTerminal(`Fatal FSM error: ${msg}`, 'error');
    console.error(err);
    await cleanupUI();
  }
});

// Stop FSM Engine
stopBtn.addEventListener('click', async () => {
  if (activeEngine) {
    logToTerminal('Manual termination requested.', 'system');
    activeEngine.injectSignal('S_CANCEL', 'User cancelled execution');
  }
});

function syncHarvestedVariables(vars: {[key: string]: Variable}) {
  if (!activeMachine) return;
  if (!activeMachine.parameters) {
    activeMachine.parameters = {};
  }
  if (!activeMachine.parameters.variable) {
    activeMachine.parameters.variable = [];
  }

  const mVars = activeMachine.parameters.variable;
  for (const [k, v] of Object.entries(vars)) {
    if (Array.isArray(mVars)) {
      const found = mVars.find((item) => item.name === k);
      if (found) {
        found.value = v.value;
      } else {
        mVars.push({
          name: k,
          value: v.value,
          secret: v.secret,
        });
      }
    }
  }

  fsmJsonEditor.value = JSON.stringify(activeMachine, null, 2);
}

async function handleRunCompletion(history: History) {
  // Expose history to global window object and console for DevTools inspection
  const globalObj = window as unknown as {
    chasmHistory?: History;
    chasmHistories?: {[name: string]: History};
  };
  globalObj.chasmHistory = history;
  globalObj.chasmHistories = globalObj.chasmHistories || {};
  if (activeMachine) {
    globalObj.chasmHistories[activeMachine.name] = history;
  }
  console.log('[Chasm] Execution History:', history);

  if (activeEngine) {
    syncHarvestedVariables(activeEngine.getVariables());
  }

  // Extract final status from MachineEnd event
  const endEvent = history.event.find((e: Event) => e.type === 'MachineEnd');
  const result = endEvent?.details?.result || 'R_UNKNOWN';
  const resultMsg = endEvent?.details?.result_message || '-';

  // Update badges
  let resultClass = 'result-badge';
  if (result === 'R_SUCCESS') resultClass = 'result-success';
  else if (result === 'R_FAILURE' || result === 'R_TIMEOUT') {
    resultClass = 'result-failure';
  }

  setBadgeStatus(fsmResultBadge, resultClass, result);
  resultMessageText.textContent = resultMsg;
  setBadgeStatus(currentStateBadge, 'state-badge', 'Terminated');

  logToTerminal(
    `Run Finished. Result: ${result}, Reason: ${resultMsg}`,
    result === 'R_SUCCESS' ? 'system' : 'error',
  );

  await cleanupUI();
}

async function cleanupUI() {
  startBtn.disabled = false;
  stopBtn.disabled = true;
  machineSelect.disabled = false;
  modeSelect.disabled = false;
  baudSelect.disabled = false;

  mockInboundInput.disabled = true;
  mockSendBtn.disabled = true;

  if (modeSelect.value === 'mock') {
    setMockScenarioButtonsDisabled(false);
  }

  if (activeTransport) {
    try {
      logToTerminal('Closing connection transport...', 'system');
      await activeTransport.close();
      logToTerminal('Connection transport closed cleanly.', 'system');
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      logToTerminal(`Error closing transport: ${msg}`, 'error');
    }
  }

  if (activeEngine) {
    syncHarvestedVariables(activeEngine.getVariables());
  }

  activeEngine = null;
  activeTransport = null;

  if (activeMachine) {
    updateVariablesTable(extractVariables(activeMachine), true);
  }
}

function updateMachineDescriptionUI(machine: Machine | null) {
  const nameEl = document.getElementById('machine-name-display');
  const descEl = document.getElementById('machine-description-display');
  const verBadge = document.getElementById('machine-version-badge');

  if (!machine) {
    if (nameEl) nameEl.textContent = '-';
    if (descEl) descEl.textContent = 'No state machine loaded.';
    if (verBadge) verBadge.style.display = 'none';
    return;
  }

  if (nameEl) nameEl.textContent = machine.name || 'Unnamed Machine';
  if (descEl)
    descEl.textContent =
      machine.description || 'No description available for this machine.';
  if (verBadge) {
    if (machine.version) {
      verBadge.textContent = `v${machine.version}`;
      verBadge.style.display = 'inline-block';
    } else {
      verBadge.style.display = 'none';
    }
  }
}

/**
 * Loads a state machine configuration from a JSON file, populates the editor, and updates active state.
 */
async function loadMachine(path: string): Promise<void> {
  const response = await fetch(path);
  if (!response.ok) {
    throw new Error(
      `Failed to load machine from ${path}: ${response.statusText}`,
    );
  }
  const machine: Machine = await response.json();
  activeMachine = machine;

  // Format JSON with 2-space indentation
  fsmJsonEditor.value = JSON.stringify(machine, null, 2);

  // Clear editor status
  editorStatus.className = 'editor-status';
  editorStatus.textContent = '';

  // Update Description UI
  updateMachineDescriptionUI(machine);

  // Populate variables table with editable inputs
  updateVariablesTable(extractVariables(machine), true);

  // Auto-load matching mock scenarios for this machine
  updateMockScenariosUI(machine);

  logToTerminal(`Loaded state machine file: "${machine.name}"`, 'system');
}

// Dropdown selection change
machineSelect.addEventListener('change', async () => {
  try {
    await loadMachine(machineSelect.value);
  } catch (err: unknown) {
    const msg = err instanceof Error ? err.message : String(err);
    logToTerminal(`Error switching machine: ${msg}`, 'error');
  }
});

// Verify & Load button click
verifyLoadBtn.addEventListener('click', () => {
  editorStatus.className = 'editor-status';
  editorStatus.textContent = '';

  try {
    const jsonText = fsmJsonEditor.value;
    const parsed: Machine = JSON.parse(jsonText);

    // Validate using temporary Engine
    const dummyTrans = new MockTransport();
    const engine = new Engine(parsed, dummyTrans);
    engine.validate();

    // Verification succeeded
    activeMachine = parsed;
    editorStatus.textContent = 'Valid & Loaded!';
    editorStatus.classList.add('status-valid');

    // Update Description UI
    updateMachineDescriptionUI(parsed);

    // Populate variables table with editable inputs
    updateVariablesTable(extractVariables(parsed), true);

    // Auto-load matching mock scenarios for this machine
    updateMockScenariosUI(parsed);

    logToTerminal(
      `Verified and loaded custom machine configuration: "${parsed.name}"`,
      'system',
    );
  } catch (err: unknown) {
    editorStatus.textContent = 'Invalid Configuration!';
    editorStatus.classList.add('status-invalid');
    const msg = err instanceof Error ? err.message : String(err);
    logToTerminal(`FSM verification failed: ${msg}`, 'error');
  }
});

/**
 * Reads an uploaded JSON file, validates the machine definition, and populates the editor.
 */
async function handleFileUpload(file: File) {
  editorStatus.className = 'editor-status';
  editorStatus.textContent = '';

  try {
    const text = await file.text();
    const parsed: Machine = JSON.parse(text);

    // Validate using temporary Engine
    const dummyTrans = new MockTransport();
    const engine = new Engine(parsed, dummyTrans);
    engine.validate();

    // Verification succeeded
    activeMachine = parsed;
    fsmJsonEditor.value = JSON.stringify(parsed, null, 2);

    // Add or update uploaded option in dropdown
    let uploadedOpt = machineSelect.querySelector(
      'option[value="uploaded"]',
    ) as HTMLOptionElement | null;
    if (!uploadedOpt) {
      uploadedOpt = document.createElement('option');
      uploadedOpt.value = 'uploaded';
      machineSelect.prepend(uploadedOpt);
    }
    uploadedOpt.textContent = `Uploaded: ${file.name} (${parsed.name || 'custom'})`;
    machineSelect.value = 'uploaded';

    editorStatus.textContent = 'Valid & Loaded!';
    editorStatus.classList.add('status-valid');
    logToTerminal(
      `Uploaded and loaded custom state machine file: "${file.name}" ("${parsed.name || 'custom'}")`,
      'system',
    );

    // Update Description UI
    updateMachineDescriptionUI(parsed);

    // Update variables table
    updateVariablesTable(extractVariables(parsed));

    // Auto-load matching mock scenarios for this machine
    updateMockScenariosUI(parsed);
  } catch (err: unknown) {
    editorStatus.textContent = 'Invalid JSON File!';
    editorStatus.classList.add('status-invalid');
    const msg = err instanceof Error ? err.message : String(err);
    logToTerminal(
      `Failed to upload or validate JSON machine file: ${msg}`,
      'error',
    );
  }
}

// File input change handlers
uploadFileInput.addEventListener('change', async () => {
  const file = uploadFileInput.files?.[0];
  if (file) {
    await handleFileUpload(file);
  }
});

editorUploadInput.addEventListener('change', async () => {
  const file = editorUploadInput.files?.[0];
  if (file) {
    await handleFileUpload(file);
  }
});

/**
 * Scans the machines/ directory (via index.json or directory listing) to dynamically populate the state machine dropdown.
 */
async function refreshMachineList(): Promise<void> {
  let fileList: string[] = [];

  // Strategy 1: Attempt to fetch machines/index.json
  try {
    const res = await fetch('machines/index.json');
    if (res.ok) {
      const data = await res.json();
      if (Array.isArray(data)) {
        fileList = data.filter(
          (f: string) =>
            typeof f === 'string' && f.endsWith('.json') && f !== 'index.json',
        );
      }
    }
  } catch (err: unknown) {
    // Ignore and fallback to directory listing
  }

  // Strategy 2: Attempt directory listing scan if index.json was unavailable
  if (fileList.length === 0) {
    try {
      const res = await fetch('machines/');
      if (res.ok) {
        const text = await res.text();
        const matches = text.match(/href=["']?([^"'>]+\.json)["']?/gi);
        if (matches) {
          const set = new Set<string>();
          for (const m of matches) {
            const raw = m.replace(/href=["']?/i, '').replace(/["']?$/, '');
            const filename = raw.split('/').pop() || raw;
            if (
              filename &&
              filename.endsWith('.json') &&
              filename !== 'index.json'
            ) {
              set.add(filename);
            }
          }
          fileList = Array.from(set);
        }
      }
    } catch (err: unknown) {
      // Ignore
    }
  }

  // Strategy 3: Hardcoded fallback list if network auto-discovery is unavailable
  if (fileList.length === 0) {
    fileList = [
      'arista_version.json',
      'cisco_version.json',
      'juniper_initial.json',
      'juniper_version.json',
      'simple_loop.json',
    ];
  }

  // Clear existing options
  machineSelect.innerHTML = '';

  // Inspect each machine JSON file to display friendly name
  for (const filename of fileList) {
    const relPath = `machines/${filename}`;
    let label = filename;
    try {
      const resp = await fetch(relPath);
      if (resp.ok) {
        const machineData: Machine = await resp.json();
        label = machineData.name
          ? `${machineData.name} (${filename})`
          : filename;
      }
    } catch (e) {
      // Keep filename on error
    }

    const opt = document.createElement('option');
    opt.value = relPath;
    opt.textContent = label;
    machineSelect.appendChild(opt);
  }
}

// Initial startup load
(async () => {
  try {
    await refreshMachineList();
    if (machineSelect.options.length > 0) {
      await loadMachine(machineSelect.value);
    }
  } catch (err: unknown) {
    const msg = err instanceof Error ? err.message : String(err);
    logToTerminal(`Initial load failed: ${msg}`, 'error');
  }
})();
