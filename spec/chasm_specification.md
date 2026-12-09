# The Chasm specification {#title}

**Version:** 1.0-Draft \
**Status:** Open Standard Reference Specification

[TOC]

--------------------------------------------------------------------------------

## 1. Introduction and design philosophy {#introduction}

The **CLI Host Automation State Machine (Chasm)** is a definitive open reference
specification for describing, executing, and auditing interactions with
text-based command-line interfaces (CLIs), protocols, and human-interactive
consoles.

Historically, automating network elements and interactive shells has relied on
tightly coupled, script-heavy solutions, such as custom `Expect` scripts or
deeply embedded programmatic parsers. These approaches suffer from severe
maintainability issues, brittle logic, lack of cross-language portability, and
poor debuggability.

### The Chasm philosophy {#philosophy}

*   **Declarative and transport-agnostic:** Automation logic is decoupled
    entirely from the underlying transport mechanism, such as SSH, Serial TTY,
    Telnet, or internal RPCs. The execution engine merely consumes from an input
    stream and produces to an output stream.
*   **Language and interchange independent:** State machines are represented
    through an abstract domain model that you can natively serialize into JSON,
    YAML, Protocol Buffers, XML, or any other structured format.
*   **Universal readability:** Automation specifications must be accessible to
    domain experts and network operators without requiring proficiency in the
    engine's underlying implementation language.
*   **Deterministic and highly traceable:** Every execution produces a precise,
    verifiable history trace tracking state progressions, timing delays,
    variable mutations, and raw bidirectional I/O buffers.

--------------------------------------------------------------------------------

## 2. Conceptual architecture {#architecture}

A Chasm implementation is divided into three functional planes:

```mermaid
graph LR
    subgraph Authoring Plane
        MachineDef[JSON / YAML / XML Machine Definition]
    end

    subgraph Execution Engine Plane
        Engine[Chasm Core Execution Engine]
        Buffer[Sliding Window Input Buffer]
        Engine <--> Buffer
    end

    subgraph Transport Plane
        Transport[Transport Layer<br>SSH / Telnet / Serial]
    end

    MachineDef -->|Parsed Schema| Engine
    Engine -->|Transmitted Bytes| Transport
    Transport -->|Received Bytes| Buffer
    Engine -->|Emits History/Events| Audit[History Audit Log]
```

*   **Authoring plane:** The concrete serialization of the Machine definition
    that you author.
*   **Transport plane:** The external wrapper providing bidirectional byte
    streams (`Input` and `Output`) to the engine.
*   **Execution engine plane:** The processing loop that parses and validates
    the configuration, evaluates text input from the transport plane, triggers
    state transitions and other actions, and writes to the transport plane.

### 2.1 Core execution concept {#execution-concept}

At its core, a Chasm Machine behaves as a declarative, transport-agnostic finite
state machine (FSM). A compliant engine executes the FSM against a target host,
for example, a network element, terminal shell, or remote console. The engine
maintains an active execution lifecycle that starts in a configured initial
state, transmits configured text blocks, and evaluates streaming output
responses against matching criteria to decide variable updates and subsequent
state transitions.

As the engine processes the stream, it maintains an internal runtime memory map
to harvest data dynamically. The machine transitions from state to state,
executing configured actions and delay timers along the way, until it eventually
transitions into a terminal state. This lifecycle provides a structured, highly
predictable framework for automating complex, interactive CLI sessions without
hardcoding logic into the execution framework itself.

--------------------------------------------------------------------------------

## 3. Abstract domain model {#domain-model}

This section defines the fundamental entities of a Chasm Machine. These abstract
definitions serve as the language-agnostic blueprint for defining configuration
formats in any serialization markup.

### 3.0 Base type definitions {#base-types}

To simplify the domain model, we define the following custom primitive type:

*   **`Mstring`:** A UTF-8 string that the engine dynamically evaluates as a
    **Mustache** template at runtime against the active `Runtime` context (see
    Section 5). Any variable referenced within an `Mstring` must be pre-declared
    in the parameters (see Section 8.2.2).

### 3.1 `Machine` (root entity) {#machine-entity}

The top-level operational container representing a complete workflow.

| Field         | Type            | Description         | Required / Default |
| :------------ | :-------------- | :------------------ | :----------------- |
| `name`        | String          | A unique identifier | **Required**       |
:               :                 : for the Machine.    :                    :
| `description` | String          | Human-readable      | Optional (`""`)    |
:               :                 : documentation       :                    :
:               :                 : summarizing the     :                    :
:               :                 : Machine's intent.   :                    :
| `version`     | String          | Semantic version or | Optional (`""`)    |
:               :                 : revision tracking   :                    :
:               :                 : string.             :                    :
| `parameters`  | `Parameters`    | Global runtime      | Optional (Engine   |
:               :                 : configurations and  : defaults)          :
:               :                 : mandatory variable  :                    :
:               :                 : declarations.       :                    :
| `state`       | List of `State` | The collection of   | **Required** (At   |
:               :                 : states comprising   : least one)         :
:               :                 : the Machine's       :                    :
:               :                 : logic.              :                    :
| `runtime`     | `Runtime`       | The current or      | Optional (Set by   |
:               :                 : final runtime state : the engine)        :
:               :                 : of the Machine. See :                    :
:               :                 : Section 6.2.2.      :                    :

--------------------------------------------------------------------------------

### 3.2 `Parameters` {#parameters-entity}

Defines runtime execution boundaries and global memory allocations.

| Field                | Type       | Description        | Required / Default  |
| :------------------- | :--------- | :----------------- | :------------------ |
| `start_state`        | String     | Name of the        | Optional            |
:                      :            : initial state to   : (`"Start"`)         :
:                      :            : begin execution.   :                     :
:                      :            : If omitted, the    :                     :
:                      :            : engine defaults to :                     :
:                      :            : a state named      :                     :
:                      :            : `Start`.           :                     :
| `default_timeout_ms` | Integer    | The default        | Optional (`10000` / |
:                      :            : residency timeout  : 10s)                :
:                      :            : applied to all     :                     :
:                      :            : states.            :                     :
| `global_timeout_ms`  | Integer    | The absolute       | Optional (`300000`  |
:                      :            : maximum            : / 5m)               :
:                      :            : operational        :                     :
:                      :            : lifetime of the    :                     :
:                      :            : entire machine.    :                     :
| `variable`           | List of    | The definitive,    | Optional (`[]`)     |
:                      : `Variable` : pre-declared set   :                     :
:                      :            : of global          :                     :
:                      :            : key-value slots.   :                     :

--------------------------------------------------------------------------------

### 3.3 `Variable` {#variable-entity}

Represents a formal memory slot used for template expansion, variable matching,
or dynamic regex data harvesting.

> [!IMPORTANT] **Mandatory Pre-Declaration Rule:** Every variable referenced
> within the Machine (for example, read in a template or written to through
> setters or regex capture groups) **must** be formally pre-declared in the
> variables map.

