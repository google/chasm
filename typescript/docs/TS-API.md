# Chasm TypeScript library API reference

The **Chasm TypeScript library** (`@google/chasm`) is a zero-dependency
TypeScript implementation of the
[Chasm Finite State Machine (FSM) specification](../../spec/chasm_specification.md).
It runs in both Node.js (v20+) and modern web browsers (including direct device
access via the Web Serial API).

## Architecture overview

Chasm decouples execution logic from stream I/O through three layers:

```text
+-------------------------------------------------------------------+
|                        Application layer                          |
|                 (UI console / CLI orchestrator)                   |
+-------------------------------------------------------------------+
                                  |
                                  v
+-------------------------------------------------------------------+
|                       Chasm FSM engine                            |
|  - Static validation       - Priority signal interrupts           |
|  - State transition loop   - Built-in Mustache & variable pool    |
+-------------------------------------------------------------------+
             |                                    ^
             v                                    |
+--------------------------+        +-------------------------------+
|   Sliding input buffer   |        |      Transport interface      |
|  (Stream accumulation)   |        |  (WebSerial / Mock / Custom)  |
+--------------------------+        +-------------------------------+
```

* **`Transport`** (`src/transport.ts`): Bidirectional stream abstraction
  (`write`, `onData`, `onError`, `onClose`, `close`).
* **`Buffer`** (`src/buffer.ts`): Sliding-window string buffer for regex
  matching across chunked stream deliveries.
* **`Clock`** (`src/clock.ts`): Injectable time and timer interface
  (`SystemClock` for production, `FakeClock` for deterministic virtual-time
  tests).
* **`Engine`** (`src/engine.ts`): Validates and executes `Machine` definitions,
  renders Mustache templates (`src/template.ts`), redacts secrets, and records
  structured execution histories.

## Installation and build

Requirements: Node.js v20+ and TypeScript v5.8+.

```bash
cd typescript
npm install
npm run build      # Compiles src/ to dist/
npm run typecheck  # Typechecks src/, tests/, and examples/web/
npm test           # Runs unit tests and the spec conformance suite
```

## Domain model schemas (`src/types.ts`)

### Enum union types

* **`CaseMode`**: `'C_ANY'` (default; evaluates all non-signal cases in order,
  first match wins) or `'C_SEQUENCE'` (enforces strict sequential matching of
  non-signal cases).
* **`Signal`**: `'S_UNKNOWN' | 'S_EOF' | 'S_TIMEOUT' | 'S_CANCEL' | 'S_ERROR' | 'S_GLOBAL_TIMEOUT' | 'S_MAX_ATTEMPTS'`.
* **`Result`**: `'R_UNKNOWN' | 'R_SUCCESS' | 'R_FAILURE' | 'R_TIMEOUT' | 'R_LOOPING' | 'R_CANCELLED'`.
* **`RestartStrategy`**: `'RS_UNKNOWN' | 'RS_CANCEL' | 'RS_RESUME' | 'RS_RESTART'`.

### Core interfaces

* **`Machine`**: `{name, description?, version?, parameters?, state?}`
* **`Parameters`**: `{start_state?, default_timeout_ms?, global_timeout_ms?, restart_strategy?, resume_state?, variable?}`
  * Defaults (spec section 3.2): `start_state = 'Start'`,
    `default_timeout_ms = 10000`, `global_timeout_ms = 300000`.
* **`Variable`**: `{name, value?, secret?}`
* **`State`**: `{name, pre_sleep_ms?, send_first?, timeout_ms?, mode?, case?, max_attempts?}`
* **`Case`**: `{label?, regexp?, signal?, signal_reason?, match_var?, pre_sleep_ms?, send?, post_sleep_ms?, set_timeout_ms?, set_variable?, set_resume_state?, flush?, log_message?, result?, result_message?, goto?}`
* **`History`**: `{machine, start_time_ms, end_time_ms, event, buffer}` — all
  secret variable values are replaced with `<secret_redacted>`.

## Execution engine (`src/engine.ts`)

```typescript
const engine = new Engine(machine, transport, options);
```

### `EngineOptions`

* `clock?: Clock`: Custom clock implementation. Defaults to `SystemClock`. Pass
  `new FakeClock()` in tests to advance timers deterministically.
* `variables?: Record<string, string>`: Initial variable value overrides. Every
  key must be declared in `machine.parameters.variable`.
* `functions?: Record<string, () => TemplateLambda>`: Custom Mustache lambda
  functions exposed under `F`.

### Methods

* `validate(): void`: Runs static validation (spec section 8.2) and throws
  `ValidationError` (with `.problems: string[]`) if any rule is violated.
* `run(): Promise<History>`: Validates, builds implicit signal handlers, runs
  the machine until `End`, and returns the sanitized `History`.
* `injectSignal(signal: Signal, reason?: string): void`: Injects an asynchronous
  lifecycle signal into the active execution loop.
* `cancel(reason?: string): void`: Convenience wrapper for
  `injectSignal('S_CANCEL', reason)`.
* `getVariables(): Record<string, Variable>`: Returns the current runtime
  variable map.
* `getResult(): {result: Result; resultMessage: string}`: Returns the execution
  result and message.
* `getStatePath(): string[]`: Returns the sequence of states entered during the
  run (excluding implicit `End`).

### Event callbacks

* `onStateChange?: (stateName: string) => void`
* `onCaseMatch?: (caseLabel: string, matchedStr: string) => void`
* `onLog?: (msg: string) => void` (secrets redacted)
* `onBufferUpdate?: (bufferContent: string) => void` (secrets redacted)
* `onTerminate?: (history: History) => void`

## Mustache templating (`src/template.ts`)

Chasm includes a zero-dependency Mustache renderer matching the Go and Python
engines (spec section 5):

* `{{{V.name.Value}}}` and `{{&V.name.Value}}` insert values verbatim (use
  triple braces for CLI commands, passwords, and regexps).
* `{{V.name.Value}}` HTML-escapes `&`, `'`, `<`, `>`, `"`, and `\0`.
* Built-in context keys: `V`, `CurrentState`, `SignalReason`, `BufferState`,
  `BufferBefore`, `StateAttempts`, and `F` (`F.Upper`, `F.Lower`, plus any
  custom `EngineOptions.functions`).
* Partials (`{{>name}}`) are rejected with `TemplateError`.

## Transport abstraction (`src/transport.ts`)

Implement the `Transport` interface to connect Chasm to any bidirectional byte
or text stream (WebSocket, Node `child_process`, SSH, serial port, etc.):

```typescript
export interface Transport {
  write(data: string): Promise<void>;
  onData(callback: (data: string) => void): void;
  onError(callback: (err: Error) => void): void;
  onClose(callback: () => void): void;
  close(): Promise<void>;
}
```

Built-in transports:

* **`MockTransport`**: Scripted responder for unit tests and demos.
* **`WebSerialTransport`**: Browser Web Serial API driver for Chrome and Edge.
