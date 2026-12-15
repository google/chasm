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
  type Result,
  type SerialPort,
  type Variable,
  WebSerialTransport,
} from '../../src/index.js';

// Pre-initialize global debugging containers on window
if (typeof window !== 'undefined') {
  const g = window as unknown as {
    chasmHistory?: History | null;
    chasmHistories?: {[name: string]: History};
    chasmMachines?: MachineCardController[];
  };
  if (g.chasmHistory === undefined) g.chasmHistory = null;
  if (!g.chasmHistories) g.chasmHistories = {};
  if (!g.chasmMachines) g.chasmMachines = [];
}

interface MachineCardState {
  machine: Machine;
  srcPath: string;
  activeEngine: Engine | null;
  activeTransport: WebSerialTransport | null;
  traceEventsCount: number;
  containerEl: HTMLElement;
  startBtn: HTMLButtonElement;
  stopBtn: HTMLButtonElement;
  stateBadge: HTMLElement;
  resultBadge: HTMLElement;
  resultMsgEl: HTMLElement;
  bufferDisplay: HTMLElement;
  bufferSizeBadge: HTMLElement;
  varCountBadge: HTMLElement;
  traceCountBadge: HTMLElement;
  variablesTableBody: HTMLElement;
  traceLogEl: HTMLElement;
  configPreEl: HTMLElement;
}

/**
 * Controller managing a single compact machine card instance.
 */
class MachineCardController {
  private state: MachineCardState;

  constructor(machine: Machine, srcPath: string, parentContainer: HTMLElement) {
    this.state = this.createDom(machine, srcPath, parentContainer);
    this.initEvents();
    this.updateVariablesUI();

    if (typeof window !== 'undefined') {
      const g = window as unknown as {chasmMachines?: MachineCardController[]};
      if (g.chasmMachines) g.chasmMachines.push(this);
    }
  }

