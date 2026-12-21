# Chasm for Python

`chasm-engine` is the Python engine for [Chasm](https://github.com/google/chasm),
the declarative CLI host automation state machine. It implements the
[Chasm specification](https://github.com/google/chasm/blob/main/spec/chasm_specification.md)
and is verified against the language-neutral
[conformance suite](https://github.com/google/chasm/tree/main/spec/conformance).

> **Status:** early development. The engine passes the whole conformance
> suite, and runs machines over local processes, TCP connections and serial
> ports, from Python or the `chasm-py` command.

## Installation

Requires Python 3.10 or later:

```bash
pip install chasm-engine          # Core engine and chasm-py CLI
pip install "chasm-engine[re2]"   # Optional: RE2 regular expressions
```

Or from a clone of the repository:

```bash
pip install ./python
pip install "./python[re2]"
```

## The chasm-py command

`chasm-py` follows the Go engine's `chasm` command: the same commands, flags,
output and exit statuses, so instructions work with either engine. It runs
machines in turn against a local process, a serial port or a TCP connection,
passing chosen variables from one to the next:

```bash
# A local shell, and a pipeline that chains harvested variables.
chasm-py run --spawn bash samples/unix_diag.yaml
chasm-py run --spawn bash --chained_vars os,kernel \
    samples/chain_m1.yaml samples/chain_m2.yaml

# A device over SSH (the command may follow --), a serial console (9600 8N1
# by default), or a TCP port.
chasm-py run samples/cisco_show_version.yaml -- ssh admin@192.0.2.1
chasm-py run --serial /dev/ttyUSB0,115200 samples/cisco_show_version.yaml
chasm-py run --connect cons1.lab:7001 samples/cisco_show_version.yaml
```

A serial spec gives the port, and optionally the baud rate, framing (such as
`7E1`) and flow control (`rtscts`, `dsrdtr` or `xonxoff`), in any order; only
the port is required. `$CHASM_SERIAL_PARAMS` sets other defaults, for example
`115200,7E1`. `chasm-py ports` lists the local serial ports.

Variables are set with `--var name=value` (repeatable) or `--vars a=1,b=2`. An
empty `username` variable takes `--username` (default `$USER`), and an empty
`password` variable takes `--password`, `--password_file` or
`$CHASM_PASSWORD`, or is prompted for unless you pass `--nopass`.

When the machines end, `chasm-py run` shows the result, variables and events
of each (choose views with `-o`: `events`, `buffer`, `result`, `vars`,
`mermaid`, `raw` or `all`). `--stream buffer` shows the device's output as it
arrives and `--stream events` the events, both with secrets redacted.
`--save run.jsonl` saves the run for `chasm-py dump run.jsonl` (or the Go
`chasm dump`). The exit status is 0 if every machine succeeded (`R_SUCCESS`, or
End without a result), 1 if one did not, and 2 for usage or load errors.

The other commands are `verify` (check machine files), `convert` (machines and
histories between YAML, JSON, textproto and binary) and `dump` (views of a
machine, history or saved run), as in `chasm`. `chasm-py` adds `conformance`
(run the conformance suite), `ports`, `serve` (run a machine over stdin and
stdout) and `--connect`.

### Trying it without a device

[examples/mockdevice](https://github.com/google/chasm/tree/main/python/examples/mockdevice)
has mock devices, which are Chasm machines themselves, run with `chasm-py serve`.
From this directory:

```bash
chasm-py run ../samples/cisco_show_version.yaml --nopass --stream buffer \
    -- chasm-py serve examples/mockdevice/cisco.yaml
chasm-py run ../samples/resilience_demo.yaml \
    -- chasm-py serve examples/mockdevice/flaky.yaml
```

## Loading a machine

Machines load from YAML, JSON, textproto or binary proto, and are validated
against the specification:

```python
import chasm

machine = chasm.load_machine("samples/unix_diag.yaml")
print(machine.name, [s.name for s in machine.state])

# Machines are the generated protobuf messages of the schema (spec/proto).
m = chasm.pb.Machine(name="demo")
print(chasm.dump_machine(m, "yaml").decode())
```

## Running a machine

Run a machine over a transport. It runs until it reaches End, and returns the
result, the final variable values and a history with secrets redacted:

```python
import chasm

machine = chasm.load_machine("samples/unix_diag.yaml")
with chasm.transport.spawn("bash") as t:
    result = chasm.run(machine, t)
print(result.result.name, result.variables)
```

`spawn` runs any command on a pseudo-terminal (for example
`"ssh admin@router"`), `chasm.transport.connect(host, port)` opens a TCP
connection, and `chasm.open_serial` opens a serial port. A serial spec lists
the port, baud rate, line options and flow control, in any order; only the
port is required (the defaults are 9600, 8N1 and no flow control):

```python
with chasm.open_serial("/dev/ttyUSB0,115200") as t:
    result = chasm.run(machine, t, variables={"username": "admin"})
```

`chasm.Pipeline` runs several machines in turn on one transport, passing
chosen variables forward, and `chasm.run_async` runs a machine over asyncio
streams. Setting a `cancel` event, or pressing Ctrl-C, cancels a machine
(S_CANCEL).

`chasm.testing.DualHarness` runs a machine against a mock device machine in
memory, on virtual time (spec section 8.1), which makes fast, deterministic
tests of machine definitions:

```python
from chasm.testing import DualHarness

client, device = DualHarness(
    chasm.load_machine("samples/cisco_show_version.yaml"),
    chasm.load_machine("examples/mockdevice/cisco.yaml"),
    client_variables={"username": "admin", "password": "hunter2"},
).run()
assert client.variables["model"] == "WS-C2960-24TT-L"
```

The engine itself does no I/O: `chasm.Execution` is fed the data received from
the device and the current time, and returns the data to send, so it can be
embedded in any event loop.

## Conformance

The tests run every case in
[spec/conformance](https://github.com/google/chasm/tree/main/spec/conformance)
against the engine. Cases the engine does not yet pass are listed, with reasons,
in
[tests/conformance/known_failures.txtpb](https://github.com/google/chasm/blob/main/python/tests/conformance/known_failures.txtpb).
There are none.

## Development

The protobuf code is generated from `spec/proto` when the package is built (see
`hatch_build.py`), and is not checked in. From a clone of the repository:

```bash
cd python
python -m venv .venv && . .venv/bin/activate
pip install -e ".[dev]"   # Generates src/chasm/**/*_pb2.py (git-ignored)
python -m pytest
ruff check . && ruff format --check .
```

Rebuild (`pip install -e .`) after changing the schema.
