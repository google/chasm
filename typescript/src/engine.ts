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

// Chasm Execution Engine Implementation

import {Buffer} from './buffer.js';
import {Clock, SystemClock, TimerHandle} from './clock.js';
import {formatDurationMs} from './durations.js';
import {
  extractTemplateVariableRefs,
  renderTemplate as renderMustache,
  TemplateError,
} from './template.js';
import {Transport} from './transport.js';
import {
  Case,
  Event,
  EventDetails,
  EventType,
  History,
  Machine,
  Result,
  RuntimeContext,
  Signal,
  State,
  TemplateLambda,
  Variable,
} from './types.js';

/** Default parameters from spec section 3.2. */
export const DEFAULT_START_STATE = 'Start';
export const DEFAULT_STATE_TIMEOUT_MS = 10_000;
export const DEFAULT_GLOBAL_TIMEOUT_MS = 300_000;

/** Error thrown when a Machine definition fails static validation. */
export class ValidationError extends Error {
  readonly problems: string[];

  constructor(problems: string[]) {
    super('Static Configuration Validation Failed:\n- ' + problems.join('\n- '));
    this.name = 'ValidationError';
    this.problems = [...problems];
  }
}

/** Optional configuration for Engine execution. */
export interface EngineOptions {
  /** Clock used for timestamps, sleeps, and timeouts. Defaults to SystemClock. */
  clock?: Clock;
  /** Initial variable value overrides (each variable must be declared by the machine). */
  variables?: Record<string, string>;
  /** Additional template functions exposed under `F`. */
  functions?: Record<string, () => TemplateLambda>;
}

const ALLOWED_MACHINE_KEYS = new Set([
  'name',
  'description',
  'version',
  'parameters',
  'state',
]);

const ALLOWED_PARAMETERS_KEYS = new Set([
  'default_timeout_ms',
  'defaultTimeoutMs',
  'global_timeout_ms',
  'globalTimeoutMs',
  'variable',
  'start_state',
  'startState',
  'read_buffer_size',
  'readBufferSize',
  'restart_strategy',
  'restartStrategy',
  'resume_state',
  'resumeState',
]);

const ALLOWED_VARIABLE_KEYS = new Set(['name', 'value', 'secret']);

const ALLOWED_STATE_KEYS = new Set([
  'name',
  'pre_sleep_ms',
  'preSleepMs',
  'send_first',
  'sendFirst',
  'timeout_ms',
  'timeoutMs',
  'mode',
  'case',
  'max_attempts',
  'maxAttempts',
]);

const ALLOWED_CASE_KEYS = new Set([
  'label',
  'regexp',
  'signal',
  'signal_reason',
  'signalReason',
  'match_var',
  'matchVar',
  'pre_sleep_ms',
  'preSleepMs',
  'send',
  'post_sleep_ms',
  'postSleepMs',
  'set_timeout_ms',
  'setTimeoutMs',
  'set_variable',
  'setVariable',
  'set_resume_state',
  'setResumeState',
  'flush',
  'log_message',
  'logMessage',
  'result',
  'result_message',
  'resultMessage',
  'goto',
]);

const SIGNAL_PRIORITY: Record<string, number> = {
  S_GLOBAL_TIMEOUT: 1,
  S_ERROR: 2,
  S_MAX_ATTEMPTS: 3,
  S_CANCEL: 4,
  S_EOF: 5,
  S_TIMEOUT: 6,
};

/**
 * Core Finite State Machine (FSM) Engine that drives Chasm machine definitions
 * against transport streams.
 */
export class Engine {
  private machine: Machine;
  private transport: Transport;
  private clock: Clock;
  private inputVariables: Record<string, string>;
  private customFunctions: Record<string, () => TemplateLambda>;
  buffer: Buffer;

  private built = false;
  private currentState: State | null = null;
  private currentStateTimeoutMs = DEFAULT_STATE_TIMEOUT_MS;
  private caseSequenceIndex = 0;
  private stateAttempts = 0;
  private variables: {[key: string]: Variable} = {};
  private statePath: string[] = [];

  private result: Result = 'R_UNKNOWN';
  private resultMessage = '';

  private historyEvents: Event[] = [];
  private startTime = 0;
  private endTime = 0;

  private rawHistoryBuffer = ''; // Full unsanitized buffer
  private bufferState = ''; // Buffer data received in current state
  private bufferBefore = ''; // Buffer up to the match

  private running = false;
  private stateTimeoutId: TimerHandle | null = null;
  private globalTimeoutId: TimerHandle | null = null;
  private activeSleepTimer: TimerHandle | null = null;
  private activeSleepResolve: (() => void) | null = null;

