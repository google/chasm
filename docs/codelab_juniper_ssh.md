# Codelab: Automating Juniper SSH sessions with Chasm

This codelab guides you through building a Chasm state machine to automate an
interactive SSH session to a Juniper router running Junos OS.

You will build a state machine that:
1. Authenticates over SSH.
2. Disables CLI pagination.
3. Harvests hardware and interface details sequentially.
4. Dynamically checks for a default gateway.
5. Pings the gateway if present, or skips the ping if absent.
6. Gracefully logs out.

---

## Prerequisites

<!-- disableFinding(LINK_RELATIVE_G3DOC) -->

Before starting, ensure you have:

* Installed the `chasm` tool (see the main [README.md](../README.md)).
* An SSH server or router accessible via CLI, or a mock target (described
at the end of this codelab).

---

## Step 1: Initialize the machine and pre-declare variables

Create a new file named `juniper_ssh.yaml`. We start by defining the machine
metadata, execution parameters, and pre-declaring the variables we want to
harvest or use as inputs.

```yaml
name: "juniper-ssh-automation"
description: "Automates Junos CLI diagnostics over an SSH session."
version: "1.0"

parameters:
  default_timeout_ms: 10000
  global_timeout_ms: 60000
  variable:
    - name: "username"
    - name: "password"
      secret: true
    - name: "prompt"
      value: "admin@router>"
    - name: "model"
    - name: "alarms"
    - name: "loopback_ip"
    - name: "gateway"
    - name: "ping_loss"
```

---

## Step 2: Handle SSH spawning and password prompt

When you run `chasm run` with the `--spawn` flag, it starts the target process
(e.g., `ssh user@router`). The state machine must handle the initial SSH
connection states, including host key verification prompts and password prompts.

Add the following states to your `state` list in `juniper_ssh.yaml`:

```yaml
state:
  - name: "Start"
    case:
      # Handle SSH host key verification prompts if they appear
      - regexp: "Are you sure you want to continue connecting"
        send: "yes\n"
      # Match the password prompt and transition to password entry
      - regexp: "[Pp]assword:"
        send: "{{{ V.password.Value }}}\n"
        goto: "DetectPrompt"
      # Handle connection failures
      - regexp: "Connection refused|Host key verification failed"
        result: R_FAILURE
        goto: "End"

  - name: "DetectPrompt"
    case:
      # Wait to see the main command prompt
      - regexp: "{{{ V.prompt.Value }}}"
        goto: "DisablePaging"
      # Handle login failures (incorrect password)
      - regexp: "Permission denied, please try again|Login incorrect"
        result: R_FAILURE
        goto: "End"
```

> [!NOTE]
> The prompt matcher uses `{{{ V.prompt.Value }}}`. We use triple-braces to
> prevent Mustache from escaping special characters like `>` or `@`.

> [!TIP]
> **Implicit Signal Handling:** You do not need to explicitly define cases for
> `S_TIMEOUT` in your states. If no case matches within the configured timeout
> (the timer restarts each time a case matches), Chasm automatically executes an
> implicit default handler that sets the result to `R_TIMEOUT` and transitions
> to `End`.

---

## Step 3: Disable CLI paging

By default, Junos paginates outputs that exceed the screen height, printing a
`---(more)---` prompt. To prevent our automation from getting stuck on paging
prompts, we must disable pagination immediately after logging in.

In Junos, we do this by running `set cli screen-length 0`.

Add the `DisablePaging` state to your machine configuration:

```yaml
  - name: "DisablePaging"
    # Send the command to disable paging.
    send_first: "set cli screen-length 0\n"
    case:
      # Wait for the prompt to next appear again.
      - regexp: "{{{ V.prompt.Value }}}"
        goto: "HarvestInfo"
```

Note the `send_first` - it sends the command to the router upon state
entry, prior to processing cases.

---

## Step 4: Harvest device information sequentially (`C_SEQUENCE`)

We want to retrieve three distinct pieces of information:
1. The hardware model from `show version`.
2. The active system alarms from `show system alarms`.
3. The loopback address from `show interfaces lo0`.

Instead of creating separate states for each command, we can use `C_SEQUENCE`
mode to execute these actions step-by-step within a single state.

Add the following state:

```yaml
  - name: "HarvestInfo"
    mode: C_SEQUENCE
    case:
      # 1. Send the show version command
      - send: "show version\n"
      # 2. Harvest the model from version output
      - regexp: "Model: (?P<model>\\S+)"
      # 3. Wait for command completion, then request system alarms
      - regexp: "{{{ V.prompt.Value }}}"
        send: "show system alarms\n"
      # 4. Harvest active alarms
      - regexp: "(?P<alarms>\\S+ alarms currently active)"
      # 5. Wait for command completion, then request interface details
      - regexp: "{{{ V.prompt.Value }}}"
        send: "show interfaces lo0\n"
      # 6. Harvest loopback IP address
      - regexp: "Local: (?P<loopback_ip>\\d+\\.\\d+\\.\\d+\\.\\d+)"
      # 7. Complete the state and transition to gateway retrieval
      - regexp: "{{{ V.prompt.Value }}}"
        goto: "GetGateway"
```