  private createDom(
    machine: Machine,
    srcPath: string,
    parentContainer: HTMLElement,
  ): MachineCardState {
    const cardEl = document.createElement('section');
    cardEl.className = 'machine-card card';

    // Header bar (similar layout to index.html top controls)
    const headerEl = document.createElement('div');
    headerEl.className = 'machine-card-header';

    // Left Column: Machine Info & Status
    const infoCol = document.createElement('div');
    infoCol.className = 'machine-card-info';

    // Title Row
    const titleRow = document.createElement('div');
    titleRow.className = 'machine-card-title-row';

    const title = document.createElement('h2');
    title.className = 'machine-card-title';
    title.textContent = machine.name || 'Unnamed Machine';
    titleRow.appendChild(title);

    if (srcPath) {
      const srcLink = document.createElement('a');
      srcLink.className = 'machine-card-src';
      srcLink.href = srcPath;
      srcLink.target = '_blank';
      srcLink.rel = 'noopener noreferrer';
      srcLink.title = `Open ${srcPath} in new tab`;
      srcLink.textContent = srcPath;
      titleRow.appendChild(srcLink);
    }

    if (machine.version) {
      const verBadge = document.createElement('span');
      verBadge.className = 'badge state-badge';
      verBadge.textContent = `v${machine.version}`;
      titleRow.appendChild(verBadge);
    }

    infoCol.appendChild(titleRow);

    // Description
    if (machine.description) {
      const descEl = document.createElement('div');
      descEl.className = 'machine-card-desc';
      descEl.textContent = machine.description;
      infoCol.appendChild(descEl);
    }

    // Status & Result Row
    const statusRow = document.createElement('div');
    statusRow.className = 'machine-card-status-row';

    const stateLabel = document.createElement('span');
    stateLabel.className = 'label';
    stateLabel.style.fontSize = '0.8rem';
    stateLabel.style.color = 'var(--text-muted)';
    stateLabel.style.fontWeight = 'bold';
    stateLabel.textContent = 'STATUS:';
    statusRow.appendChild(stateLabel);

    const stateBadge = document.createElement('span');
    stateBadge.className = 'badge state-badge';
    stateBadge.textContent = 'Idle';
    statusRow.appendChild(stateBadge);

    const resultLabel = document.createElement('span');
    resultLabel.className = 'label';
    resultLabel.style.fontSize = '0.8rem';
    resultLabel.style.color = 'var(--text-muted)';
    resultLabel.style.fontWeight = 'bold';
    resultLabel.textContent = 'RESULT:';
    statusRow.appendChild(resultLabel);

    const resultBadge = document.createElement('span');
    resultBadge.className = 'badge result-badge';
    resultBadge.textContent = 'R_UNKNOWN';
    statusRow.appendChild(resultBadge);

    const resultMsgEl = document.createElement('span');
    resultMsgEl.className = 'text-muted';
    resultMsgEl.style.fontSize = '0.82rem';
    resultMsgEl.textContent = '';
    statusRow.appendChild(resultMsgEl);

    infoCol.appendChild(statusRow);
    headerEl.appendChild(infoCol);

    // Right Column: Controls (Start & Stop)
    const controlsCol = document.createElement('div');
    controlsCol.className = 'machine-card-controls';

    const startBtn = document.createElement('button');
    startBtn.className = 'btn btn-primary';
    startBtn.textContent = 'Start Machine';
    controlsCol.appendChild(startBtn);

    const stopBtn = document.createElement('button');
    stopBtn.className = 'btn btn-danger';
    stopBtn.textContent = 'Stop Machine';
    stopBtn.disabled = true;
    controlsCol.appendChild(stopBtn);

    headerEl.appendChild(controlsCol);
    cardEl.appendChild(headerEl);

    // Top-Level Debug Zippy (closed by default)
    const debugZippy = document.createElement('details');
    debugZippy.className = 'zippy debug-zippy';

    const debugSummary = document.createElement('summary');
    const debugTitle = document.createElement('span');
    debugTitle.className = 'zippy-title';
    debugTitle.textContent = 'Debug';

    const debugMeta = document.createElement('span');
    debugMeta.className = 'zippy-meta';
    debugMeta.textContent = 'Buffer, Variables, Config, Trace';

    debugSummary.appendChild(debugTitle);
    debugSummary.appendChild(debugMeta);
    debugZippy.appendChild(debugSummary);

    const debugBody = document.createElement('div');
    debugBody.className = 'zippy-body debug-zippy-body';

    // Nested Zippies Container inside Debug
    const zippiesEl = document.createElement('div');
    zippiesEl.className = 'zippies-container';

    // Zippy 1: Full Buffer / Terminal Dump (closed by default)
    const bufZippy = document.createElement('details');
    bufZippy.className = 'zippy';
    const bufSummary = document.createElement('summary');
    const bufTitle = document.createElement('span');
    bufTitle.className = 'zippy-title';
    bufTitle.textContent = 'Terminal / Received Buffer Dump';
    const bufferSizeBadge = document.createElement('span');
    bufferSizeBadge.className = 'zippy-meta';
    bufferSizeBadge.textContent = '0 bytes';
    bufSummary.appendChild(bufTitle);
    bufSummary.appendChild(bufferSizeBadge);
    bufZippy.appendChild(bufSummary);

    const bufBody = document.createElement('div');
    bufBody.className = 'zippy-body';
    const bufferDisplay = document.createElement('div');
    bufferDisplay.className = 'terminal-log compact-log compact-buffer-log';
    bufferDisplay.style.color = 'var(--accent-green)';
    bufferDisplay.style.whiteSpace = 'pre-wrap';
    bufferDisplay.textContent = '(Buffer empty)';
    bufBody.appendChild(bufferDisplay);
    bufZippy.appendChild(bufBody);
    zippiesEl.appendChild(bufZippy);

    // Zippy 2: Variables Memory (closed by default)
    const varZippy = document.createElement('details');
    varZippy.className = 'zippy';
    const varSummary = document.createElement('summary');
    const varTitle = document.createElement('span');
    varTitle.className = 'zippy-title';
    varTitle.textContent = 'Variables Memory (V)';
    const varCountBadge = document.createElement('span');
    varCountBadge.className = 'zippy-meta';
    varSummary.appendChild(varTitle);
    varSummary.appendChild(varCountBadge);
    varZippy.appendChild(varSummary);

    const varBody = document.createElement('div');
    varBody.className = 'zippy-body table-container';
    const varTable = document.createElement('table');
    varTable.className = 'compact-table';
    varTable.innerHTML = `
      <thead>
        <tr>
          <th style="width: 30%;">Name</th>
          <th style="width: 50%;">Value</th>
          <th style="width: 20%;">Flags</th>
        </tr>
      </thead>
      <tbody></tbody>
    `;
    const variablesTableBody = varTable.querySelector('tbody') as HTMLElement;
    varBody.appendChild(varTable);
    varZippy.appendChild(varBody);
    zippiesEl.appendChild(varZippy);

    // Zippy 3: Machine Configuration (closed by default)
    const confZippy = document.createElement('details');
    confZippy.className = 'zippy';
    const confSummary = document.createElement('summary');
    const confTitle = document.createElement('span');
    confTitle.className = 'zippy-title';
    confTitle.textContent = 'Machine Configuration (JSON)';
    const confMeta = document.createElement('span');
    confMeta.className = 'zippy-meta';
    const stateCount = machine.state?.length ?? 0;
    confMeta.textContent = `${stateCount} states`;
    confSummary.appendChild(confTitle);
    confSummary.appendChild(confMeta);
    confZippy.appendChild(confSummary);

    const confBody = document.createElement('div');
    confBody.className = 'zippy-body';
    const configPreEl = document.createElement('pre');
    configPreEl.className = 'config-json';
    configPreEl.textContent = JSON.stringify(machine, null, 2);
    confBody.appendChild(configPreEl);
    confZippy.appendChild(confBody);
    zippiesEl.appendChild(confZippy);

    // Zippy 4: Execution Trace (closed by default)
    const traceZippy = document.createElement('details');
    traceZippy.className = 'zippy';
    const traceSummary = document.createElement('summary');
    const traceTitle = document.createElement('span');
    traceTitle.className = 'zippy-title';
    traceTitle.textContent = 'Execution Trace Log';
    const traceCountBadge = document.createElement('span');
    traceCountBadge.className = 'zippy-meta';
    traceCountBadge.textContent = '0 events';
    traceSummary.appendChild(traceTitle);
    traceSummary.appendChild(traceCountBadge);
    traceZippy.appendChild(traceSummary);

    const traceBody = document.createElement('div');
    traceBody.className = 'zippy-body';
    const traceLogEl = document.createElement('div');
    traceLogEl.className = 'terminal-log compact-log';
    traceLogEl.innerHTML =
      '<div class="term-line system-line">[System] Ready. Press Start Machine to connect at 9600 baud.</div>';
    traceBody.appendChild(traceLogEl);
    traceZippy.appendChild(traceBody);
    zippiesEl.appendChild(traceZippy);

    debugBody.appendChild(zippiesEl);
    debugZippy.appendChild(debugBody);
    cardEl.appendChild(debugZippy);
    parentContainer.appendChild(cardEl);

    return {
      machine,
      srcPath,
      activeEngine: null,
      activeTransport: null,
      traceEventsCount: 0,
      containerEl: cardEl,
      startBtn,
      stopBtn,
      stateBadge,
      resultBadge,
      resultMsgEl,
      bufferDisplay,
      bufferSizeBadge,
      varCountBadge,
      traceCountBadge,
      variablesTableBody,
      traceLogEl,
      configPreEl,
    };
  }