| Field    | Type    | Description                        | Required /   |
:          :         :                                    : Default      :
| :------- | :------ | :--------------------------------- | :----------- |
| `name`   | String  | The unique alphanumeric identifier | **Required** |
:          :         : referencing this slot.             :              :
| `value`  | String  | The literal or initial runtime     | Optional     |
:          :         : value of the variable.             : (`""`)       :
| `secret` | Boolean | If `true`, the engine **must**     | Optional     |
:          :         : redact this literal value from all : (`false`)    :
:          :         : logs, traces, and historical       :              :
:          :         : snapshots according to the         :              :
:          :         : [Section 6.1 Sanitization          :              :
:          :         : Protocol](#sanitization-protocol). :              :

--------------------------------------------------------------------------------

### 3.4 `State` {#state-entity}

A discrete operational node within the Machine representing a stable execution
condition. The engine typically awaits new inbound stream data or lifecycle
signals while in a state.

| Field          | Type           | Description      | Required / Default     |
| :------------- | :------------- | :--------------- | :--------------------- |
| `name`         | String         | Unique ASCII     | **Required**           |
:                :                : alphanumeric     :                        :
:                :                : identifier for   :                        :
:                :                : the state.       :                        :
| `pre_sleep_ms` | Integer        | A pause duration | Optional (`0`)         |
:                :                : executed upon    :                        :
:                :                : entering the     :                        :
:                :                : state, *prior*   :                        :
:                :                : to evaluating    :                        :
:                :                : any cases.       :                        :
| `send_first`   | `Mstring`      | A string         | Optional (`""`)        |
:                :                : transmitted upon :                        :
:                :                : state entry (but :                        :
:                :                : after any        :                        :
:                :                : initial          :                        :
:                :                : `pre_sleep_ms`   :                        :
:                :                : delay).          :                        :
| `timeout_ms`   | Integer        | State-specific   | Optional               |
:                :                : timeout          : (`default_timeout_ms`) :
:                :                : override. If no  :                        :
:                :                : case matches     :                        :
:                :                : within this      :                        :
:                :                : time, triggers   :                        :
:                :                : an internal      :                        :
:                :                : `TIMEOUT`        :                        :
:                :                : signal. The      :                        :
:                :                : timer restarts   :                        :
:                :                : on each case     :                        :
:                :                : match (see       :                        :
:                :                : Section 4.1).    :                        :
| `mode`         | `CaseMode`     | Dictates how the | Optional (`C_ANY`)     |
:                :                : engine evaluates :                        :
:                :                : the collection   :                        :
:                :                : of `Cases`.      :                        :
| `max_attempts` | Integer        | The maximum      | Optional (`0` / no     |
:                :                : number of        : limit)                 :
:                :                : consecutive case :                        :
:                :                : matches allowed  :                        :
:                :                : within this      :                        :
:                :                : state without    :                        :
:                :                : executing a      :                        :
:                :                : `goto`           :                        :
:                :                : transition.      :                        :
:                :                : Exceeding this   :                        :
:                :                : limit triggers   :                        :
:                :                : the              :                        :
:                :                : `S_MAX_ATTEMPTS` :                        :
:                :                : signal to        :                        :
:                :                : prevent infinite :                        :
:                :                : loops.           :                        :
| `case`         | List of `Case` | The match        | **Required**           |
:                :                : criteria and     :                        :
:                :                : actions          :                        :
:                :                : evaluated        :                        :
:                :                : against inbound  :                        :
:                :                : signals or data. :                        :

#### `CaseMode` enumeration {#case-mode-enum}

*   **`C_ANY`:** The engine evaluates all cases on every cycle. The first
    successfully matched case is followed.
*   **`C_SEQUENCE`:** The engine processes cases step-by-step. It waits for the
    active case to match successfully, runs its actions, and only then advances
    to watching the next case in sequence on future cycles. *Note:* This
    step-by-step sequencing only applies to data-matching cases (`regexp` and
    `match_var`). Signal-matching cases are evaluated as priority interrupts on
    every cycle, regardless of the active sequence pointer.

--------------------------------------------------------------------------------

### 3.5 `Case` {#case-entity}

A matching conditional and its associated operational actions.

| Field            | Type       | Description          | Required / Default |
| :--------------- | :--------- | :------------------- | :----------------- |
| `label`          | String     | Optional diagnostic  | Optional (`""`)    |
:                  :            : label for audit logs :                    :
:                  :            : and tracing.         :                    :
| **Matchers**     |            |                      |                    |
| `regexp`         | `Mstring`  | A regular expression | Optional (One-of)  |
:                  :            : evaluated against    :                    :
:                  :            : the active sliding   :                    :
:                  :            : window input buffer. :                    :
| `signal`         | `Signal`   | Matches an           | Optional (One-of)  |
:                  :            : operational          :                    :
:                  :            : lifecycle event      :                    :
:                  :            : triggered by the     :                    :
:                  :            : engine or external   :                    :
:                  :            : systems.             :                    :
| `match_var`      | String     | A pre-declared       | Optional           |
:                  :            : variable name whose  :                    :
:                  :            : runtime value is     :                    :
:                  :            : evaluated against    :                    :
:                  :            : the `regexp` field   :                    :
:                  :            : instead of the I/O   :                    :
:                  :            : buffer.              :                    :
| **Actions**      |            |                      |                    |
| `pre_sleep_ms`   | Integer    | Delay executed upon  | Optional (`0`)     |
:                  :            : successfully         :                    :
:                  :            : matching, *before*   :                    :
:                  :            : transmitting data.   :                    :
| `send`           | `Mstring`  | A string transmitted | Optional (`""`)    |
:                  :            : to the target        :                    :
:                  :            : device.              :                    :
| `post_sleep_ms`  | Integer    | Delay executed       | Optional (`0`)     |
:                  :            : *after* data         :                    :
:                  :            : transmission, before :                    :
:                  :            : completing           :                    :
:                  :            : evaluation.          :                    :
| `set_timeout_ms` | Integer    | Dynamically updates  | Optional           |
:                  :            : the active state's   :                    :
:                  :            : `timeout_ms` to the  :                    :
:                  :            : provided value for   :                    :
:                  :            : the duration of the  :                    :
:                  :            : current residency.   :                    :
:                  :            : If the state is      :                    :
:                  :            : re-entered later via :                    :
:                  :            : a transition, the    :                    :
:                  :            : timeout resets to    :                    :
:                  :            : its statically       :                    :
:                  :            : configured value.    :                    :
| `set_variable`   | List of    | Explicit static      | Optional (`[]`)    |
:                  : `Variable` : overwrites to        :                    :
:                  :            : pre-declared         :                    :
:                  :            : variable memory      :                    :
:                  :            : slots. Modifying     :                    :
:                  :            : variables via        :                    :
:                  :            : `set_variable`       :                    :
:                  :            : immediately rebuilds :                    :
:                  :            : any templated        :                    :
:                  :            : regular expressions  :                    :
:                  :            : in subsequent cases  :                    :
:                  :            : within the active    :                    :
:                  :            : state.               :                    :
| `flush`          | Boolean    | If `true`, the       | Optional (`false`) |
:                  :            : engine **must**      :                    :
:                  :            : discard all          :                    :
:                  :            : accumulated          :                    :
:                  :            : unmatched data in    :                    :
:                  :            : the active input     :                    :
:                  :            : buffer.              :                    :
| `log_message`    | `Mstring`  | Custom operator      | Optional (`""`)    |
:                  :            : annotation recorded  :                    :
:                  :            : into the execution   :                    :
:                  :            : trace.               :                    :
| **Transitions &  |            |                      |                    |
: Status**         :            :                      :                    :
| `result`         | `Result`   | Updates the          | Optional           |
:                  :            : operational status   : (`R_UNKNOWN`)      :
:                  :            : of the active        :                    :
:                  :            : machine execution.   :                    :
| `result_message` | `Mstring`  | Associated           | Optional (`""`)    |
:                  :            : explanation for the  :                    :
:                  :            : active result value. :                    :
| `goto`           | String     | The exact name of    | Optional (Stays in |
:                  :            : the destination      : current state)     :
:                  :            : `State` to           :                    :
:                  :            : transition to.       :                    :

--------------------------------------------------------------------------------

### 3.6 `Signal` enumeration {#signal-enum}

A `Signal` represents an asynchronous operational lifecycle event or error
condition triggered by the execution engine or an external system. A `Case` can
define a `Signal` match criterion to handle these interrupts dynamically.

> [!NOTE] **Implicit Default Handlers:** To ensure execution safety, every state
> in a Chasm FSM (except the terminal state `End`) is automatically compiled
> with implicit default handlers for all of these signal types. If you do not
> write an explicit matching case for a signal, the engine will execute its
> default handler, which transitions to the `End` state with an appropriate
> failure or timeout status. For detailed default handler definitions, see
> [Section 4.4 (Implicit default signal cases)](#default-signal-cases).

| Value              | Description                | Trigger Condition          |
| :----------------- | :------------------------- | :------------------------- |
| `S_UNKNOWN`        | Reserved default value.    | Unused; represents an      |
:                    :                            : uninitialized or invalid   :
:                    :                            : signal condition.          :
| `S_EOF`            | End-of-file condition on   | Triggered when the         |
:                    : the I/O transport channel. : underlying bidirectional   :
:                    :                            : stream terminates or       :
:                    :                            : closes.                    :
| `S_CANCEL`         | External cancellation      | Triggered when an operator |
:                    : request.                   : or orchestrator explicitly :
:                    :                            : requests execution abort.  :
| `S_TIMEOUT`        | State timeout.             | Triggered when no case     |
:                    :                            : matches within the         :
:                    :                            : effective `timeout_ms`.    :
:                    :                            : The timer restarts on each :
:                    :                            : case match.                :
| `S_ERROR`          | Runtime processing error.  | Triggered when the engine  |
:                    :                            : encounters an execution    :
:                    :                            : fault, for example, a      :
:                    :                            : templating error or a bad  :
:                    :                            : variable mutation.         :
| `S_GLOBAL_TIMEOUT` | Global execution timeout.  | Triggered when the total   |
:                    :                            : execution lifetime of the  :
:                    :                            : machine exceeds the global :
:                    :                            : `global_timeout_ms` limit. :
| `S_MAX_ATTEMPTS`   | State consecutive match    | Triggered when the number  |
:                    : limit exceeded.            : of consecutive case        :
:                    :                            : matches in the active      :
:                    :                            : state without a `goto`     :
:                    :                            : transition reaches the     :
:                    :                            : state's `max_attempts`     :
:                    :                            : limit.                     :

--------------------------------------------------------------------------------

### 3.7 `Result` enumeration {#result-enum}

The `Result` enumeration represents the operational outcome status of the
Machine execution. You set this value using a `Case` action.

| Value         | Description             | Semantic Meaning                   |
| :------------ | :---------------------- | :--------------------------------- |
| `R_UNKNOWN`   | Reserved default value. | Unused; represents an              |
:               :                         : uninitialized execution status.    :
| `R_SUCCESS`   | Successful execution.   | The machine completed its          |
:               :                         : objectives successfully.           :
| `R_FAILURE`   | Execution failure.      | The machine encountered a logical  |
:               :                         : failure or incorrect terminal      :
:               :                         : condition.                         :
| `R_TIMEOUT`   | Execution timeout.      | The machine timed out waiting for  |
:               :                         : a matching condition or exceeded   :
:               :                         : residency limits.                  :
| `R_LOOPING`   | Infinite loop detected. | The engine aborted execution due   |
:               :                         : to detecting a non-advancing state :
:               :                         : loop.                              :
| `R_CANCELLED` | Aborted execution.      | The execution was explicitly       |
:               :                         : cancelled by an external operator  :
:               :                         : or signal.                         :

--------------------------------------------------------------------------------

## 4. Engine operational semantics {#engine-semantics}

This section defines how a compliant Chasm execution engine must orchestrate
execution.

### 4.1 Engine execution lifecycle {#execution-lifecycle}

The operational lifecycle of a Chasm Machine execution follows these core
phases:

1.  **Initialization and validation:**

    *   The engine loads and parses the Machine definition.
    *   The engine performs static configuration consistency checks, such as
        variable pre-declarations and state connectivity (see Section 8.2). If
        validation fails, the engine aborts execution.
    *   The engine initializes global variables in the active runtime memory
        map.

2.  **Initial state:**

    *   Execution begins in the state defined by the `start_state` parameter.
        If you omit the `start_state` parameter, the engine defaults to a
        state named `Start`.

3.  **Active state lifecycle:**

    *   Upon entering any state, the engine executes the state's `pre_sleep_ms`
        delay, if configured, and then renders and transmits the `send_first`
        template, if configured.
    *   **Attempts Initialisation:** The engine resets the `state_attempts`
        counter to `0` in the active runtime context (since entering any state
        is the result of a `goto` transition or the initial start sequence).
    *   **State timer:** The engine starts the state timer using the state's
        effective `timeout_ms`. The timer restarts **only when a `Case`
        matches**, including a `Case` without a `goto`. Unmatched input, or
        any other signal that matches no `Case`, does not restart the timer.
        The state timer is therefore a limit on the time between case
        matches, not an inactivity timeout: a device that keeps sending
        output that matches no `Case` still triggers `S_TIMEOUT`. If the timer
        expires, the engine injects the `S_TIMEOUT` signal.
    *   The engine then enters the **Stream / Signal Await Loop**. It waits for
        incoming bytes on the transport plane or lifecycle signals, such as
        timeout or connection EOF.
    *   When data or signals arrive, the engine evaluates the defined `Cases` in
        order of precedence (see Section 4.2).

4.  **Case execution, attempts counting, and transitions:**

    *   If a `Case` matches:
        *   The engine truncates matched data from the input sliding window
            buffer (removing all bytes up to and including the exact end of the
            substring matched by the regex).
        *   The engine extracts variables from named regex capture groups,
            updating active runtime memory (see Section 4.3).
        *   The engine executes Case actions: evaluates delays (`pre_sleep_ms`
            and `post_sleep_ms`), transmits rendering templates (`send`),
            updates variables (`set_variable`), and sets execution results
            (`result`).
        *   **Attempts Increment**: The engine increments the `state_attempts`
            counter by `1` in the active runtime context.
        *   **Timer Restart**: The engine restarts the state timer, using the
            timeout set by `set_timeout_ms` if the matched `Case` (or an
            earlier one in the same state residency) defined it.
        *   **Loop Limit Detection**: If the active state has configured
            `max_attempts > 0` and `state_attempts >= max_attempts`, the engine
            immediately injects the `S_MAX_ATTEMPTS` signal to interrupt the
            execution loop and prevent a stuck machine.
        *   **Transition and Reset**: The engine evaluates the `goto` field.
            *   If `goto` is defined, the engine exits the current state and
                transitions to the destination state. If the destination state
                is the same containing state, the engine still executes a
                complete exit and re-entry sequence, performing all state entry
                actions (including `pre_sleep_ms` and `send_first`) again.
                Upon executing any `goto` transition, the engine resets
                `state_attempts` to `0`.
            *   If you omit the `goto` field, the engine remains in the current
                state and returns to the Stream / Signal Await Loop, preserving
                the incremented `state_attempts` counter.

5.  **Termination:**

    *   Execution terminates *only* when the engine transitions to the special
        reserved terminal state named `End`.
    *   *Note:* Setting a `result`, for example, `R_SUCCESS` or `R_FAILURE`,
        does not stop the machine; only transitioning to the `End` state halts
        execution.
    *   Upon termination, the engine finalizes and emits the execution history
        audit log (see Section 7).

### 4.1.1 Engine execution loop (`C_ANY` mode) {#loop-any}

In `C_ANY` mode (the default), the engine evaluates all defined cases in order
of precedence on every execution cycle. The first case that matches successfully
is followed.

```
       [ Configuration Parsing & Consistency Checks ]
                             │
                             ├─(Undeclared Var Detected)─► [ Fail / Reject Config ]
                             ▼
                 [ Enter Initial State ]
                             │
                             ▼
     ┌──────────► [ State Entry Phase ]
     │                       │
     │                       ├─► 1. Execute State pre_sleep_ms
     │                       ├─► 2. Render & Transmit send_first
     │                       └─► 3. Reset state_attempts = 0
     │                               │
     │                               ▼
     │        ┌────────► [ Stream / Signal Await Loop ]
     │        │                      │
     │        │                      ├─► 1. Await Stream Bytes / Signals
     │        │                      ├─► 2. Evaluate Cases in Order
     │        │                      │        ├─► Lifecycle Signals
     │        │                      │        ├─► Match Variables
     │        │                      │        └─► Regexp Matching
     │        │                      ▼
     │        │               [ Successfully Matched Case ]
     │        │                      │
     │        │                      ├─► 1. Truncate Stream Buffer
     │        │                      ├─► 2. Execute Action pre_sleep_ms
     │        │                      ├─► 3. Render & Transmit send (Mustache)
     │        │                      ├─► 4. Capture Submatches & Apply setters
     │        │                      ├─► 5. Execute Action post_sleep_ms
     │        │                      ├─► 6. Update Execution Result (If Configured)
     │        │                      └─► 7. Increment state_attempts & Check Limit
     │        │                              │
     │        │                              ▼
     │        │                    [ Evaluate Transition ]
     │        │                              │
     │        │                              ├─► If Goto = End ────────► [ Halts Execution ]
     └──◄─────┼──────────────────────────────┴─── If Goto = StateX
              └─◄──────────────────────────────── If Goto is Empty
```

### 4.1.2 Engine execution loop (`C_SEQUENCE` mode) {#loop-sequence}

In `C_SEQUENCE` mode, the engine processes data-matching cases (`regexp` and
`match_var`) step-by-step, evaluating only the case at the active sequence
pointer on each cycle. Priority interrupts (such as `max_attempts` and lifecycle
signals) bypass this sequence pointer and are evaluated on every cycle. The
engine waits for the active data-matching case to match successfully, runs its
actions, and then increments its sequence pointer to watch the next case on
subsequent cycles, provided no state transition was executed.

```
       [ Configuration Parsing & Consistency Checks ]
                             │
                             ├─(Undeclared Var Detected)─► [ Fail / Reject Config ]
                             ▼
                 [ Enter Initial State ]
                             │
                             ▼
     ┌──────────► [ State Entry Phase ]
     │                       │
     │                       ├─► 1. Execute State pre_sleep_ms
     │                       ├─► 2. Render & Transmit send_first
     │                       ├─► 3. Reset state_attempts = 0
     │                       └─► 4. Initialize intra-state sequence_index = 0
     │                               │
     │                               ▼
     │        ┌────────► [ Stream / Signal Await Loop ] ◄────────────────────────────────────────┐
     │        │                      │                                                           │
     │        │                      ├─► 1. Await Stream Bytes / Lifecycle Signals               │
     │        │                      ├─► 2. Evaluate Signals (Priority Interrupts)               │
     │        │                      └─► 3. Evaluate Case exclusively at active sequence_index   │
     │        │                              │                                                   │
     │        │                              ├─(No Match)─► [ Stays at active sequence_index ] ──┘
     │        │                              ▼
     │        │               [ Successfully Matched Case ]
     │        │                      │
     │        │                      ├─► 1. Truncate Stream Buffer
     │        │                      ├─► 2. Execute Action pre_sleep_ms
     │        │                      ├─► 3. Render & Transmit send (Mustache)
     │        │                      ├─► 4. Capture Submatches & Apply setters
     │        │                      ├─► 5. Execute Action post_sleep_ms
     │        │                      ├─► 6. Update Execution Result (If Configured)
     │        │                      └─► 7. Increment state_attempts & Check Limit
     │        │                              │
     │        │                              ▼
     │        │                    [ Evaluate Transition ]
     │        │                              │
     │        │                              ├─► If Goto = End ────────► [ Halts Execution ]
     └──◄─────┼──────────────────────────────┴─── If Goto = StateX
              ├─► If Goto is Empty ──► [ Increment sequence_index ]
              │                                                       │
              └─◄─────────────────────────────────────────────────────┘
```

--------------------------------------------------------------------------------

## 4.2 Deterministic case precedence {#case-precedence}

When evaluating a `State`, an engine must guarantee the following evaluation
order to ensure fully deterministic execution across independent engine
implementations:

1.  **`Signal` lifecycle matches:** Internal interrupts, loop detections, or I/O
    faults (`S_EOF`, `S_TIMEOUT`, `S_CANCEL`, `S_ERROR`, and `S_MAX_ATTEMPTS`)
    take immediate priority.
2.  **`match_var` evaluation:** Evaluates pre-declared FSM memory values against
    regex matchers locally.
3.  **`regexp` stream buffer matching:** Evaluated against incoming bytes.

### 4.3 Regexp data extraction (submatch harvesting) {#regexp-harvesting}

Chasm supports extracting data from interactive streams using regular expression
named capture groups. When a `Case` matching a `regexp` successfully fires, the
engine harvests the captured substrings and updates the runtime variables.

#### Operational semantics:

1.  **Syntax:** Named capture groups must use the standard syntax supported by
    the engine's regular expression engine, for example,
    `(?P<VariableName>pattern)`.
2.  **Pre-declaration:** The name of each capture group must match a
    pre-declared variable (see Section 8.2).
3.  **Keep it clean:** The engine must extract submatches and update the
    variables in the `Runtime` context immediately upon matching, **before**
    executing any actions, such as `send` template rendering. This guarantees
    that the newly harvested value is available to the `send` action of the same
    matching `Case`.
4.  **Secrets handling:** If a variable is marked as `secret: true`, the engine
    must redact the harvested value in history logs (masked as
    `"<secret_redacted>"`), though the true value remains available in memory
    for subsequent template evaluations.
5.  **Multi-match behavior:** If a regex contains multiple capture groups, the
    engine updates all matching variables. If a group does not participate in
    the match (for example, in an optional group `(pattern)?` that wasn't
    matched), the engine does not update the corresponding variable.

--------------------------------------------------------------------------------

### 4.4 Implicit default signal cases {#default-signal-cases}

To ensure safety and prevent the FSM execution from hanging indefinitely in the
event of unhandled network faults, timeouts, or errors, a compliant Chasm
execution engine **must** automatically append implicit default handlers for
core lifecycle signals to every state during the machine compilation phase (with
the exception of the reserved terminal state `End`).

These default cases are only appended if the state does not already define an
explicit matching case for that specific signal type. Explicit user-defined
cases always override the default handlers.

The engine implicitly appends the following default cases to the state's case
list. Note that because of the deterministic case precedence rules (see Section
4.2), signal-matching cases are evaluated as priority interrupts before
data-matching cases on every cycle, regardless of their position in the
configured case list.

#### 4.4.1 Default global timeout handler (`S_GLOBAL_TIMEOUT`) {#default-global-timeout}

*   **Trigger:** The entire machine execution duration exceeds
    `global_timeout_ms`.
*   **Implicit Case Definition:**
    *   `signal`: `S_GLOBAL_TIMEOUT`
    *   `result`: `R_TIMEOUT`
    *   `result_message`: `"In state '{{{CurrentState}}}': {{{SignalReason}}}"`
    *   `goto`: `"End"`

#### 4.4.2 Default error handler (`S_ERROR`) {#default-error}

*   **Trigger:** The engine encounters an internal execution fault, for example,
    a templating error or a bad variable mutation.
*   **Implicit Case Definition:**
    *   `signal`: `S_ERROR`
    *   `result`: `R_FAILURE`
    *   `result_message`: `"Error in state '{{{CurrentState}}}':
        {{{SignalReason}}}"`
    *   `goto`: `"End"`

#### 4.4.3 Default cancellation handler (`S_CANCEL`) {#default-cancel}

*   **Trigger:** An external operator or orchestrator aborts execution.
*   **Implicit Case Definition:**
    *   `signal`: `S_CANCEL`
    *   `result`: `R_CANCELLED`
    *   `result_message`: `"Cancel signal received"`
    *   `goto`: `"End"`

#### 4.4.4 Default connection EOF handler (`S_EOF`) {#default-eof}

*   **Trigger:** The underlying bidirectional byte transport stream terminates
    or closes.
*   **Implicit Case Definition:**
    *   `signal`: `S_EOF`
    *   `result`: `R_FAILURE`
    *   `result_message`: `"EOF received in state '{{{CurrentState}}}'"`
    *   `goto`: `"End"`

#### 4.4.5 Default state timeout handler (`S_TIMEOUT`) {#default-timeout}

*   **Trigger:** No case in the active state matches within the effective
    `timeout_ms`. The timer starts on entering the state and restarts on each
    case match (see Section 4.1).
*   **Implicit Case Definition:**
    *   `signal`: `S_TIMEOUT`
    *   `result`: `R_TIMEOUT`
    *   `result_message`: `"Timeout in state '{{{CurrentState}}}':
        {{{SignalReason}}}"`
    *   `goto`: `"End"`

#### 4.4.6 Default max attempts handler (`S_MAX_ATTEMPTS`) {#default-max-attempts}

*   **Trigger:** The consecutive case match counter `state_attempts` reaches or
    exceeds the state's configured `max_attempts` threshold without executing a
    `goto` transition.
*   **Implicit Case Definition:**
    *   `signal`: `S_MAX_ATTEMPTS`
    *   `result`: `R_LOOPING`
    *   `result_message`: `"Max consecutive case matches reached in state
        '{{{CurrentState}}}'"`
    *   `goto`: `"End"`

--------------------------------------------------------------------------------

## 5. Templating runtime specification {#templating-spec}

Chasm templating is strictly based on the **Mustache** specification (`v1.2+`),
providing a language-agnostic, logic-less templating architecture.

### 5.1 Template context (runtime) {#template-context}

The engine dynamically evaluates all `Mstring` fields as templates against the
active **Runtime** context. The following fields must be exposed to the
template:

| Field           | Type              | Description                            |
| :-------------- | :---------------- | :------------------------------------- |
| `BufferState`   | String            | All buffer data received while in the  |
:                 :                   : current state (emptied upon entering   :
:                 :                   : any state).                            :
| `BufferBefore`  | String            | The contents of the buffer up to and   |
:                 :                   : including the most recent match.       :
| `CurrentState`  | String            | The name of the current state of the   |
:                 :                   : machine.                               :
| `SignalReason`  | String            | The reason or message associated with  |
:                 :                   : the latest received signal.            :
| `StateAttempts` | Integer           | The number of consecutive case matches |
:                 :                   : in the current state without executing :
:                 :                   : a `goto` transition.                   :
| `V`             | Map of `Variable` | The map of pre-declared variables.     |
| `F`             | Map of Functions  | Engine-provided Mustache lambda        |
:                 :                   : functions (see Section 5.3).           :

### 5.2 Variable access {#variable-access}

Because the variable map `V` contains structured `Variable` objects rather than
raw strings, you must access variables in templates by referencing their `Value`
field:

`{{{ V.VariableName.Value }}}`

Other fields of the `Variable` object, such as `Name` and `Secret`, are also
accessible if needed, for example, `{{{ V.VariableName.Secret }}}`.

### 5.3 Engine lambda functions (`F`) {#lambda-functions}

To support dynamic text transformation, such as case folding, hashing, or
formatting, an execution engine may expose a map of helper functions under the
namespace `F` in the `Runtime` template context.

#### 5.3.1 Usage in templates {#lambda-usage}

If supported by the engine's underlying Mustache implementation, you invoke
these functions using standard Mustache lambda syntax:

```mustache
{{#F.Upper}}{{{ V.Username.Value }}}{{/F.Upper}}
```

#### 5.3.2 Portability and implementation constraints {#lambda-constraints}

*   **Engine-defined only:** Functions exposed in `F` must be defined internally
    by the execution engine runtime. You cannot declare or author them within
    the static Machine configuration itself.
*   **Limited portability:** Because lambda implementation details depend
    heavily on the programming language of the engine (for example, Go, Python,
    or C++), Machine definitions that rely on custom functions in `F` will
    suffer from limited portability across different engine implementations.
*   **Implementation support:** Engine developers must be aware that some
    third-party Mustache parser libraries provide limited or non-compliant
    support for lambda evaluation.
*   **Standardized functions:** This revision of the Chasm specification defines
    **no reserved or standard functions** under `F`. All functions are
    engine-specific.

--------------------------------------------------------------------------------
--------------------------------------------------------------------------------

## 6. Audit tracing and secure sanitization {#audit-tracing}

An execution engine should generate a structured `History` audit log to trace
the execution lifecycle. While tracking is highly recommended for verification
and diagnostics, lightweight or resource-constrained engine implementations may
choose to omit history emission at the cost of debuggability and traceability.

Engines supporting audit logging may emit individual `Event` records, or updates
to the `History` structure, in real time as the Machine execution progresses,
allowing external systems to monitor status dynamically. At the termination of
the execution's operational lifecycle, either by transitioning into the `End`
state or encountering an unhandled fatal signal, the engine should emit the
final, fully populated `History` record.

### 6.1 Data sanitization protocol {#sanitization-protocol}

To protect sensitive credentials (such as passwords and API keys) while
preventing the over-redaction of common words in diagnostic logs (for example,
if a password is set to "router" or "yes"), compliant execution engines must
implement a tiered data sanitization protocol.

Any variable marked with `secret: true` must have its value sanitized before
being emitted in logs or history traces. The engine must distinguish between
**template-generated fields** (where the engine controls text generation) and
**raw stream buffers** (which capture raw bidirectional I/O).

#### 6.1.1 Sanitization of template-generated fields {#sanitization-templates}

For any historical log field or event record generated from a template
(including `sent` strings from `send`/`send_first`, `log_message`, and
`result_message`), the engine must perform **targeted template redaction**:

1.  **Sanitized Context Render:** The engine generates the logged version of the
    field by evaluating the original template against a **Sanitized Runtime
    Context**.
2.  **Sanitized Context Definition:** In this sanitized context, the `value` of
    any variable marked `secret: true` is replaced with a placeholder redaction
    string (for example, `"<secret_redacted>"`). All other variables retain
    their active values.
3.  **Idempotency Warning for Lambdas:** If a template utilizes engine helper
    functions or lambdas (under `F`), the engine will evaluate these lambdas
    twice (once for execution and once for logging). Engine developers and
    machine authors must ensure that all exposed helper functions are strictly
    idempotent.

#### 6.1.2 Sanitization of raw stream buffers {#sanitization-raw-buffers}

For fields capturing raw, unparsed data from the transport channel (including
`History.buffer` and `Event.buffer`), template-based sanitization is not
possible. The engine must fall back to **post-hoc string-matching redaction**:

1.  **Literal Value Scan:** The engine scans the raw buffer string for the exact
    literal value of all pre-declared secret variables.
2.  **Redaction Replacement:** Every exact match of a secret's value is replaced
    with the configured placeholder redaction string (for example,
    `"<secret_redacted>"`).
3.  **Over-Redaction Mitigations:** To prevent the accidental redaction of
    legitimate device output containing common words, engines *may* implement
    strength-based heuristics (for example, skipping string-matching redaction
    for secrets shorter than 6 characters, while raising a configuration
    warning) or allow operators to define explicit redaction exclusion patterns.

#### 6.1.3 Sanitization of variable logs {#sanitization-variable-logs}

When logging the active states of variables in history events (for example, the
`variable` list in `Machine.runtime` or `changed_variable` in `CaseMatchEvent`),
the values of all variables marked `secret: true` must be unconditionally
overridden with the placeholder redaction string (for example,
`"<secret_redacted>"`).

### 6.2 History audit schema {#audit-schema}

The emitted `History` record is a structured document containing the following
fields:

#### 6.2.1 `History` (root record) {#history-root}

| Field           | Type            | Description                           |
| :-------------- | :-------------- | :------------------------------------ |
| `machine`       | `Machine`       | The definition of the Machine that    |
:                 :                 : was executed, including its final     :
:                 :                 : `runtime` state (see Section 6.2.2).  :
| `start_time_ms` | Integer         | Epoch timestamp in milliseconds when  |
:                 :                 : the execution started.                :
| `end_time_ms`   | Integer         | Epoch timestamp in milliseconds when  |
:                 :                 : the execution terminated.             :
| `event`         | List of `Event` | Chronological log of all operational  |
:                 :                 : events recorded during the run.       :
| `buffer`        | String          | The complete, accumulated raw I/O     |
:                 :                 : stream buffer processed by the        :
:                 :                 : engine, sanitized according to the    :
:                 :                 : [Section 6.1.2                        :
:                 :                 : protocol](#sanitization-raw-buffers). :

#### 6.2.2 `Runtime` {#runtime-entity}

Represents the current, most recent execution state of the machine. It is
carried in the `runtime` field of `Machine`, so a `History` records the final
runtime state in `History.machine.runtime`. It may also be updated and emitted
dynamically during execution if real-time event reporting is supported.

| Field            | Type          | Description                             |
| :--------------- | :------------ | :-------------------------------------- |
| `current_state`  | String        | The name of the active or most recent   |
:                  :               : state reached by the machine.           :
| `variable`       | List of       | The active values of all variables,     |
:                  : `Variable`    : sanitized according to the [Section     :
:                  :               : 7.1.3                                   :
:                  :               : protocol](#sanitization-variable-logs). :
| `result`         | `Result` Enum | The active or final outcome status of   |
:                  :               : the execution.                          :
| `result_message` | String        | The active or final outcome description |
:                  :               : or error details.                       :
| `state_attempts` | Integer       | The number of consecutive case matches  |
:                  :               : in the current state without a `goto`   :
:                  :               : transition.                             :

--------------------------------------------------------------------------------

#### 6.2.3 `Event` {#event-entity}

Each event in the history log represents a specific operational transition or
action.

| Field          | Type        | Description                           |
| :------------- | :---------- | :------------------------------------ |
| `timestamp_ms` | Integer     | Epoch timestamp in milliseconds when  |
:                :             : this specific event occurred.         :
| `log_message`  | String      | Optional diagnostic message or        |
:                :             : operator annotation associated with   :
:                :             : the event.                            :
| `buffer`       | String      | A snapshot of the active sliding      |
:                :             : input buffer at the moment this event :
:                :             : occurred, sanitized according to the  :
:                :             : [Section 6.1.2                        :
:                :             : protocol](#sanitization-raw-buffers). :
| `type`         | String/Enum | The type of event: `MachineStart`,    |
:                :             : `StateChange`, `CaseMatch`, or        :
:                :             : `MachineEnd`.                         :
| `details`      | Object      | Event-specific properties (see        |
:                :             : below).                               :

#### 6.2.4 Event-specific details {#event-details}

##### `MachineStart` {#event-machinestart}

Emitted when the Machine execution starts. Contains no additional details.

##### `StateChange` {#event-statechange}

Emitted when the engine successfully transitions into a new state, including
initial entry into the start state.

| Field        | Type   | Description                         |
| :----------- | :----- | :---------------------------------- |
| `state_name` | String | The name of the destination state   |
:              :        : being entered.                      :
| `sent`       | String | The raw string rendered and         |
:              :        : transmitted to the device during    :
:              :        : this transition (for example,       :
:              :        : `send_first`), sanitized            :
:              :        : according to the [Section 6.1.1     :
:              :        : protocol](#sanitization-templates). :

##### `CaseMatch` {#event-casematch}

Emitted when a `Case` match condition evaluates to true and its actions are
executed.

| Field              | Type       | Description                             |
| :----------------- | :--------- | :-------------------------------------- |
| `state_name`       | String     | The name of the state the Machine was   |
:                    :            : in when the case matched.               :
| `case_label`       | String     | The label of the matched case, if       |
:                    :            : configured.                             :
| `matched_string`   | String     | The exact substring from the stream or  |
:                    :            : variable that triggered the regex       :
:                    :            : match.                                  :
| `changed_variable` | List of    | The keys and values of any variables    |
:                    : `Variable` : that were updated, either through named :
:                    :            : capture groups or explicit              :
:                    :            : `set_variable` actions, during this     :
:                    :            : match. Secrets must be sanitized        :
:                    :            : according to the [Section 6.1.3         :
:                    :            : protocol](#sanitization-variable-logs). :
| `sequence_number`  | Integer    | In `C_SEQUENCE` mode, the 0-based       |
:                    :            : position in the sequence of the matched :
:                    :            : case.                                   :
| `sent`             | String     | The raw string rendered and transmitted |
:                    :            : to the device as a result of the case   :
:                    :            : match action, sanitized according to    :
:                    :            : the [Section 6.1.1                      :
:                    :            : protocol](#sanitization-templates).     :

##### `MachineEnd` {#event-machineend}

Emitted when the Machine execution terminates, for example, reaching the `End`
state or encountering a fatal timeout or error.

| Field            | Type          | Description                             |
| :--------------- | :------------ | :-------------------------------------- |
| `result`         | `Result` Enum | The final outcome status of the Machine |
:                  :               : execution, for example, `R_SUCCESS`,    :
:                  :               : `R_FAILURE`, or `R_TIMEOUT`.            :
| `result_message` | String        | The final outcome description or error  |
:                  :               : details.                                :

--------------------------------------------------------------------------------

## 7. Multi-machine pipelines and variable chaining {#multi-machine-pipelines}

While an individual Chasm Machine definition specifies FSM execution for a
single isolated task, parent runner contexts and orchestration frameworks
often execute multiple Machine configurations sequentially against the same
underlying transport connection. This enables modular reusability, allowing
engineers to compose complex automation workflows from smaller, single-purpose
machines.

### 7.1 Transport pipelining {#transport-pipelining}

A parent runner framework may pipeline multiple machines
$[M_1, M_2, \dots, M_n]$ over a shared transport stream:

* **Connection reuse:** The underlying bidirectional byte transport (e.g., SSH,
  Serial TTY, or PTY stream) remains active and open across machine boundaries.
* **Isolated execution:** Each machine instance $M_i$ runs in structural
  isolation. Its `Parameters`, `States`, and `Runtime` variable map are
  isolated, with no shared global state or implicit cross-machine variable
  leaks.

### 7.2 Explicit variable chaining {#explicit-variable-chaining}

To allow information harvested by an earlier machine (e.g. software version,
hostname, or session token) to be passed forward to subsequent machines in a
pipeline:

* **Parent-declared chained variables:** The parent runner context explicitly
  defines or selects the list of variable names eligible for chaining across
  machines.
* **Selective propagation:** Only variables whose names match the
  parent-declared chained variable set are captured upon completion of machine
  $M_i$. Unnamed or unlisted variables remain strictly local to $M_i$.
* **Pre-execution override:** Before launching machine $M_{i+1}$, the parent
  framework inspects $M_{i+1}$'s pre-declared `Parameters.variable`. If any
  variable matches a captured chained variable name, its initial value is
  overwritten with the value propagated from $M_i$.
* **Secret parameter consistency:** Every machine definition declaring a given
  chained variable name **must** specify identical `secret` attributes for that
  variable. A runner context **must** reject a pipeline configuration if a
  chained variable is marked as `secret: true` in one machine but
  `secret: false` in another.
* **Initial value declaration constraints:** The first machine in a pipeline to
  consume or produce a chained variable may specify an initial `value` in its
  `Parameters.variable` definition (e.g. as a default fallback). Subsequent
  machines in the pipeline declaring the same chained variable **must not**
  specify an initial value, as their values are supplied dynamically via
  pipeline propagation.

### 7.3 Pipeline error handling and control flow {#pipeline-error-handling}

A compliant parent runner framework **must** explicitly define its operational
behavior when a machine in a pipeline terminates with a non-success status
(`R_FAILURE`, `R_TIMEOUT`, `R_CANCELLED`, `R_LOOPING`, or `R_UNKNOWN`).

Parent frameworks must support or declare one of the following control
policies:

1. **Halt execution (Default):** The pipeline aborts immediately upon the
   first machine failure. Subsequent machines in the pipeline are skipped and
   not executed.
2. **Continue execution:** The pipeline continues executing subsequent machines
   regardless of individual machine outcome statuses (e.g. `continue_on_errs`).
3. **Context / Per-machine policy:** The error handling policy may be
   configured dynamically at the parent execution context level or configured
   per-machine within the pipeline definition.

--------------------------------------------------------------------------------

## 8. Conformance and verification framework {#conformance-framework}

To enable developers of independent network automation products to verify that
their new Chasm engines maintain perfect semantic compliance, implementations
should support standard automated verification patterns.

The conformance suite in `spec/conformance` is the normative test of engine
behaviour. Each case runs a Machine against a scripted device and a virtual
clock, and asserts only observable behaviour: validation outcome, result,
states entered, data written, final variables and redaction. A conformant
engine passes every case. See the porting guide (`docs/porting_guide.md`) for
how to write a runner.

### 8.1 Dual engine harness test specification {#dual-engine-test}

We recommend that compliant SDKs provide a standalone test harness capable of
connecting two independent execution engines in memory without external network
infrastructure:

```mermaid
graph LR
    subgraph Verification Harness
        ClientEngine[Client Engine<br>Executes Machine Config]
        DeviceEngine[Mock Device Engine<br>Executes Device Machine]

        ClientPipe[Client Writer / Device Reader]
        DevicePipe[Device Writer / Client Reader]

        ClientEngine -->|Bytes| ClientPipe -->|Bytes| DeviceEngine
        DeviceEngine -->|Bytes| DevicePipe -->|Bytes| ClientEngine
    end
```

1.  **Client Engine:** Runs the concrete configuration being verified.
2.  **Device Engine:** Runs a Machine authored to emulate target physical
    hardware behaviors, timing pauses, and CLI prompts.
3.  **Verification:** The harness runs both engines concurrently over in-memory
    bidirectional pipes. When the Client engine transitions to `End`, the test
    suite asserts that its emitted `History` matches an expected golden
    operational trace exactly.

### 8.2 Static configuration validation {#static-validation}

To ensure interoperability, predictability, and safety, a Chasm execution engine
**must** perform static validation of the Machine configuration during the
initial parsing phase, prior to executing any states. If any validation rules
are violated, the engine **must** reject the configuration and halt immediately.

#### 8.2.1 State and flow validation {#static-flow-validation}

*   **Initial state validation:** If you declare the `start_state` parameter,
    it must point to a valid state. If you omit `start_state`, a state named
    `Start` must exist in the `state` list.
*   **Transition target validation (gotos):** Every `goto` field defined in any
    `Case` must reference a valid state name defined in the `state` list, or
    the special terminal state `End`.
*   **Loop avoidance and reachability:**
    *   Every state, except `End`, must have at least one transition path,
        either through an explicit `goto` in a case or through implicit timeout
        or signal cases, that eventually leads to another state.
    *   The Machine must not contain "dead-end" states. These are states from
        which there is no logical path to eventually reach the `End` state.
    *   *Note:* Engines should detect potential infinite loops where states
        transition to themselves or loop indefinitely without consuming input or
        advancing.
*   **State name uniqueness:** All states defined in the `state` list must have
    unique names.
*   **State timeout bounds:** All statically defined timeouts, including the
    `default_timeout_ms` defined in `Parameters`, static `timeout_ms` overrides
    on individual `States`, and any static `set_timeout_ms` actions in `Cases`,
    must be strictly less than the effective `global_timeout_ms`, which is
    either explicitly declared in `Parameters` or defaults to 5 minutes /
    300,000 ms.
*   **State max attempts validation**: Any `max_attempts` configured on a state
    must be a strictly non-negative integer (`>= 0`).

#### 8.2.2 Variable validation {#static-variable-validation}

*   **Mandatory pre-declaration:** Any variable referenced anywhere in the
    Machine configuration must be pre-declared in `Parameters.variable`. This
    includes references in:
    *   `Mstring` fields, for example, `{{{ V.VariableName.Value }}}` in `send`,
        `send_first`, `result_message`, `log_message`, or `regexp`.
    *   The `match_var` field of any `Case`.
    *   The `name` field of any `set_variable` action.
    *   Regex named capture groups, for example, `(?P<VariableName>pattern)` in
        `regexp` fields.
*   **Variable name uniqueness:** All variables defined in
    `Parameters.variable` must have unique keys.
*   **Template static analysis:** The engine must perform static analysis of all
    `Mstring` templates, where parser capability allows, to verify that all
    referenced variables are pre-declared before execution starts.

#### 8.2.3 Case and match validation {#static-case-validation}

*   **Regular expression validity:** Any string defined in a `regexp` field must
    be a valid regular expression according to the engine's regexp engine
    standard.
*   **Sequence mode constraints:** In `C_SEQUENCE` mode, the last `Case` in the
    sequence must define a `goto` transition to ensure the state can be exited.
*   **Duplicate match criteria:** Within a single `State` (in `C_ANY` mode),
    there must not be duplicate match criteria of the same type, for example,
    two cases matching the same `Signal` with the same `signal_reason`, or two
    identical `regexp` patterns, as this introduces non-deterministic behavior.

--------------------------------------------------------------------------------

## Appendix A. Serialization reference examples {#serialization-examples}

The Protobuf, JSON, and YAML schemas below are strictly **informational
implementation examples** to demonstrate how the abstract Chasm domain model can
be expressed in real automation environments. they are **not** prescriptive
reference schemas.

### A.1 Informational Protobuf (`.proto` / `.txtpb`) example {#example-protobuf}

```protobuf
name: "cisco-fetch-version"
description: "Logs into a network element, executes show version, and harvests the active system software revision into a variable."
parameters {
  default_timeout_ms: 30000
  variable { name: "Username" value: "admin" }
  variable { name: "Password" value: "some_password" secret: true }
  variable { name: "Prompt" value: "RP/0/RP0/CPU0:.*#" }
  variable { name: "ActiveSoftwareVersion" }  # Pre-declared harvest variable
}
state {
  name: "Start"
  case { send: "\n" goto: "AwaitLogin" }
}
state {
  name: "AwaitLogin"
  max_attempts: 10 # Prevent infinite loops waiting for prompt
  case { regexp: "Username:" send: "{{ V.Username.Value }}\n" }
  case { regexp: "Password:" send: "{{ V.Password.Value }}\n" }
  case { regexp: "{{ V.Prompt.Value }}" goto: "ExecuteVersion" }
  case {
    regexp: "Authentication failed"
    result: R_FAILURE
    result_message: "Failed to log in due to incorrect credentials."
    goto: "End"
  }
  case {
    signal: S_TIMEOUT
    result: R_TIMEOUT
    result_message: "Timed out during interactive login sequence."
    goto: "End"
  }
}
state {
  name: "ExecuteVersion"
  send_first: "show version\n"
  case {
    regexp: "Cisco IOS XR Software, Version (?P<ActiveSoftwareVersion>\\S+)"
    result: R_SUCCESS
    result_message: "Successfully harvested active software version."
    goto: "End"
  }
  case {
    signal: S_TIMEOUT
    result: R_TIMEOUT
    result_message: "Timed out waiting for version output."
    goto: "End"
  }
}
```

### A.2 Informational JSON example {#example-json}

```json
{
  "name": "cisco-fetch-version",
  "description": "Logs into a network element, executes show version, and harvests the active system software revision into a variable.",
  "parameters": {
    "default_timeout_ms": 30000,
    "variable": [
      { "name": "Username", "value": "admin" },
      { "name": "Password", "value": "some_password", "secret": true },
      { "name": "Prompt", "value": "RP/0/RP0/CPU0:.*#" },
      { "name": "ActiveSoftwareVersion" }
    ]
  },
  "state": [
    {
      "name": "Start",
      "case": [ { "send": "\n", "goto": "AwaitLogin" } ]
    },
    {
      "name": "AwaitLogin",
      "max_attempts": 10,
      "case": [
        { "regexp": "Username:", "send": "{{ V.Username.Value }}\n" },
        { "regexp": "Password:", "send": "{{ V.Password.Value }}\n" },
        { "regexp": "{{ V.Prompt.Value }}", "goto": "ExecuteVersion" },
        {
          "regexp": "Authentication failed",
          "result": "R_FAILURE",
          "result_message": "Failed to log in due to incorrect credentials.",
          "goto": "End"
        },
        {
          "signal": "S_TIMEOUT",
          "result": "R_TIMEOUT",
          "result_message": "Timed out during interactive login sequence.",
          "goto": "End"
        }
      ]
    },
    {
      "name": "ExecuteVersion",
      "send_first": "show version\n",
      "case": [
        {
          "regexp": "Cisco IOS XR Software, Version (?P<ActiveSoftwareVersion>\\S+)",
          "result": "R_SUCCESS",
          "result_message": "Successfully harvested active software version.",
          "goto": "End"
        },
        {
          "signal": "S_TIMEOUT",
          "result": "R_TIMEOUT",
          "result_message": "Timed out waiting for version output.",
          "goto": "End"
        }
      ]
    }
  ]
}
```

### A.3 Informational YAML example {#example-yaml}

```yaml
name: cisco-fetch-version
description: Logs into a network element, executes show version, and harvests the active system software revision into a variable.
parameters:
  default_timeout_ms: 30000
  variable:
    - name: Username
      value: admin
    - name: Password
      value: some_password
      secret: true
    - name: Prompt
      value: "RP/0/RP0/CPU0:.*#"
    - name: ActiveSoftwareVersion

state:
  - name: Start
    case:
      - send: "\n"
        goto: AwaitLogin

  - name: AwaitLogin
    max_attempts: 10
    case:
      - regexp: "Username:"
        send: "{{ V.Username.Value }}\n"
      - regexp: "Password:"
        send: "{{ V.Password.Value }}\n"
      - regexp: "{{ V.Prompt.Value }}"
        goto: ExecuteVersion
      - regexp: "Authentication failed"
        result: R_FAILURE
        result_message: "Failed to log in due to incorrect credentials."
        goto: End
      - signal: S_TIMEOUT
        result: R_TIMEOUT
        result_message: "Timed out during interactive login sequence."
        goto: End

  - name: ExecuteVersion
    send_first: "show version\n"
    case:
      - regexp: "Cisco IOS XR Software, Version (?P<ActiveSoftwareVersion>\\S+)"
        result: R_SUCCESS
        result_message: "Successfully harvested active software version."
        goto: End
      - signal: S_TIMEOUT
        result: R_TIMEOUT
        result_message: "Timed out waiting for version output."
        goto: End
```