  private wakeUp: (() => void) | null = null;
  private pendingSignals: Array<{signal: Signal; reason?: string}> = [];
  private currentSignalReason = '';

  // Callbacks for UI integration
  onStateChange?: (stateName: string) => void;
  onCaseMatch?: (caseLabel: string, matchedStr: string) => void;
  onLog?: (msg: string) => void;
  onTerminate?: (history: History) => void;
  onBufferUpdate?: (bufferContent: string) => void;

  constructor(
    machine: Machine,
    transport: Transport,
    options: EngineOptions = {},
  ) {
    this.machine = JSON.parse(JSON.stringify(machine)) as Machine;
    this.transport = transport;
    this.clock = options.clock ?? new SystemClock();
    this.inputVariables = options.variables ? {...options.variables} : {};
    this.customFunctions = options.functions ? {...options.functions} : {};
    this.buffer = new Buffer();
  }

  /** Returns the current runtime variable map. */
  getVariables(): {[key: string]: Variable} {
    return this.variables;
  }

  /** Returns the names of states entered during execution, in order. */
  getStatePath(): string[] {
    return [...this.statePath];
  }

  /** Returns the final (or current) result and result message. */
  getResult(): {result: Result; resultMessage: string} {
    return {result: this.result, resultMessage: this.resultMessage};
  }

  /**
   * Initializes variables from machine parameters and applies input overrides.
   */
  private initializeVariables() {
    this.variables = {};
    const vars = this.machine.parameters?.variable;
    if (vars && Array.isArray(vars)) {
      for (const v of vars) {
        this.variables[v.name] = {
          name: v.name,
          value: v.value || '',
          secret: !!v.secret,
        };
      }
    }
    for (const [name, value] of Object.entries(this.inputVariables)) {
      if (!this.variables[name]) {
        throw new Error(`Input variable "${name}" is not declared by machine.`);
      }
      this.variables[name].value = value;
    }
  }