  private initEvents() {
    this.state.startBtn.addEventListener('click', () => this.start());
    this.state.stopBtn.addEventListener('click', () => this.stop());
  }

  private logTrace(
    msg: string,
    type: 'system' | 'log' | 'in' | 'out' | 'error' | 'transition' = 'system',
  ) {
    const el = document.createElement('div');
    el.className = `term-line ${type}-line`;
    const time = new Date().toLocaleTimeString();
    el.textContent = `[${time}] ${msg}`;
    this.state.traceLogEl.appendChild(el);
    this.state.traceLogEl.scrollTop = this.state.traceLogEl.scrollHeight;

    this.state.traceEventsCount++;
    this.state.traceCountBadge.textContent = `${this.state.traceEventsCount} events`;
  }

  private extractVariables(): {[key: string]: Variable} {
    const vars = this.state.machine.parameters?.variable;
    if (!vars || !Array.isArray(vars)) return {};
    const result: {[key: string]: Variable} = {};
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

  private updateVariablesUI(editable = true) {
    const vars = this.extractVariables();
    const entries = Object.entries(vars);
    this.state.varCountBadge.textContent = `${entries.length} vars`;

    this.state.variablesTableBody.innerHTML = '';
    if (entries.length === 0) {
      this.state.variablesTableBody.innerHTML =
        '<tr><td colspan="3" class="text-center text-muted">No variables defined</td></tr>';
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
          v.value = input.value;
          const mVars = this.state.machine.parameters?.variable;
          if (mVars && Array.isArray(mVars)) {
            const found = mVars.find((item) => item.name === k);
            if (found) found.value = input.value;
          }
          this.state.configPreEl.textContent = JSON.stringify(
            this.state.machine,
            null,
            2,
          );
        });
        tdVal.appendChild(input);
      } else {
        tdVal.textContent = v.secret
          ? v.value
            ? '<secret_redacted>'
            : ''
          : v.value || '';
        if (v.secret) tdVal.className = 'text-muted';
      }
      tr.appendChild(tdVal);

