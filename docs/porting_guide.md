# Porting Chasm execution engines

This guide provides architectural specifications and compliance standards for
developers porting the Chasm finite state machine (FSM) engine to new
programming languages (such as Rust, C++, or Java).

This repository contains two engines, which are useful references:

* The Go engine (`go/`), the reference implementation.
* The Python engine (`python/`). Its engine core does no I/O and reads no
  clock: it is fed data and the time, and returns the data to send and its
  next deadline. This makes conformance testing deterministic, as each step's
  effects are complete when the call returns.

---

## 1. Core engine architecture

A compliant Chasm execution engine decouples automation logic from transport
byte streams. The engine architecture consists of four primary components:

```mermaid
graph TD
    TransportInput[Transport Read Stream] --> Buffer[Sliding Window Buffer]
    Buffer --> CoreEngine[Core Engine Loop]
    MachineDef[Machine Schema] --> CoreEngine
    CoreEngine --> TransportOutput[Transport Write Stream]
    CoreEngine --> AuditLog[History Audit Log]
```

1. **Sliding Window Buffer:** Manages incoming bytes, supporting lookahead
   peeking, line slicing, and unread window retention.
2. **Runtime Memory Map (`Runtime.V`):** Tracks pre-declared runtime variables,
   values, and secret metadata.
3. **Core Processing Loop:** Evaluates active state cases against the sliding
   buffer, manages delay timers, executes actions, and handles state transitions.
4. **History Audit Logger:** Emits structured history trace events with secret
   redaction.

---

## 2. Sliding window buffer specification

The input buffer must handle streams from slow or erratic transport sources
(e.g., serial lines, SSH channels, or PTYs).

### Key requirements

* **Locking and Concurrent Access:** Safe for simultaneous writes from transport
  reading goroutines/threads and reads from the FSM engine thread.
* **Peek Operations:** The `Peek()` method returns buffered bytes without
  advancing the read position, allowing regular expressions to evaluate partial text.
* **Flush Window Management:** When a case matches a pattern, `Flush(n)` advances
  the buffer read position by $n$ bytes, discarding consumed data.
* **Full flush:** A case with `flush: true` must also discard data that is still
  in flight from the transport (received but not yet committed to the buffer),
  so it cannot be matched by the next state.
* **End of stream:** Once the transport reports EOF or an error, the engine must
  still notice it in states whose cases only match data (regexps), and raise
  `S_EOF` or `S_ERROR` without waiting for a timeout.

---

## 3. State evaluation lifecycle

The processing loop evaluates the active state according to the following
algorithm:

```mermaid
flowchart TD
    Start([Enter State]) --> InitSend{Has send_first?}
    InitSend -- Yes --> DoSend[Render & Transmit send_first] --> Loop
    InitSend -- No --> Loop[Fetch Stream Chunk]
    Loop --> CheckSignals{Signal Present?}
    CheckSignals -- S_EOF / S_ERROR --> ExecSignalCase[Execute Matching Signal Case]
    CheckSignals -- Timeout Expired --> ExecTimeoutCase[Execute S_TIMEOUT Case]
    CheckSignals -- No Signal --> EvalCases[Evaluate Cases]
    EvalCases -- Regexp Match --> ExecActions[Execute Case Actions & SetVariables]
    ExecActions --> Rebuild[Rebuild State Case Regexes]
    Rebuild --> CheckGoto{Has goto?}
    CheckGoto -- goto End --> Terminate([Emit MachineEnd])
    CheckGoto -- goto TargetState --> Start
    EvalCases -- No Match --> Loop
```

### Case evaluation modes

1. **`C_ANY` Mode (Default):**
   * Evaluate the cases in order against the whole buffer. The first case that
     matches is followed, regardless of where in the buffer its match occurs.
   * Put specific cases (such as error banners) before generic ones (such as
     prompts).

2. **`C_SEQUENCE` Mode:**
   * Evaluate cases sequentially in strict index order.
   * Case $i+1$ is only evaluated after Case $i$ successfully matches.

---

## 4. Variable mutation and dynamic template rebuilding

When a case match executes a `set_variable` action or matches a named regex
capture group:

1. Update the corresponding variable in `Runtime.V`.
2. **Dynamic Case Rebuilding:** Re-render and re-compile all `Mstring` regular
   expression templates in the active state to ensure subsequent cases evaluate
   up-to-date variable values.

---

## 5. History audit trace and secret sanitization

Engines **must** sanitize sensitive data in audit logs and traces:

* Any variable marked as `secret: true` in `Parameters.variable` must be
  redacted in emitted `History` events.
* Redact using the variables' **runtime** values, not only their declared
  initial values. Secrets are commonly supplied at run time, or harvested by
  named capture groups.
* Rendered `send` strings and variable values must replace secret substrings
  with `<secret_redacted>` (or the configured redaction placeholder).

---

## 6. Time and cancellation

* **Time:** Read all time (timestamps, timeouts, sleeps, buffer aggregation)
  through an injectable clock. The conformance suite runs engines against a
  virtual clock, so an engine must support one to demonstrate conformance.
* **Cancellation:** An external cancellation request (in Go, cancelling the
  context passed to `Start`) must raise `S_CANCEL`. Unless a case handles it,
  the implicit handler ends the machine with `R_CANCELLED`.

---

## 7. Conformance verification

The conformance suite in `spec/conformance` is the definition of correct engine
behaviour. Every engine in this repository must run it.

### 7.1 The suite

* **Schema:** `spec/conformance/proto/chasm/conformance/v1/conformance.proto`.
* **Cases:** one textproto file per case under `spec/conformance/cases`, named
  `<category>/<case>`. Each case contains a machine, optional input variables,
  a scripted interaction with the device and a virtual clock, and an
  expectation. The expectation is either that validation rejects the machine,
  or that the machine runs to `End` with a given result, result message, states
  entered, final variables and redacted secrets.
* **Observable behaviour only:** cases never assert timestamps, buffer
  snapshots or exact history events, so engines may differ in internals.

### 7.2 Writing a runner

A runner executes each case against your engine:

1. Load the machine from the case. If the case expects rejection, assert that
   validation fails, and stop.
2. Apply the input variables, then start the machine against an in-memory
   device (a pair of pipes) and a virtual clock.
3. Perform each step in order:
   * `device_send`: write the data to the machine. Do this asynchronously, as
     the engine may not read it immediately.
   * `expect_written`: wait until the machine has written exactly this data
     since the previous `expect_written`.
   * `advance_ms`: advance the virtual clock through each due timer in turn,
     letting the engine settle after each.
   * `device_close`: close the device stream (EOF).
   * `cancel`: request external cancellation.
4. After each step, wait until the engine has **settled**: no writes, history
   events or clock changes for a short period.
5. Wait for the machine to end, then compare the result against the
   expectation.

The Go runner (`go/conformance/runner.go`) is the reference implementation.
The Python runner (`python/src/chasm/conformance/runner.py`) shows a runner for
an engine driven with virtual time, which needs no settling. The TypeScript
runner (`typescript/tests/conformance/runner.ts`) shows an async runner using
an injectable virtual clock (`FakeClock`) and a zero-dependency textproto
parser.

### 7.3 Known failures

Keep a `known_failures.txtpb` (a `KnownFailures` message) beside your runner,
listing the cases your engine does not yet pass, each with a reason. Report a
listed case that passes as a failure, so the list stays current.

### 7.4 Engine-specific tests

The suite does not replace an engine's unit tests. The dual engine harness in
Section 8.1 of the specification is a useful pattern for testing individual
machines against emulated devices.