### How `C_SEQUENCE` works here:

* The engine evaluates only one case at a time, moving to the next case index
  only after the active case successfully matches.
* This allows us to cleanly structure a multi-step command-response interaction
  without cluttering the state machine layout with intermediate states.
* If the active case never matches in time, the S_TIMEOUT case is evaluated,
  which in this case is the implicit case that terminates the machine.

---

## Step 5: Check default gateway and branch dynamically

Next, we check if a default gateway is configured on the router using
`show route 0.0.0.0/0 exact`.

* If a gateway is found, we harvest its IP and proceed to ping it.
* If no gateway is configured, we skip the ping and transition to logout.

Add the following state to handle this branching logic:

```yaml
  - name: "GetGateway"
    case:
      - send: "show route 0.0.0.0/0 exact\n"
        goto: "EvaluateGatewayRoute"

  - name: "EvaluateGatewayRoute"
    case:
      # Gateway route exists - harvest the IP and go to Ping state
      - regexp: "to (?P<gateway>\\d+\\.\\d+\\.\\d+\\.\\d+) via"
        goto: "WaitPromptPing"
      # Gateway route does not exist - skip ping and logout
      - regexp: "error: no matching routes"
        log_message: "No default gateway configured. Skipping ping check."
        goto: "Logout"
```

---

## Step 6: Ping the gateway and logout

If a gateway was successfully harvested, we ping it 3 times using
`ping count 3 {{{ V.gateway.Value }}}`. We then harvest the packet loss rate and
log out.

Add the final states to complete your machine definition:

```yaml
  - name: "WaitPromptPing"
    case:
      - regexp: "{{{ V.prompt.Value }}}"
        send: "ping count 3 {{{ V.gateway.Value }}}\n"
        goto: "HarvestPingResult"

  - name: "HarvestPingResult"
    case:
      # Harvest the packet loss rate from the ping summary
      - regexp: "(?P<ping_loss>\\d+)% packet loss"
      # Wait for command output to finish, then go to logout
      - regexp: "{{{ V.prompt.Value }}}"
        goto: "Logout"

  - name: "Logout"
    case:
      - send: "exit\n"
        goto: "WaitSshClose"

  - name: "WaitSshClose"
    case:
      # Expect connection to close
      - signal: S_EOF
        result: R_SUCCESS
        log_message: "FSM successfully completed. Model: {{{ V.model.Value }}}, Loopback: {{{ V.loopback_ip.Value }}}, Gateway: {{{ V.gateway.Value }}}, Loss: {{{ V.ping_loss.Value }}}%"
        goto: "End"
```

---

## Testing your state machine

To run this state machine locally against an SSH router target:

```bash
chasm verify juniper_ssh.yaml
read -rs CHASM_PASSWORD && export CHASM_PASSWORD
chasm run --spawn "ssh admin@192.0.2.10" --username admin juniper_ssh.yaml
```

`chasm run` fills the `password` variable from `$CHASM_PASSWORD` (or prompts
for it), which keeps the password off the command line, where other users could
see it.

If you do not have a live router to test against, you can spawn a local mock
script that simulates Junos responses. Create a mock script `mock_juniper.sh`:

```bash
#!/bin/bash
echo "Password:"
read -s pass
echo "admin@router>"
read cmd
echo "admin@router>"
read cmd
# Simulate show version
echo "Hostname: router1"
echo "Model: vmx"
echo "Junos: 21.4R1.12"
echo "admin@router>"
read cmd
# Simulate show system alarms
echo "No alarms currently active"
echo "admin@router>"
read cmd
# Simulate show interfaces lo0
echo "Local: 192.0.2.1"
echo "admin@router>"
read cmd
# Simulate show route
echo "0.0.0.0/0          *[Static/5] 2w3d"
echo "                    > to 198.51.100.1 via ge-0/0/0.0"
echo "admin@router>"
read cmd
# Simulate ping
echo "PING 198.51.100.1 (198.51.100.1): 56 data bytes"
echo "3 packets transmitted, 3 packets received, 0% packet loss"
echo "admin@router>"
read cmd
echo "Connection to router closed."
```

Make it executable (`chmod +x mock_juniper.sh`) and spawn it:

```bash
CHASM_PASSWORD=mock chasm run --spawn ./mock_juniper.sh --username admin \
  juniper_ssh.yaml
```
