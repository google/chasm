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

// Chasm Domain Model Type Definitions

/** Mode for matching cases inside a state: C_ANY matches any case, C_SEQUENCE enforces ordered matches. */
export type CaseMode = 'C_ANY' | 'C_SEQUENCE';

/** Lifecycle signals that can be injected or matched inside states. */
export type Signal =
  | 'S_UNKNOWN'
  | 'S_EOF'
  | 'S_TIMEOUT'
  | 'S_CANCEL'
  | 'S_ERROR'
  | 'S_GLOBAL_TIMEOUT'
  | 'S_MAX_ATTEMPTS';

/** Execution result statuses of the FSM run. */
export type Result =
  | 'R_UNKNOWN'
  | 'R_SUCCESS'
  | 'R_FAILURE'
  | 'R_TIMEOUT'
  | 'R_LOOPING'
  | 'R_CANCELLED';

/** Strategy for a machine whose execution has been interrupted. */
export type RestartStrategy =
  | 'RS_UNKNOWN'
  | 'RS_CANCEL'
  | 'RS_RESUME'
  | 'RS_RESTART';

/** Represents a state machine variable declaration. */
export interface Variable {
  name: string;
  value?: string;
  secret?: boolean;
}

/** Defines a case trigger matcher, associated actions, and state transitions. */
export interface Case {
  label?: string;
  // Matchers (One-of)
  regexp?: string; // Mstring
  signal?: Signal;
  signal_reason?: string;
  match_var?: string;

  // Actions
  pre_sleep_ms?: number;
  send?: string; // Mstring
  post_sleep_ms?: number;
  set_timeout_ms?: number;
  set_variable?: Variable[];
  set_resume_state?: string;
  flush?: boolean;
  log_message?: string; // Mstring

  // Transitions
  result?: Result;
  result_message?: string; // Mstring
  goto?: string;
}

/** Defines a single state containing match cases and initial entry actions. */
export interface State {
  name: string;
  pre_sleep_ms?: number;
  send_first?: string; // Mstring
  timeout_ms?: number;
  mode?: CaseMode;
  case?: Case[];
  max_attempts?: number;
}

/** Global execution parameters and initial variable definitions for the FSM. */
export interface Parameters {
  start_state?: string;
  default_timeout_ms?: number;
  global_timeout_ms?: number;
  restart_strategy?: RestartStrategy;
  resume_state?: string;
  variable?: Variable[];
}

/** State Machine schema declaration. */
export interface Machine {
  name: string;
  description?: string;
  version?: string;
  parameters?: Parameters;
  state?: State[];
}

// History & Auditing

/** Type names for execution events recorded in the history audit log. */
export type EventType =
  | 'MachineStart'
  | 'StateChange'
  | 'CaseMatch'
  | 'MachineEnd';

/** Event details payload containing contextual state and matched variables metadata. */
export interface EventDetails {
  // StateChange
  state_name?: string;
  sent?: string;

  // CaseMatch
  case_label?: string;
  matched_string?: string;
  changed_variable?: Variable[];
  sequence_number?: number;
  // sent is also here

  // MachineEnd
  result?: Result;
  result_message?: string;
}

/** Structured event entry in the FSM execution log history. */
export interface Event {
  timestamp_ms: number;
  log_message?: string;
  buffer: string; // Sanitized snapshot
  type: EventType;
  details?: EventDetails;
}

/** Audit log history recorded for the state machine execution. */
export interface History {
  machine: Machine;
  start_time_ms: number;
  end_time_ms: number;
  event: Event[];
  buffer: string; // Sanitized full buffer
}

/** A Mustache lambda function exposed under `F` in the runtime context. */
export type TemplateLambda = (
  text: string,
  render: (template: string) => string,
) => string;

/** Execution context supplied to Mustache template rendering (spec section 5.1). */
export interface RuntimeContext {
  BufferState: string;
  BufferBefore: string;
  CurrentState: string;
  SignalReason: string;
  StateAttempts: number;
  V: {[key: string]: {Value: string; Secret: boolean; Name: string}};
  F: {
    [key: string]: () => TemplateLambda;
  };
}
