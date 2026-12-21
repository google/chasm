# Chasm: Declarative CLI Host Automation State Machine

Chasm is a transport-agnostic, declarative finite state machine (FSM) engine
designed to automate text-based command-line interface (CLI) interactions over
network elements, terminal shells, and remote consoles.

---

## The problem: CLI automation toil

Network engineers and automation teams frequently automate interactive CLI
sessions over SSH, Telnet, or serial TTY lines. Traditionally, this relies on
one of two brittle approaches:

1. **Script-heavy Expect scripts:** Imperative scripts with nested conditional
   blocks that are difficult to maintain, lack structured auditing, and break
   when CLI prompts change slightly.
2. **Compiled, monolithic code:** Custom Go or Python scripts embedding inline
   regular expressions, forcing engineers to modify and recompile application
   code whenever a device vendor updates CLI prompts or timing delays.

This approach creates significant operational toil, brittle automation
pipelines, and poor debuggability when network operations fail at scale.

---

## The solution: Declarative CLI state machines

Chasm decouples automation logic from transport streams. Instead of writing
imperative scripts, you declare your automation workflow in a standard YAML or
JSON machine definition:

```yaml
name: "cisco-show-version"
description: "Logs into a Cisco device, runs show version, and harvests system attributes."
version: "1.0"

parameters:
  start_state: "Start"
  default_timeout_ms: 10000
  variable:
    - name: "username"
      value: ""
    - name: "password"
      value: ""
      secret: true
    - name: "model"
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
      - regexp: "#"
        send: "show version\n"
        goto: "ShowVersion"

  - name: "ShowVersion"
    case:
      - regexp: 'Cisco (?P<model>\S+) .* bytes of memory'
      - regexp: "#"
        log_message: "Harvested Model: {{{ V.model.Value }}}"
        result: R_SUCCESS
        goto: "End"
```

---

## What Chasm can do

* **Declarative and human-readable:** Define FSM states, regular expressions,
  and actions in clean YAML or JSON files without compiling code.
* **Transport-agnostic:** Executes seamlessly over SSH sessions, serial lines,
  PTYs, or local shell processes.
* **Automatic variable harvesting:** Harvest device attributes (such as
  hostnames, MAC addresses, or software versions) into runtime variables using
  named regex capture groups.
* **Resilience and error handling:** Manage device timeouts (`S_TIMEOUT`),
  stream closures (`S_EOF`), and prompt retries cleanly without crashing
  automation pipelines.
* **Multi-machine pipelines and variable chaining:** Run multiple machine
  definitions sequentially over the same transport session, passing harvested
  variables forward.
* **Built-in secret redaction:** Automatically sanitizes sensitive data
  (passwords, session tokens) in audit history logs and debug traces.

---

## Quickstart: Install and run Chasm

### Try it now in your browser

Want to see Chasm in action without installing anything? Open the
[live Chasm web demo](https://google.github.io/chasm/) (powered by the
TypeScript engine):

* **No hardware handy:** Leave **Connection Mode** set to **Mock Device**,
  select **Cisco Version Fetch**, click **Simulate Cisco Success Path**, and
  hit **Start Machine** to watch the state transitions, buffer trace, and
  harvested variables in real time.