  /**
   * Translates Python/Go style regex named groups (?P<name>...) to JS style (?<name>...).
   */
  private convertRegex(pattern: string): string {
    return pattern.replace(/\(\?P<(\w+)>/g, '(?<$1>');
  }

  private sleep(ms: number): Promise<void> {
    if (ms <= 0) {
      return Promise.resolve();
    }
    return new Promise((resolve) => {
      this.activeSleepResolve = resolve;
      this.activeSleepTimer = this.clock.setTimeout(() => {
        this.activeSleepTimer = null;
        this.activeSleepResolve = null;
        resolve();
      }, ms);
    });
  }

  private interruptSleepIfNeeded(signal: Signal) {
    if (
      (signal === 'S_GLOBAL_TIMEOUT' ||
        signal === 'S_CANCEL' ||
        signal === 'S_ERROR') &&
      this.activeSleepTimer !== null
    ) {
      this.clock.clearTimeout(this.activeSleepTimer);
      this.activeSleepTimer = null;
      const resolve = this.activeSleepResolve;
      this.activeSleepResolve = null;
      if (resolve) {
        resolve();
      }
    }
  }

  /**
   * Performs static validation of the machine configuration (spec section 8.2).
   * Throws `ValidationError` if any rule is violated.
   */
  validate(): void {
    const errors: string[] = [];

    const checkAllowedKeys = (
      obj: unknown,
      allowed: Set<string>,
      context: string,
    ) => {
      if (typeof obj !== 'object' || obj === null) return;
      for (const k of Object.keys(obj)) {
        if (!allowed.has(k)) {
          errors.push(`Unknown field "${k}" in ${context}.`);
        }
      }
    };

    // 0. Strict Schema Field Validation
    checkAllowedKeys(this.machine, ALLOWED_MACHINE_KEYS, 'Machine definition');

    if (this.machine.parameters) {
      checkAllowedKeys(
        this.machine.parameters,
        ALLOWED_PARAMETERS_KEYS,
        'machine parameters',
      );
      const vars = this.machine.parameters.variable;
      if (vars && Array.isArray(vars)) {
        for (const [idx, v] of vars.entries()) {
          checkAllowedKeys(
            v,
            ALLOWED_VARIABLE_KEYS,
            `parameters.variable[${idx}]`,
          );
        }
      }
    }

    if (Array.isArray(this.machine.state)) {
      for (const s of this.machine.state) {
        checkAllowedKeys(
          s,
          ALLOWED_STATE_KEYS,
          `state "${s.name || 'unnamed'}"`,
        );
        if (Array.isArray(s.case)) {
          for (const [idx, c] of s.case.entries()) {
            checkAllowedKeys(
              c,
              ALLOWED_CASE_KEYS,
              `state "${s.name || 'unnamed'}" case ${idx + 1}`,
            );
            if (Array.isArray(c.set_variable)) {
              for (const [svIdx, sv] of c.set_variable.entries()) {
                checkAllowedKeys(
                  sv,
                  ALLOWED_VARIABLE_KEYS,
                  `state "${s.name || 'unnamed'}" case ${idx + 1} set_variable[${svIdx}]`,
                );
              }
            }
          }
        }
      }
    }

    // 1. Start State Validation
    const startStateName =
      this.machine.parameters?.start_state || DEFAULT_START_STATE;
    const states = this.machine.state || [];
    const hasStart = states.some((s: State) => s.name === startStateName);
    if (!hasStart) {
      errors.push(`Machine must have a "${startStateName}" state.`);
    }

    // 2. State Name Uniqueness
    const stateNames = new Set<string>();
    for (const s of states) {
      if (stateNames.has(s.name)) {
        errors.push(`Duplicate state name: "${s.name}".`);
      }
      stateNames.add(s.name);
    }

    // 3. Variables Validation
    const declaredVars = new Set<string>();
    const variables = this.machine.parameters?.variable;
    if (variables && Array.isArray(variables)) {
      for (const v of variables) {
        if (declaredVars.has(v.name)) {
          errors.push(`Duplicate variable name: "${v.name}".`);
        }
        declaredVars.add(v.name);
      }
    }

    const checkTemplate = (tmpl: string, context: string) => {
      try {
        for (const v of extractTemplateVariableRefs(tmpl)) {
          if (!declaredVars.has(v)) {
            errors.push(`Undeclared variable "${v}" referenced in ${context}.`);
          }
        }
      } catch (err: unknown) {
        const msg =
          err instanceof TemplateError || err instanceof Error
            ? err.message
            : String(err);
        errors.push(`Invalid template in ${context}: ${msg}`);
      }
    };

    const extractRegexGroups = (pattern: string): string[] => {
      const groups: string[] = [];
      const regex = /\(\?(?:P<|<)(\w+)>/g;
      let match;
      while ((match = regex.exec(pattern)) !== null) {
        groups.push(match[1]);
      }
      return groups;
    };

    // 4. State/Case Connectivity & Timeout Validation
    const globalTimeout =
      this.machine.parameters?.global_timeout_ms ?? DEFAULT_GLOBAL_TIMEOUT_MS;
    const defaultTimeout =
      this.machine.parameters?.default_timeout_ms ?? DEFAULT_STATE_TIMEOUT_MS;

    const defaultSignals: Signal[] = [
      'S_GLOBAL_TIMEOUT',
      'S_ERROR',
      'S_CANCEL',
      'S_EOF',
      'S_TIMEOUT',
    ];

    for (const s of states) {
      if (s.max_attempts !== undefined && s.max_attempts < 0) {
        errors.push(`State "${s.name}" max_attempts must be >= 0.`);
      }

      const timeout = s.timeout_ms ?? defaultTimeout;
      if (timeout >= globalTimeout) {
        errors.push(
          `State "${s.name}" timeout (${timeout}ms) must be strictly less than global timeout (${globalTimeout}ms).`,
        );
      }

      if (s.send_first) {
        checkTemplate(s.send_first, `send_first of state "${s.name}"`);
      }

      const cases = s.case || [];
      const seenRegexps = new Set<string>();
      const overriddenSignals = new Set<Signal>();
      let hasGoto = false;

      for (const c of cases) {
        if (c.goto) {
          hasGoto = true;
          if (c.goto !== 'End' && !stateNames.has(c.goto)) {
            errors.push(
              `State "${s.name}" case transitions to unknown state "${c.goto}".`,
            );
          }
        }

        if (c.signal) {
          overriddenSignals.add(c.signal);
        }

        const isAlwaysMatch =
          c.regexp === undefined &&
          c.match_var === undefined &&
          c.signal === undefined;
        if (isAlwaysMatch && !c.goto) {
          errors.push(
            `State "${s.name}" case has no matchers (always match) and must define a "goto" transition.`,
          );
        }

        if (c.match_var && !declaredVars.has(c.match_var)) {
          errors.push(
            `State "${s.name}" case references undeclared match_var "${c.match_var}".`,
          );
        }

        if (c.regexp !== undefined) {
          if (
            (s.mode === undefined || s.mode === 'C_ANY') &&
            c.match_var === undefined &&
            c.signal === undefined
          ) {
            if (seenRegexps.has(c.regexp)) {
              errors.push(
                `Duplicate regexp "${c.regexp}" in state "${s.name}".`,
              );
            }
            seenRegexps.add(c.regexp);
          }

          if (!c.regexp.includes('{{')) {
            try {
              new RegExp(this.convertRegex(c.regexp));
            } catch (err: unknown) {
              const msg = err instanceof Error ? err.message : String(err);
              errors.push(
                `Invalid regular expression in state "${s.name}" case: "${c.regexp}" - ${msg}`,
              );
            }
          }

          for (const g of extractRegexGroups(c.regexp)) {
            if (!declaredVars.has(g)) {
              errors.push(
                `Undeclared variable "${g}" referenced in named capture group of state "${s.name}".`,
              );
            }
          }

          checkTemplate(c.regexp, `regexp template of state "${s.name}"`);
        }

        if (c.send) {
          checkTemplate(c.send, `send template of state "${s.name}"`);
        }

        if (c.set_variable) {
          for (const sv of c.set_variable) {
            if (!declaredVars.has(sv.name)) {
              errors.push(
                `State "${s.name}" case tries to set undeclared variable "${sv.name}".`,
              );
            }
            if (sv.value) {
              checkTemplate(
                sv.value,
                `set_variable "${sv.name}" in state "${s.name}"`,
              );
            }
          }
        }

        if (c.log_message) {
          checkTemplate(c.log_message, `log_message of state "${s.name}"`);
        }
        if (c.result_message) {
          checkTemplate(
            c.result_message,
            `result_message of state "${s.name}"`,
          );
        }
      }

      // Implicit default signal handlers provide an exit unless every one of them
      // has been explicitly overridden without a goto (spec section 8.2.1).
      if (s.name !== 'End' && !hasGoto) {
        const hasImplicitExit =
          defaultSignals.some((sig) => !overriddenSignals.has(sig)) ||
          (!!s.max_attempts &&
            s.max_attempts > 0 &&
            !overriddenSignals.has('S_MAX_ATTEMPTS'));
        if (!hasImplicitExit) {
          errors.push(
            `State "${s.name}" has no goto transition and overrides all implicit signal handlers without one.`,
          );
        }
      }

      if (s.mode === 'C_SEQUENCE') {
        const sequenced = cases.filter(
          (c: Case) =>
            (c.regexp !== undefined || c.match_var !== undefined) &&
            c.signal === undefined,
        );
        if (sequenced.length < 2) {
          errors.push(
            `For CaseModeSequence, at least two Cases must have a 'Regexp' or 'MatchVar' directive in state "${s.name}".`,
          );
        }
        if (sequenced.length > 0 && !sequenced[sequenced.length - 1].goto) {
          errors.push(
            `In C_SEQUENCE mode, the last sequenced Case in state "${s.name}" must define a "goto" transition.`,
          );
        }
      }
    }

    if (errors.length > 0) {
      throw new ValidationError(errors);
    }
  }

  /**
   * Appends default lifecycle signal cases to every state if not already defined.
   */
  private build(): void {
    if (this.built) return;
    this.built = true;

    const defaults: Case[] = [
      {
        label: 'Signal_GlobalTimeout',
        signal: 'S_GLOBAL_TIMEOUT',
        result: 'R_TIMEOUT',
        result_message: "In state '{{{CurrentState}}}': {{{SignalReason}}}",
        goto: 'End',
      },
      {
        label: 'Signal_Error',
        signal: 'S_ERROR',
        result: 'R_FAILURE',
        result_message:
          "Error in state '{{{CurrentState}}}': {{{SignalReason}}}",
        goto: 'End',
      },
      {
        label: 'Signal_Cancel',
        signal: 'S_CANCEL',
        result: 'R_CANCELLED',
        result_message: 'Cancel signal received',
        goto: 'End',
      },
      {
        label: 'Signal_EOF',
        signal: 'S_EOF',
        result: 'R_FAILURE',
        result_message: "EOF received in state '{{{CurrentState}}}'",
        goto: 'End',
      },
      {
        label: 'Signal_Timeout',
        signal: 'S_TIMEOUT',
        result: 'R_TIMEOUT',
        result_message:
          "Timeout in state '{{{CurrentState}}}': {{{SignalReason}}}",
        goto: 'End',
      },
    ];

    const states = this.machine.state || [];
    for (const s of states) {
      if (s.name === 'End') {
        continue;
      }

      if (!s.case) {
        s.case = [];
      }

      for (const dc of defaults) {
        const hasCase = s.case.some((c: Case) => c.signal === dc.signal);
        if (!hasCase) {
          s.case.push({...dc});
        }
      }

      if (s.max_attempts && s.max_attempts > 0) {
        const hasMaxAttemptsCase = s.case.some(
          (c: Case) => c.signal === 'S_MAX_ATTEMPTS',
        );
        if (!hasMaxAttemptsCase) {
          s.case.push({
            label: 'Signal_MaxAttempts',
            signal: 'S_MAX_ATTEMPTS',
            result: 'R_LOOPING',
            result_message: "In state '{{{CurrentState}}}': {{{SignalReason}}}",
            goto: 'End',
          });
        }
      }

      // Re-order cases: signals first according to standard priority; stable for non-signals.
      s.case.sort((a, b) => {
        const aPri = a.signal ? SIGNAL_PRIORITY[a.signal] || 100 : 100;
        const bPri = b.signal ? SIGNAL_PRIORITY[b.signal] || 100 : 100;
        return aPri - bPri;
      });
    }
  }

  /**
   * Injects an asynchronous lifecycle signal into the execution loop.
   */
  injectSignal(signal: Signal, reason?: string): void {
    this.pendingSignals.push({signal, reason});
    this.pendingSignals.sort(
      (a, b) =>
        (SIGNAL_PRIORITY[a.signal] || 100) - (SIGNAL_PRIORITY[b.signal] || 100),
    );
    this.interruptSleepIfNeeded(signal);
    this.triggerWakeup();
  }

  /** Convenience method to cancel execution with S_CANCEL. */
  cancel(reason = 'Cancel signal received'): void {
    this.injectSignal('S_CANCEL', reason);
  }

  private triggerWakeup() {
    if (this.wakeUp) {
      const resolve = this.wakeUp;
      this.wakeUp = null;
      resolve();
    }
  }

  private async awaitEvent(): Promise<void> {
    return new Promise<void>((resolve) => {
      this.wakeUp = resolve;
    });
  }

  private findState(name: string): State | undefined {
    return (this.machine.state || []).find((s: State) => s.name === name);
  }

  /**
   * Renders an Mstring Mustache template against the runtime context.
   */
  private renderTemplate(template: string): string {
    const context = this.buildRuntimeContext();
    return renderMustache(template, context);
  }

  private buildRuntimeContext(): RuntimeContext {
    const vMap: {
      [key: string]: {Value: string; Secret: boolean; Name: string};
    } = {};
    for (const [k, v] of Object.entries(this.variables)) {
      vMap[k] = {
        Value: v.value || '',
        Secret: !!v.secret,
        Name: v.name,
      };
    }

    return {
      BufferState: this.bufferState,
      BufferBefore: this.bufferBefore,
      CurrentState: this.currentState?.name || '',
      SignalReason: this.currentSignalReason,
      StateAttempts: this.stateAttempts,
      V: vMap,
      F: {
        Upper: () => (text: string, render: (t: string) => string) =>
          render(text).toUpperCase(),
        Lower: () => (text: string, render: (t: string) => string) =>
          render(text).toLowerCase(),
        ...this.customFunctions,
      },
    };
  }

  /**
   * Updates a variable, masking secrets in debug logs.
   */
  private updateVariable(name: string, value: string) {
    if (this.variables[name]) {
      this.variables[name].value = value;
      const isSecret = this.variables[name].secret;
      const displayVal = isSecret ? '<secret_redacted>' : value;
      this.log(`Variable "${name}" updated to "${displayVal}"`);
    }
  }

  /**
   * Harvests variables from regex named capture groups.
   */
  private harvestGroups(groups?: {[key: string]: string}) {
    if (!groups) return;
    for (const [name, val] of Object.entries(groups)) {
      if (val !== undefined) {
        this.updateVariable(name, val);
      }
    }
  }

  private sanitize(text: string): string {
    if (!text) return text;
    let sanitized = text;
    for (const v of Object.values(this.variables)) {
      if (v.secret && v.value) {
        const escapedVal = v.value.replace(/[-/\\^$*+?.()|[\]{}]/g, '\\$&');
        sanitized = sanitized.replace(
          new RegExp(escapedVal, 'g'),
          '<secret_redacted>',
        );
      }
    }
    return sanitized;
  }

  private log(msg: string) {
    const sanitizedMsg = this.sanitize(msg);
    if (this.onLog) {
      this.onLog(sanitizedMsg);
    }
  }

  private logEvent(
    type: EventType,
    details?: EventDetails,
    logMessage?: string,
  ) {
    const sanitizedDetails = details
      ? (JSON.parse(this.sanitize(JSON.stringify(details))) as EventDetails)
      : undefined;
    this.historyEvents.push({
      timestamp_ms: this.clock.now(),
      buffer: this.sanitize(this.buffer.peek()),
      type,
      details: sanitizedDetails,
      log_message:
        logMessage !== undefined ? this.sanitize(logMessage) : undefined,
    });
  }

  private getChangedVarsSnapshot(): {[key: string]: string} {
    const snapshot: {[key: string]: string} = {};
    for (const [k, v] of Object.entries(this.variables)) {
      snapshot[k] = v.value || '';
    }
    return snapshot;
  }

  private getChangedVarsDiff(
    before: {[key: string]: string},
    after: {[key: string]: string},
  ): Variable[] {
    const diff: Variable[] = [];
    for (const [k, v] of Object.entries(after)) {
      if (before[k] !== v) {
        diff.push({
          name: k,
          value: this.variables[k].secret ? '<secret_redacted>' : v,
          secret: this.variables[k].secret,
        });
      }
    }
    return diff;
  }

  private armStateTimeout(stateName: string, timeoutMs: number) {
    if (this.stateTimeoutId !== null) {
      this.clock.clearTimeout(this.stateTimeoutId);
      this.stateTimeoutId = null;
    }
    this.currentStateTimeoutMs = timeoutMs;
    this.stateTimeoutId = this.clock.setTimeout(() => {
      this.stateTimeoutId = null;
      this.injectSignal(
        'S_TIMEOUT',
        `state timeout expired (${formatDurationMs(timeoutMs)})`,
      );
    }, timeoutMs);
  }

  /**
   * Executes the Chasm state machine.
   */
  async run(): Promise<History> {
    this.validate();
    this.build();
    this.initializeVariables();

    this.running = true;
    this.startTime = this.clock.now();
    this.logEvent('MachineStart');
    this.log('FSM execution started.');

    // Connect Transport Data Stream
    this.transport.onData((data: string) => {
      this.buffer.append(data);
      this.rawHistoryBuffer += data;
      this.bufferState += data;
      if (this.onBufferUpdate) {
        this.onBufferUpdate(this.sanitize(this.rawHistoryBuffer));
      }
      this.triggerWakeup();
    });

    this.transport.onClose(() => {
      this.injectSignal('S_EOF', 'Transport stream closed.');
    });

    this.transport.onError((err: Error) => {
      this.injectSignal('S_ERROR', `Transport error: ${err.message}`);
    });

    // Start Global Timeout
    const globalTimeout =
      this.machine.parameters?.global_timeout_ms ?? DEFAULT_GLOBAL_TIMEOUT_MS;
    this.globalTimeoutId = this.clock.setTimeout(() => {
      this.globalTimeoutId = null;
      this.injectSignal(
        'S_GLOBAL_TIMEOUT',
        `Global Timeout expired after ${formatDurationMs(globalTimeout)}`,
      );
    }, globalTimeout);

    let nextStateName: string | undefined =
      this.machine.parameters?.start_state || DEFAULT_START_STATE;

    try {
      while (this.running && nextStateName) {
        const state = this.findState(nextStateName);
        if (!state) {
          throw new Error(`State "${nextStateName}" not found.`);
        }

        await this.enterState(state);

        let stateTransitioned = false;
        while (this.running && !stateTransitioned) {
          const cases = state.case || [];

          // 1. Priority Interrupt: check lifecycle signals
          if (this.pendingSignals.length > 0) {
            const sig = this.pendingSignals.shift()!;
            this.currentSignalReason = sig.reason || `Signal ${sig.signal}`;

            const matchedSignalCase = cases.find((c: Case) => {
              if (c.signal !== sig.signal) return false;
              if (c.signal_reason) {
                const pattern = this.renderTemplate(c.signal_reason);
                return new RegExp(this.convertRegex(pattern)).test(
                  this.currentSignalReason,
                );
              }
              return true;
            });

            if (matchedSignalCase) {
              nextStateName = await this.handleCaseMatch(
                state,
                matchedSignalCase,
                this.currentSignalReason,
              );
              if (nextStateName || !this.running) {
                stateTransitioned = true;
                break;
              } else {
                // Stay in current state
                stateTransitioned = false;
                this.stateAttempts++;

                if (
                  state.max_attempts &&
                  state.max_attempts > 0 &&
                  this.stateAttempts >= state.max_attempts
                ) {
                  this.injectSignal(
                    'S_MAX_ATTEMPTS',
                    `max attempts reached (${state.max_attempts})`,
                  );
                }

                // Re-arm the state timeout unless overridden by set_timeout_ms
                if (!matchedSignalCase.set_timeout_ms) {
                  this.armStateTimeout(state.name, this.currentStateTimeoutMs);
                }
                continue;
              }
            } else {
              // Fallback for unhandled signals.
              this.terminate(
                sig.signal === 'S_GLOBAL_TIMEOUT' || sig.signal === 'S_TIMEOUT'
                  ? 'R_TIMEOUT'
                  : sig.signal === 'S_MAX_ATTEMPTS'
                    ? 'R_LOOPING'
                    : sig.signal === 'S_CANCEL'
                      ? 'R_CANCELLED'
                      : 'R_FAILURE',
                this.currentSignalReason,
              );
              stateTransitioned = true;
              break;
            }
          }

          // 2. Regular matchers (regexp / match_var / always-match)
          let matchedCase: Case | null = null;
          let matchedStr = '';
          let seqIdx = -1;

          for (const c of cases) {
            if (c.signal !== undefined) {
              continue;
            }

            const isAlwaysMatch =
              c.regexp === undefined && c.match_var === undefined;

            seqIdx++;
            if (
              state.mode === 'C_SEQUENCE' &&
              seqIdx !== this.caseSequenceIndex
            ) {
              continue;
            }

            if (isAlwaysMatch) {
              matchedCase = c;
              matchedStr = '';
              break;
            } else if (c.match_var !== undefined) {
              const v = this.variables[c.match_var];
              const val = v?.value || '';
              const pattern = this.renderTemplate(c.regexp || '');
              const regex = new RegExp(this.convertRegex(pattern));
              const match = regex.exec(val);
              if (match) {
                matchedCase = c;
                matchedStr = match[0];
                this.harvestGroups(match.groups);
                break;
              }
            } else if (c.regexp !== undefined) {
              const bufStr = this.buffer.peek();
              const pattern = this.renderTemplate(c.regexp);
              const regex = new RegExp(this.convertRegex(pattern));
              const match = regex.exec(bufStr);
              if (match) {
                matchedCase = c;
                matchedStr = match[0];
                const matchEndIndex = match.index + match[0].length;

                this.bufferBefore = bufStr.substring(0, matchEndIndex);
                this.buffer.flush(matchEndIndex);

                this.harvestGroups(match.groups);
                break;
              }
            }
          }

          if (matchedCase) {
            nextStateName = await this.handleCaseMatch(
              state,
              matchedCase,
              matchedStr,
            );

            if (nextStateName || !this.running) {
              stateTransitioned = true;
            } else {
              // Stay in current state
              stateTransitioned = false;

              if (state.mode === 'C_SEQUENCE') {
                this.caseSequenceIndex++;
              }

              this.stateAttempts++;

              if (
                state.max_attempts &&
                state.max_attempts > 0 &&
                this.stateAttempts >= state.max_attempts
              ) {
                this.injectSignal(
                  'S_MAX_ATTEMPTS',
                  `max attempts reached (${state.max_attempts})`,
                );
              }

              // Re-arm the state timeout unless overridden by set_timeout_ms
              if (!matchedCase.set_timeout_ms) {
                this.armStateTimeout(state.name, this.currentStateTimeoutMs);
              }
            }
          } else {
            // Await more data/signals
            await this.awaitEvent();
          }
        }
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      this.terminate('R_FAILURE', `Runtime error: ${msg}`);
    } finally {
      this.cleanup();
    }

    return this.buildHistory();
  }

  private async enterState(state: State) {
    this.currentState = state;
    this.caseSequenceIndex = 0;
    this.stateAttempts = 0;
    this.bufferState = '';
    this.statePath.push(state.name);
    this.log(`Entering state "${state.name}"`);

    if (this.onStateChange) {
      this.onStateChange(state.name);
    }
    this.logEvent('StateChange', {state_name: state.name});

    if (state.pre_sleep_ms && state.pre_sleep_ms > 0) {
      await this.sleep(state.pre_sleep_ms);
      if (
        this.pendingSignals.some(
          (s) =>
            s.signal === 'S_GLOBAL_TIMEOUT' ||
            s.signal === 'S_CANCEL' ||
            s.signal === 'S_ERROR',
        )
      ) {
        return;
      }
    }

    if (state.send_first) {
      const rendered = this.renderTemplate(state.send_first);
      this.log(`Sending initial: "${this.sanitize(rendered)}"`);
      await this.transport.write(rendered);
      this.logEvent('StateChange', {state_name: state.name, sent: rendered});
    }

    // Arm state timeout after pre_sleep_ms and send_first (spec section 4.1).
    const timeoutMs =
      state.timeout_ms ??
      this.machine.parameters?.default_timeout_ms ??
      DEFAULT_STATE_TIMEOUT_MS;
    this.armStateTimeout(state.name, timeoutMs);
  }

  private async handleCaseMatch(
    state: State,
    c: Case,
    matchedStr: string,
  ): Promise<string | undefined> {
    if (this.stateTimeoutId !== null) {
      this.clock.clearTimeout(this.stateTimeoutId);
      this.stateTimeoutId = null;
    }

    this.log(
      `Matched Case: label="${c.label || ''}" matched="${this.sanitize(matchedStr)}"`,
    );
    if (this.onCaseMatch) {
      this.onCaseMatch(c.label || '', matchedStr);
    }

    const changedVarsBefore = this.getChangedVarsSnapshot();

    if (c.pre_sleep_ms && c.pre_sleep_ms > 0) {
      await this.sleep(c.pre_sleep_ms);
    }

    let sentData = '';
    if (c.send) {
      sentData = this.renderTemplate(c.send);
      this.log(`Sending case action: "${this.sanitize(sentData)}"`);
      await this.transport.write(sentData);
    }

    if (c.set_variable) {
      for (const sv of c.set_variable) {
        const renderedVal = sv.value ? this.renderTemplate(sv.value) : '';
        this.updateVariable(sv.name, renderedVal);
      }
    }

    if (c.post_sleep_ms && c.post_sleep_ms > 0) {
      await this.sleep(c.post_sleep_ms);
    }

    if (c.set_timeout_ms && c.set_timeout_ms > 0) {
      this.armStateTimeout(state.name, c.set_timeout_ms);
    }

    if (c.result) {
      this.result = c.result;
    }
    if (c.result_message !== undefined) {
      this.resultMessage = this.renderTemplate(c.result_message);
    }

    if (c.flush) {
      this.log('Flushing input buffer.');
      this.buffer.clear();
    }

    let customLog: string | undefined = undefined;
    if (c.log_message) {
      customLog = this.renderTemplate(c.log_message);
      this.log(`[USER LOG] ${customLog}`);
    }

    const changedVarsAfter = this.getChangedVarsSnapshot();
    const changedVars = this.getChangedVarsDiff(
      changedVarsBefore,
      changedVarsAfter,
    );

    this.logEvent(
      'CaseMatch',
      {
        state_name: state.name,
        case_label: c.label,
        matched_string: matchedStr,
        changed_variable: changedVars,
        sent: sentData,
        sequence_number:
          state.mode === 'C_SEQUENCE' ? this.caseSequenceIndex : undefined,
      },
      customLog,
    );

    if (c.goto === 'End') {
      // Reaching End without setting a result leaves R_UNKNOWN (spec section 4.1).
      this.terminate(this.result, this.resultMessage);
      return undefined;
    }

    return c.goto;
  }

  private terminate(result: Result, message: string) {
    if (!this.running) return;
    this.running = false;
    this.result = result;
    this.resultMessage = message;
    this.endTime = this.clock.now();
    this.log(`FSM execution terminated: Result=${result}, Message=${message}`);
    this.logEvent('MachineEnd', {result, result_message: message});
  }

  private cleanup() {
    if (this.stateTimeoutId !== null) {
      this.clock.clearTimeout(this.stateTimeoutId);
      this.stateTimeoutId = null;
    }
    if (this.globalTimeoutId !== null) {
      this.clock.clearTimeout(this.globalTimeoutId);
      this.globalTimeoutId = null;
    }
    if (this.activeSleepTimer !== null) {
      this.clock.clearTimeout(this.activeSleepTimer);
      this.activeSleepTimer = null;
      this.activeSleepResolve = null;
    }
    this.running = false;
  }

  private buildHistory(): History {
    // Redact secret initial parameters in history representation
    const sanitizedMachine = JSON.parse(
      JSON.stringify(this.machine),
    ) as Machine;
    const paramVars = sanitizedMachine.parameters?.variable;
    if (Array.isArray(paramVars)) {
      for (const v of paramVars) {
        const runtimeVar = this.variables[v.name];
        if (runtimeVar) {
          if (runtimeVar.secret) {
            v.value = '<secret_redacted>';
          } else {
            v.value = runtimeVar.value;
          }
        }
      }
    }

    const history: History = {
      machine: sanitizedMachine,
      start_time_ms: this.startTime,
      end_time_ms: this.endTime,
      event: this.historyEvents,
      buffer: this.sanitize(this.rawHistoryBuffer),
    };

    if (typeof globalThis !== 'undefined' && 'window' in globalThis) {
      const g = (globalThis as unknown as {window: Record<string, unknown>})
        .window;
      g.chasmHistory = history;
      const histories =
        (g.chasmHistories as Record<string, History> | undefined) || {};
      if (sanitizedMachine.name) {
        histories[sanitizedMachine.name] = history;
      }
      g.chasmHistories = histories;
    }

    if (this.onTerminate) {
      this.onTerminate(history);
    }

    return history;
  }
}
