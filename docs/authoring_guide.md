# Authoring Chasm machine definitions

This guide explains how to write declarative Chasm finite state machine (FSM)
configurations using YAML or JSON.

---

## 1. Overview of a Chasm machine

A Chasm machine automates text-based command-line interface (CLI) interactions
over bidirectional byte streams. You define a machine using a declarative schema
that specifies:

* **Parameters:** Global configuration defaults, execution timeouts, and
  pre-declared variables.
* **States:** Named execution nodes containing matching rules (cases).
* **Cases:** Input pattern matching criteria, actions to execute when matched
  (send text, set variables, set timeouts, log messages), and state transitions.

---

## 2. Machine structure

Below is a complete, minimal Chasm machine written in YAML:

```yaml
name: "cisco_show_version"
description: "Logs into a Cisco device, runs show version, and harvests hardware information."
version: "1.0"

parameters:
  start_state: "Start"
  default_timeout_ms: 10000
  global_timeout_ms: 300000
  variable:
    - name: "username"
      value: ""
    - name: "password"
      value: ""
      secret: true
    - name: "model"
      value: ""
    - name: "version"
      value: ""

state:
  - name: "Start"
    case:
      - regexp: "Username:"
        send: "{{{ V.username.Value }}}\n"
        goto: "Password"

  - name: "Password"
    case:
      - regexp: "Password:"
        send: "{{{ V.password.Value }}}\n"
        goto: "Prompt"

  - name: "Prompt"
    case:
      - regexp: ">"
        send: "enable\n"
        goto: "EnablePassword"
      - regexp: "#"
        send: "show version\n"
        goto: "ShowVersion"

  - name: "EnablePassword"
    case:
      - regexp: "Password:"
        send: "{{{ V.password.Value }}}\n"
        goto: "ShowVersion"

  - name: "ShowVersion"
    case:
      - regexp: 'Cisco (?P<model>\S+) .* bytes of memory'
      - regexp: 'System image file is "(?P<version>[^"]+)"'
      - regexp: "#"
        log_message: "Harvested Model: {{{ V.model.Value }}}, Version: {{{ V.version.Value }}}"
        result: R_SUCCESS
        goto: "End"
```

---

## 3. Core schema components

### 3.1 Parameters

The `parameters` block configures the initial execution context and pre-declares
runtime variables:

| Field | Type | Description |
| :--- | :--- | :--- |
| `start_state` | String | The state to enter when machine execution begins (defaults to `Start`). |
| `default_timeout_ms` | Integer | Default per-state timeout in milliseconds if not overridden by a state. |
| `global_timeout_ms` | Integer | Maximum total duration in milliseconds for the entire machine. |
| `variable` | List | Pre-declared runtime variables used in templates or capture groups. |

#### Variable declarations

All variables referenced in templates or regular expressions **must** be
pre-declared in `parameters.variable`.

```yaml
variable:
  - name: "hostname"
    value: "router1"      # Default initial value
    secret: false
  - name: "auth_token"
    value: ""
    secret: true          # Redacts value in history logs and traces
```

### 3.2 States and evaluation modes

Each state in `state` contains a list of cases evaluated against incoming
stream data.

A state supports two evaluation modes via the `mode` parameter:

* `C_ANY` (Default): Evaluates cases concurrently. The first case whose
  `regexp` or `signal` matches the incoming buffer triggers its actions and
  state transition.
* `C_SEQUENCE`: Evaluates cases sequentially in list order. All step cases must
  match in exact sequence before the state completes.

```yaml
state:
  - name: "VerifyPrompt"
    mode: C_ANY
    timeout_ms: 5000     # Overrides default_timeout_ms for this state
    max_attempts: 3      # Maximum retry attempts before triggering failure
    case:
      - regexp: "[$#] "
        goto: "NextState"
```

### 3.3 Cases and matching criteria

A `case` defines the pattern to match against incoming stream data:

* **Regular expression (`regexp`):** Standard regular expression pattern. Named capture groups automatically populate matching pre-declared runtime variables.
* **Signals (`signal`):** Evaluates built-in system signals:
  * `S_TIMEOUT`: Triggers when no case matches within the state's timeout. The timer restarts each time a case matches; output that matches no case does not restart it.
  * `S_EOF`: Triggers when the input transport stream closes.
  * `S_ERROR`: Triggers when an unrecoverable transport error occurs.
* **Variable comparison (`match_var`):** Matches when a pre-declared variable equals a specified string value.

### 3.4 Case actions

When a case matches, it executes configured actions in the following order:

1. **`set_variable`**: Mutates runtime variable values.
2. **`send` / `send_first`**: Transmits rendered Mustache templates to the output stream.
3. **`set_timeout_ms`**: Dynamically adjusts state or global timeout timers.
4. **`log_message`**: Emits an audit log entry (with secrets sanitized).
5. **`result`**: Sets the final outcome status (`R_SUCCESS`, `R_FAILURE`, etc.).
6. **`goto`**: Transitions execution to a new state (or the terminal `End` state).

---

## 4. Template rendering rules

Chasm uses Mustache syntax to dynamically render `send`, `log_message`, and
`regexp` fields at runtime.

### Triple-brace unescaping requirement

When referencing variables in interactive CLI commands, **always use
triple-braces (`{{{...}}}`)** instead of double-braces (`{{...}}`).

* **Incorrect (`{{ V.var.Value }}`):** HTML-escapes special characters (e.g.
  `<secret>` becomes `&lt;secret&gt;`), sending corrupted bytes to the target
  device.
* **Correct (`{{{ V.var.Value }}}`):** Outputs raw, unescaped string bytes
  directly to the transport stream.

```yaml
case:
  - regexp: "[$#] "
    send: "echo {{{ V.hostname.Value }}}\n"
```

---

## 5. Variable harvesting with named capture groups

You can automatically harvest data from target output by defining named capture
groups in `regexp` strings.

```yaml
# Harvests interface name and IP address directly into pre-declared variables
case:
  - regexp: 'Interface (?P<iface>\S+) is up, line protocol is up\s+Internet address is (?P<ip>\S+)'
    log_message: "Harvested interface {{{ V.iface.Value }}} with IP {{{ V.ip.Value }}}"
```

When the regular expression matches, the engine automatically populates
`Runtime.V["iface"]` and `Runtime.V["ip"]` and dynamically updates compiled
cases in the active state.

---

## 6. Error handling and resilience patterns

### Handling timeouts (`S_TIMEOUT`)

To handle device delays gracefully without aborting execution, define an
explicit `S_TIMEOUT` case:

```yaml
state:
  - name: "WaitForPrompt"
    timeout_ms: 3000
    case:
      - regexp: "[$#] "
        goto: "ExecuteCommand"
      - signal: S_TIMEOUT
        send: "\n"       # Transmit newline to wake up frozen CLI prompt
        goto: "WaitForPrompt"
```

### Handling stream termination (`S_EOF`)

```yaml
state:
  - name: "DownloadConfig"
    case:
      - signal: S_EOF
        result: R_SUCCESS
        goto: "End"
```

---

## 7. Next steps

* View ready-to-run configurations in the `samples/` directory.
* Check your machine for errors with `chasm verify`:
  ```bash
  chasm verify samples/unix_diag.yaml
  ```
* Draw your machine as a Mermaid state diagram:
  ```bash
  chasm dump samples/cisco_show_version.yaml -o mermaid
  ```
* Run your machine locally against a shell:
  ```bash
  chasm run --spawn bash samples/unix_diag.yaml
  ```
* Connect to a local hardware router serial console (`/dev/ttyUSB0` at 9600
  8N1):
  ```bash
  chasm run --serial /dev/ttyUSB0 samples/cisco_show_version.yaml
  ```