* **Got a Cisco or Juniper console nearby?** In Chrome or Edge, plug in a
  USB-to-serial console adapter, switch **Connection Mode** to **WebSerial
  API**, pick one of the built-in Cisco or Juniper machines (or edit the JSON
  live), and click **Start Machine** to talk directly to the device from your
  browser. For multi-step Juniper workflows, try the
  [compact multi-machine runner](https://google.github.io/chasm/compact.html).

### Prerequisites

* Go 1.23 or higher.

### Install the CLI

Install the `chasm` command-line tool:

```bash
go install github.com/google/chasm/go/cmd/chasm@latest
```

Or build it from a clone of the repository (the Go module is in the `go/`
directory):

```bash
git clone https://github.com/google/chasm.git
cd chasm
(cd go && go build -o ../bin/chasm ./cmd/chasm)
```

The examples below assume `chasm` is on your `PATH`; with a local build, use
`bin/chasm`. Run `chasm help` for the full command and flag reference:

* `chasm run`: Run machines against a spawned command or a serial port.
* `chasm verify`: Check that machine definitions are valid.
* `chasm dump`: Show a machine (for example as a Mermaid state diagram), or the
  history of a run.
* `chasm convert`: Convert machines and histories between YAML, JSON and
  Protobuf formats.

> **Python:** a Python engine,
> [`chasm-engine`](https://pypi.org/project/chasm-engine/) (PyPI placeholder),
> is in the `python/` directory.
> It requires Python 3.10 or later, passes the same conformance suite, and has
> its own CLI, `chasm-py`, which also opens serial ports directly:
>
> ```bash
> pip install ./python
> chasm-py run --spawn bash samples/unix_diag.yaml
> chasm-py run --serial /dev/ttyUSB0,9600,8N1 samples/cisco_show_version.yaml
> ```
>
> See [python/README.md](python/README.md).
>
> **TypeScript:** a zero-dependency TypeScript engine,
> [`chasm-engine`](https://www.npmjs.com/package/chasm-engine) (npm
> placeholder), is in the `typescript/` directory. It requires Node.js 20 or
> later, runs in both
> Node.js and browsers (including over the Web Serial API), and passes the same
> conformance suite:
>
> ```bash
> (cd typescript && npm install && npm test)
> ```
>
> See [typescript/README.md](typescript/README.md).

### Run a sample machine against your local shell

Execute the provided UNIX diagnostic sample against a local `bash` process:

```bash
chasm run --spawn bash samples/unix_diag.yaml
```

`chasm run` exits with status 0 if every machine succeeded, 1 if a machine did
not succeed, and 2 for usage or load errors. Add `--save run.jsonl` to keep the
run's history for `chasm dump run.jsonl`.

### Run a multi-machine pipeline with variable chaining

Pass harvested variables forward across machine definitions over a single `bash`
stream:

```bash
chasm run --spawn bash --chained_vars os,kernel \
  samples/chain_m1.yaml samples/chain_m2.yaml
```

### Connect to a local serial console port

Automate hardware routers or switch consoles over USB serial adapters
(`/dev/ttyUSB0` or `/dev/ttyS0`) with `--serial`. It takes the port, baud rate
and framing as comma-separated parts in any order; only the port is required.
The baud rate defaults to 9600 and the framing to 8N1:

```bash
# 9600 8N1:
chasm run --serial /dev/ttyUSB0 samples/cisco_show_version.yaml

# 115200 7E1 (the parts may be in any order, e.g. 7E1,115200,/dev/ttyUSB0):
chasm run --serial /dev/ttyUSB0,115200,7E1 samples/cisco_show_version.yaml
```

To change the defaults, set `CHASM_SERIAL_PARAMS` to a baud rate and framing,
for example `export CHASM_SERIAL_PARAMS=115200` if your consoles all run at
115200.

You can also spawn a serial terminal program, such as `picocom` or `tio`:

```bash
chasm run --spawn "picocom -q -b 9600 /dev/ttyUSB0" samples/cisco_show_version.yaml
```

---

## Repository layout

Chasm is organized as a spec-first repository: the language-neutral
specification and schema sit at the root, and each engine implementation lives
in its own language directory.

* `spec/`: The language-neutral definition of Chasm.
  * `spec/chasm_specification.md`: The formal Chasm specification.
  * `spec/proto/chasm/v1/chasm.proto`: The Protobuf schema.
  * `spec/conformance/`: The language-neutral conformance suite that every
    engine must pass.
  * `spec/CHANGELOG.md`: Changes to the specification and schema.
* `docs/`: Guides.
  * `docs/authoring_guide.md`: Tutorial guide for writing machine definitions.
  * `docs/porting_guide.md`: Architectural guide for building Chasm engines in other languages.
  * `docs/codelab_juniper_ssh.md`: Step-by-step Juniper SSH automation codelab.
* `samples/`: Ready-to-run YAML machine definitions.
* `go/`: The reference Go engine (module `github.com/google/chasm/go`).
  * `go/chasm/`: The FSM execution engine.
  * `go/cmd/chasm/`: The `chasm` command-line tool (implemented in
    `go/internal/cli/`).
  * `go/conformance/`: The Go runner for the conformance suite.
  * `go/proto/`: Go code generated from `spec/proto`.
  * `go/examples/mockdevice/`: Mock devices for trying the samples locally.
* `python/`: The Python engine (package `chasm-engine`).
  * `python/src/chasm/`: The FSM execution engine.
  * `python/src/chasm/cli.py`: The `chasm-py` CLI.
  * `python/src/chasm/conformance/`: The Python runner for the conformance
    suite.
  * `python/examples/mockdevice/`: Mock devices, as Chasm machines.
  * `python/tests/`: Unit tests, and the conformance suite test.
* `typescript/`: The TypeScript engine (package `chasm-engine`).
  * `typescript/src/`: The zero-dependency FSM execution engine, virtual clock,
    Mustache renderer, and transports (including WebSerial).
  * `typescript/tests/`: Unit tests, and the conformance suite runner.
  * `typescript/examples/web/`: Interactive browser IDE and compact multi-machine
    WebSerial runner demo.
  * `typescript/docs/TS-API.md`: TypeScript library API reference.
* `buf.yaml`, `buf.gen.yaml`: Protobuf lint and code generation configuration.
* `.github/workflows/`: Continuous integration checks.

---

## Documentation and community

* To learn how to author custom state machines, see the
  [authoring guide](docs/authoring_guide.md).
* To build your first real-world SSH automation machine, walk through the
  [Juniper SSH automation codelab](docs/codelab_juniper_ssh.md).
* To understand engine internals and porting rules, see the
  [porting guide](docs/porting_guide.md).
* To read the formal specification, see the
  [Chasm specification](spec/chasm_specification.md).
* To verify an engine against the specification, see
  [Conformance verification](docs/porting_guide.md#7-conformance-verification)
  in the porting guide.
* To contribute to the project, see [CONTRIBUTING.md](CONTRIBUTING.md).

---

## License

Chasm is licensed under the [Apache 2.0 License](LICENSE).

## Disclaimer

This is not an officially supported Google product.

The original idea, specification, design, and Go implementation of Chasm was
made by real network engineers, pre-AI. We have incorporated AI since, for
language ports, repo management, and fixes/enhancements.