      const tdFlags = document.createElement('td');
      tdFlags.textContent = v.secret ? 'secret' : '-';
      tdFlags.className = 'text-muted';
      tr.appendChild(tdFlags);

      this.state.variablesTableBody.appendChild(tr);
    }
  }

  private setStatus(stateText: string, stateClass = 'state-badge') {
    this.state.stateBadge.className = `badge ${stateClass}`;
    this.state.stateBadge.textContent = stateText;
  }

  private setResult(
    resultCode: Result,
    message = '',
    resultClass = 'result-badge',
  ) {
    this.state.resultBadge.className = `badge ${resultClass}`;
    this.state.resultBadge.textContent = resultCode;
    this.state.resultMsgEl.textContent = message;
  }

  async start() {
    this.logTrace('Initiating WebSerial connection at 9600 baud...', 'system');
    this.state.bufferDisplay.textContent = '';
    this.state.bufferSizeBadge.textContent = '0 bytes';
    this.setResult('R_UNKNOWN', '', 'result-badge');
    this.setStatus('Connecting...', 'state-badge');

    if (!('serial' in navigator)) {
      this.logTrace(
        'WebSerial API is not supported in this browser. Please use Chrome or Edge.',
        'error',
      );
      this.setStatus('Error', 'result-failure');
      return;
    }

    try {
      const serialNavigator = navigator as unknown as {
        serial: {requestPort(): Promise<SerialPort>};
      };
      const port = await serialNavigator.serial.requestPort();
      const transport = new WebSerialTransport(port);
      this.logTrace('Opening serial port at 9600 baud...', 'system');
      await transport.open(9600);
      this.state.activeTransport = transport;
      this.logTrace('WebSerial connection established at 9600 baud.', 'system');

      // Create and wire engine
      const machineCopy = JSON.parse(
        JSON.stringify(this.state.machine),
      ) as Machine;
      const engine = new Engine(machineCopy, transport);
      this.state.activeEngine = engine;

      engine.onStateChange = (stateName: string) => {
        this.setStatus(`State: ${stateName}`, 'state-running');
        this.logTrace(`State transition -> ${stateName}`, 'transition');
        this.syncVariables(engine.getVariables());
      };

      engine.onCaseMatch = (label: string, matchedStr: string) => {
        const lbl = label ? `"${label}"` : 'unlabeled';
        this.logTrace(`Matched case ${lbl}: "${matchedStr}"`, 'log');
        this.syncVariables(engine.getVariables());
      };

      engine.onLog = (msg: string) => {
        this.logTrace(`[LOG] ${msg}`, 'log');
      };

      engine.onBufferUpdate = (bufferText: string) => {
        this.state.bufferDisplay.textContent = bufferText;
        this.state.bufferDisplay.scrollTop =
          this.state.bufferDisplay.scrollHeight;
        this.state.bufferSizeBadge.textContent = `${bufferText.length} bytes`;
      };

      this.state.startBtn.disabled = true;
      this.state.stopBtn.disabled = false;
      this.state.containerEl.classList.add('is-running');
      this.updateVariablesUI(false);

      this.logTrace('Running state machine lifecycle...', 'system');
      const history = await engine.run();
      await this.handleCompletion(history);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      this.logTrace(`Connection or execution error: ${msg}`, 'error');
      this.setStatus('Error', 'result-failure');
      await this.cleanup();
    }
  }

  async stop() {
    if (this.state.activeEngine) {
      this.logTrace('Manual termination requested by user.', 'system');
      this.state.activeEngine.injectSignal(
        'S_CANCEL',
        'User stopped execution',
      );
    }
  }

  private syncVariables(runtimeVars: {[key: string]: Variable}) {
    if (!this.state.machine.parameters) {
      this.state.machine.parameters = {};
    }
    if (!this.state.machine.parameters.variable) {
      this.state.machine.parameters.variable = [];
    }
    const mVars = this.state.machine.parameters.variable;
    for (const [k, v] of Object.entries(runtimeVars)) {
      if (Array.isArray(mVars)) {
        const found = mVars.find((item) => item.name === k);
        if (found) found.value = v.value;
        else mVars.push({name: k, value: v.value, secret: v.secret});
      }
    }
    this.updateVariablesUI(false);
  }

  private async handleCompletion(history: History) {
    // Expose history to global window object and console for DevTools inspection
    const globalObj = window as unknown as {
      chasmHistory?: History;
      chasmHistories?: {[name: string]: History};
    };
    globalObj.chasmHistory = history;
    globalObj.chasmHistories = globalObj.chasmHistories || {};
    globalObj.chasmHistories[this.state.machine.name] = history;

    console.log(
      `[Chasm] Execution History for "${this.state.machine.name}":`,
      history,
    );

    const endEvent = history.event.find((e: Event) => e.type === 'MachineEnd');
    const result = endEvent?.details?.result || 'R_UNKNOWN';
    const resultMsg = endEvent?.details?.result_message || '';

    let resClass = 'result-badge';
    if (result === 'R_SUCCESS') resClass = 'result-success';
    else if (result === 'R_FAILURE' || result === 'R_TIMEOUT')
      resClass = 'result-failure';

    this.setStatus('Terminated', 'state-badge');
    this.setResult(result, resultMsg, resClass);
    this.logTrace(
      `Execution completed: ${result} ${resultMsg ? `(${resultMsg})` : ''}`,
      result === 'R_SUCCESS' ? 'system' : 'error',
    );

    await this.cleanup();
  }

  private async cleanup() {
    this.state.startBtn.disabled = false;
    this.state.stopBtn.disabled = true;
    this.state.containerEl.classList.remove('is-running');

    if (this.state.activeTransport) {
      try {
        await this.state.activeTransport.close();
      } catch (err: unknown) {
        // Ignore close errors
      }
      this.state.activeTransport = null;
    }
    this.state.activeEngine = null;
    this.updateVariablesUI(true);
  }
}

/**
 * Initializes all machine cards specified via data-src in the page HTML.
 */
export async function initCompactPage() {
  const container = document.getElementById(
    'machines-container',
  ) as HTMLElement;
  if (!container) return;

  // Find all elements with [data-src] or .chasm-machine
  const machineSlots = document.querySelectorAll<HTMLElement>(
    '[data-machine-src], [data-src].chasm-machine, .chasm-machine-slot[data-src]',
  );

  if (machineSlots.length === 0) {
    container.innerHTML =
      '<div class="card text-muted text-center">No machine files specified in HTML. Add &lt;div class="chasm-machine-slot" data-src="machines/..."&gt;&lt;/div&gt; to define machines.</div>';
    return;
  }

  for (const slot of Array.from(machineSlots)) {
    const srcPath =
      slot.getAttribute('data-machine-src') || slot.getAttribute('data-src');
    if (!srcPath) continue;

    // Show temporary loading indicator in slot
    slot.innerHTML = `<div class="card text-muted" style="padding: 12px;">Loading state machine: <code>${srcPath}</code>...</div>`;

    try {
      const resp = await fetch(srcPath);
      if (!resp.ok) {
        throw new Error(`HTTP ${resp.status} ${resp.statusText}`);
      }
      const machine: Machine = await resp.json();

      // Clear slot and render machine controller inside it
      slot.innerHTML = '';
      new MachineCardController(machine, srcPath, slot);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      slot.innerHTML = `
        <div class="card" style="border-color: var(--accent-red); padding: 12px;">
          <strong style="color: var(--accent-red);">Failed to load machine from <code>${srcPath}</code>:</strong> ${msg}
        </div>
      `;
    }
  }
}

// Auto-run on DOMContentLoaded
if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', () => initCompactPage());
} else {
  initCompactPage();
}
