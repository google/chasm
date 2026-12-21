# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""chasm-py: the Python engine's command, matching the Go engine's `chasm`.

The commands, flags, output and exit statuses follow `chasm`, so instructions
work with either engine:

    chasm-py run --spawn bash samples/unix_diag.yaml
    chasm-py run --serial /dev/ttyUSB0,115200 show_version.yaml
    chasm-py run login.yaml -- ssh -o "ProxyJump bastion" admin@router
    chasm-py verify samples/*.yaml
    chasm-py convert machine.yaml -t json
    chasm-py dump run.jsonl -o events,vars

It adds a few things of its own: --serial parts may be given in any order,
--connect runs machines over TCP, and the conformance, ports and serve
commands run the conformance suite, list serial ports, and run a machine over
stdin and stdout (for example to emulate a device).

Flag names use snake_case, as in `chasm`; kebab-case spellings work too.
"""

import argparse
from collections.abc import Sequence
import getpass
from importlib import metadata
import logging
import os
import pathlib
import sys
import threading
from typing import TextIO

from chasm import serialport
from chasm import transport as transports
from chasm import views
from chasm.compiled import ValidationError
from chasm.compiled import compile_machine
from chasm.conformance import runner
from chasm.drivers import run as run_machine
from chasm.engine import Execution
from chasm.engine import RunResult
from chasm.load import Format
from chasm.load import LoadError
from chasm.load import dump_message
from chasm.load import load_machine
from chasm.load import parse_message
from chasm.load import read_machine
from chasm.pipeline import Pipeline
from chasm.pipeline import succeeded
from chasm.v1 import chasm_pb2

# Exit statuses, as for `chasm`.
EXIT_OK = 0
EXIT_FAILED = 1  # A machine did not succeed, or a check failed.
EXIT_USAGE = 2  # Bad arguments, or files that do not load or verify.

SERIAL_PARAMS_ENV = "CHASM_SERIAL_PARAMS"
PASSWORD_ENV = "CHASM_PASSWORD"

_RULE = "=" * 40


class UsageError(Exception):
    """Bad arguments or input; exits with EXIT_USAGE."""


def main(argv: Sequence[str] | None = None) -> int:
    """Runs the CLI, returning its exit status."""
    argv = list(sys.argv[1:] if argv is None else argv)
    # Arguments after "--" are a command to run (for `run`), not machines.
    command: list[str] = []
    if "--" in argv:
        i = argv.index("--")
        argv, command = argv[:i], argv[i + 1 :]
    parser = _parser()
    args = parser.parse_args(argv)
    if not getattr(args, "func", None):
        parser.print_help(sys.stderr)
        return EXIT_USAGE
    args.command_argv = command
    if command and args.func is not _cmd_run:
        print("Error: a command after -- is only for run", file=sys.stderr)
        return EXIT_USAGE
    logging.basicConfig(
        level=logging.INFO if args.verbose else logging.WARNING,
        format="%(asctime)s %(message)s",
        stream=sys.stderr,
    )
    try:
        return args.func(args)
    except (UsageError, LoadError, ValidationError, ValueError, OSError) as e:
        print(f"Error: {e}", file=sys.stderr)
        return EXIT_USAGE
    except KeyboardInterrupt:
        return 130


def _flag(name: str) -> list[str]:
    """The option strings for a flag: snake_case, and kebab-case too."""
    names = [f"--{name}"]
    if "_" in name:
        names.append(f"--{name.replace('_', '-')}")
    return names


def _parser() -> argparse.ArgumentParser:
    # -v works before or after the command. The command's copy has no default,
    # so it does not override one given before the command.
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument(
        "-v",
        "--verbose",
        action="store_true",
        default=argparse.SUPPRESS,
        help="enable verbose output",
    )
    parser = argparse.ArgumentParser(
        prog="chasm-py",
        description=(
            "Chasm CLI (Python engine): state machine converter, verifier,"
            " debugger and runner."
        ),
        allow_abbrev=False,
    )
    parser.add_argument(
        "-v", "--verbose", action="store_true", help="enable verbose output"
    )
    sub = parser.add_subparsers(metavar="COMMAND")

    def command(name: str, help_text: str, **kwargs) -> argparse.ArgumentParser:
        return sub.add_parser(
            name,
            help=help_text,
            description=help_text[0].upper() + help_text[1:] + ".",
            allow_abbrev=False,
            parents=[common],
            formatter_class=argparse.RawDescriptionHelpFormatter,
            **kwargs,
        )

    run = command(
        "run",
        "run Chasm machines against a spawned command or a serial port",
        usage="chasm-py run [flags] [machine_files...] [-- command [args...]]",
        epilog=_RUN_EPILOG,
    )
    run.add_argument("machine_files", nargs="*", metavar="machine_files")
    run.add_argument(
        "-s",
        "--spawn",
        metavar="COMMAND",
        help="command to run for device I/O (e.g. 'bash', 'ssh user@host')",
    )
    run.add_argument(
        "--serial",
        metavar="SPEC",
        help="serial port for device I/O: PORT[,BAUD][,FRAMING][,FLOW], in any"
        " order (defaults from $CHASM_SERIAL_PARAMS, or 9600 and 8N1)",
    )
    run.add_argument(
        "--connect",
        metavar="HOST:PORT",
        help="TCP connection for device I/O (chasm-py only)",
    )
    run.add_argument(
        "-m",
        "--machines",
        action="append",
        default=[],
        metavar="FILES",
        help="machine files to run in sequence (also accepted as arguments)",
    )
    run.add_argument(
        "--vars",
        action="append",
        default=[],
        metavar="K=V,...",
        help="machine variables (k1=v1,k2=v2,...)",
    )
    run.add_argument(
        "--var",
        action="append",
        default=[],
        metavar="K=V",
        help="a machine variable (k=v); repeatable, and the value may contain"
        " commas",
    )
    run.add_argument(
        "--username",
        default=os.environ.get("USER") or os.environ.get("USERNAME", ""),
        help="value for machine variables named 'username'",
    )
    run.add_argument(
        "--password",
        default="",
        help="value for machine variables named 'password' (visible to other"
        " users; prefer $CHASM_PASSWORD or --password_file)",
    )
    run.add_argument(
        *_flag("password_file"),
        dest="password_file",
        default="",
        help="file whose first line is the value for machine variables named"
        " 'password'",
    )
    run.add_argument(
        "--nopass",
        action="store_true",
        help="do not prompt for a password if one is needed",
    )
    run.add_argument(
        *_flag("chained_vars"),
        dest="chained_vars",
        action="append",
        default=[],
        metavar="NAMES",
        help="comma-separated variable names to pass from each machine to the"
        " next",
    )
    run.add_argument(
        "-c",
        *_flag("continue_on_errs"),
        dest="continue_on_errs",
        action="store_true",
        help="run subsequent machines after a machine does not succeed",
    )
    run.add_argument(
        "-o",
        "--output",
        action="append",
        default=[],
        metavar="VIEWS",
        help="views to display on completion (events, buffer, result, vars,"
        " mermaid, raw, all)",
    )
    run.add_argument(
        "--stream",
        action="append",
        default=[],
        metavar="VIEWS",
        help="views to stream live during the run (events, buffer, all)",
    )
    run.add_argument(
        "--save",
        metavar="FILE",
        help="save the run (each machine's history, secrets redacted) to a"
        " file, for chasm dump",
    )
    run.set_defaults(func=_cmd_run)

    verify = command(
        "verify",
        "verify that Chasm machines build and validate correctly",
        aliases=["validate"],
    )
    verify.add_argument("files", nargs="+", metavar="machine_file")
    verify.set_defaults(func=_cmd_verify)

    convert = command(
        "convert",
        "convert Chasm machines and histories between YAML, JSON and Protobuf"
        " formats",
    )
    convert.add_argument("input", nargs="?", default="-", metavar="input_file")
    convert.add_argument(
        "-t",
        "--to",
        default="proto",
        help="target format (proto/textproto, json, yaml, binary/bin)",
    )
    convert.add_argument(
        "--type",
        default="",
        help="explicit message type (machine, history); auto-detected if unset",
    )
    convert.add_argument(
        "-o", "--output", default="", help="output file (defaults to stdout)"
    )
    convert.set_defaults(func=_cmd_convert)

    dump = command(
        "dump",
        "show a debugging dump of a machine, a run history or a saved run",
        epilog=_DUMP_EPILOG,
    )
    dump.add_argument("input", nargs="?", default="-", metavar="input_file")
    dump.add_argument(
        "-o",
        "--output",
        action="append",
        default=[],
        metavar="VIEWS",
        help="views to display (events, buffer, result, vars, mermaid, raw,"
        " all)",
    )
    dump.add_argument(
        *_flag("out_file"),
        dest="out_file",
        default="",
        help="write the dump to a file instead of stdout",
    )
    dump.set_defaults(func=_cmd_dump)

    version = command("version", "print the chasm-py version")
    version.set_defaults(func=_cmd_version)

    conformance = command(
        "conformance",
        "run the conformance suite against this engine (chasm-py only)",
    )
    conformance.add_argument(
        "--cases",
        type=pathlib.Path,
        help="the cases directory (default: spec/conformance/cases, found"
        " from the current directory upwards)",
    )
    conformance.add_argument(
        *_flag("known_failures"),
        dest="known_failures",
        type=pathlib.Path,
        help="a KnownFailures textproto of cases expected to fail",
    )
    conformance.add_argument(
        "-l", "--list", action="store_true", help="list every case's outcome"
    )
    conformance.set_defaults(func=_cmd_conformance)

    ports = command("ports", "list local serial ports (chasm-py only)")
    ports.set_defaults(func=_cmd_ports)

    serve = command(
        "serve",
        "run a machine over stdin and stdout, for example to emulate a device"
        " for --spawn (chasm-py only)",
    )
    serve.add_argument("file", metavar="machine_file")
    serve.add_argument("--var", action="append", default=[], metavar="K=V")
    serve.set_defaults(func=_cmd_serve)
    return parser


_RUN_EPILOG = """\
Runs one or more machines in sequence against a command run on a local
pseudo-terminal (--spawn, or a command after --), a serial port (--serial) or a
TCP connection (--connect).

--serial takes the port, and optionally the baud rate, framing (data bits,
parity N/E/O/M/S, stop bits; for example 7E1) and flow control (rtscts, dsrdtr
or xonxoff), in any order. Only the port is required. $CHASM_SERIAL_PARAMS can
set different defaults (for example 115200,7E1).

Variables named "username" and "password" are filled from --username (default
$USER) and the password if they have no value. The password is taken from
--password, --password_file or $CHASM_PASSWORD, in that order, or prompted for.

The exit status is 0 if every machine succeeded (ended with R_SUCCESS, or
reached End without a result), 1 if a machine did not succeed, and 2 for usage
or load errors. Ctrl-C cancels the running machine (S_CANCEL) and shows the
results so far.

examples:
  chasm-py run --spawn bash samples/unix_diag.yaml
  chasm-py run --serial /dev/ttyUSB0 samples/cisco_show_version.yaml
  chasm-py run --serial 115200,7E1,/dev/ttyUSB0 samples/cisco_show_version.yaml
  chasm-py run --spawn "ssh admin@192.0.2.1" samples/cisco_show_version.yaml
  chasm-py run --spawn bash --chained_vars os,kernel \\
      samples/chain_m1.yaml samples/chain_m2.yaml
"""

_DUMP_EPILOG = """\
views (-o/--output, comma-separated or repeated):
  events   chronological event stream: state changes, case matches and logs
  buffer   raw device buffer captured during the run
  result   final result and result message
  vars     variables and their values (secret values redacted)
  mermaid  Mermaid state diagram of states and transitions
  raw      the Protobuf text of the input (not redacted)
  all      all views except raw
The default views are result, vars and events.

examples:
  chasm-py dump machine.yaml -o mermaid
  chasm-py run --spawn bash --save run.jsonl machine.yaml
  chasm-py dump run.jsonl -o all
"""


def _split(values: Sequence[str]) -> list[str]:
    """Splits comma-separated values, trimming and dropping empty entries."""
    return [p.strip() for v in values for p in v.split(",") if p.strip()]


# run.


def _cmd_run(args: argparse.Namespace) -> int:
    output_views = views.parse_views(args.output)
    stream = set(_split(args.stream))
    unknown = stream - {"events", "buffer", "all"}
    if unknown:
        raise UsageError(
            f"unknown stream view {sorted(unknown)[0]!r} (expected events,"
            " buffer or all)"
        )
    stream_events = bool(stream & {"events", "all"})
    stream_buffer = bool(stream & {"buffer", "all"})

    target_args = [
        args.spawn,
        args.serial,
        args.connect,
        args.command_argv or None,
    ]
    given = sum(1 for t in target_args if t)
    if given > 1:
        raise UsageError(
            "--spawn, --serial, --connect and a command after -- are mutually"
            " exclusive"
        )
    if given == 0:
        raise UsageError(
            "one of --spawn, --serial, --connect or a command after -- must be"
            " specified"
        )

    files = _split(args.machines) + _split(args.machine_files)
    if not files:
        raise UsageError(
            "at least one machine file must be given, as an argument or with"
            " --machines"
        )
    machines = []
    for f in files:
        try:
            machines.append(read_machine(f))
        except LoadError as e:
            raise UsageError(f"failed to load machine from {f!r}: {e}") from e

    chained = set(_split(args.chained_vars))
    # Check the chaining rules before variables set initial values.
    Pipeline(machines, chained_vars=chained)
    _apply_variables(machines, args)
    compiled = []
    for m in machines:
        try:
            compiled.append(compile_machine(m))
        except ValidationError as e:
            raise UsageError(
                f"machine {m.name!r} failed verification: {e}"
            ) from e
    pipeline = Pipeline(
        compiled,
        chained_vars=chained,
        on_error="continue" if args.continue_on_errs else "halt",
        check_chaining=False,
    )

    target = _open_target(args)
    out = sys.stdout
    histories: list[chasm_pb2.History] = []
    stream_out = _RedactingWriter(out) if stream_buffer else None
    declared_secrets = {
        v.value
        for m in compiled
        for v in m.variables.values()
        if v.secret and v.value
    }

    def on_start(m) -> None:
        out.write(f"{_RULE}\n  STARTING MACHINE [{m.name}]\n{_RULE}\n")
        out.flush()

    def on_result(m, res: RunResult) -> None:
        if stream_out is not None:
            stream_out.flush()
        histories.append(res.history)
        if not succeeded(res) and not args.continue_on_errs:
            out.write(
                f'Machine "{m.name}" ended with result {res.result.name}.'
                " Stopping.\n"
            )

    def on_receive(data: bytes, exe: Execution) -> None:
        stream_out.write(
            data.decode("utf-8", "replace"),
            declared_secrets | set(exe.secret_values()),
        )

    def on_event(event: chasm_pb2.Event) -> None:
        out.write(views.format_event(event))
        out.flush()

    try:
        results = pipeline.run(
            target,
            cancel=threading.Event(),
            on_event=on_event if stream_events else None,
            on_start=on_start,
            on_result=on_result,
            on_receive=on_receive if stream_out is not None else None,
        )
    finally:
        target.close()
    if args.save:
        views.save_run(args.save, histories)
    views.render_histories(out, histories, output_views)
    out.flush()
    ok = len(results) == len(compiled) and all(succeeded(r) for r in results)
    if not ok:
        print("Error: not every machine succeeded", file=sys.stderr)
    return EXIT_OK if ok else EXIT_FAILED


def _apply_variables(
    machines: list[chasm_pb2.Machine], args: argparse.Namespace
) -> None:
    """Sets variables from --username, --vars, --var and the password."""

    def declared(name: str) -> list[chasm_pb2.Variable]:
        return [
            v for m in machines for v in m.parameters.variable if v.name == name
        ]

    for v in declared("username"):
        if not v.value:
            v.value = args.username
    for pair in _split(args.vars) + list(args.var):
        name, sep, value = pair.partition("=")
        if not sep:
            raise UsageError(f"invalid variable {pair!r}: expected key=value")
        targets = declared(name)
        if not targets:
            raise UsageError(
                f"variable {name!r} is not declared by any machine"
            )
        for v in targets:
            v.value = value

    need_password = any(not v.value for v in declared("password"))
    password = _password_from_options(args)
    if need_password and not password and not args.nopass:
        password = _prompt_password()
    if password:
        for v in declared("password"):
            if not v.value:
                v.value = password


def _password_from_options(args: argparse.Namespace) -> str:
    """The password from --password, --password_file or $CHASM_PASSWORD."""
    if args.password and args.password_file:
        raise UsageError(
            "--password and --password_file are mutually exclusive"
        )
    if args.password:
        print(
            "warning: --password is visible to other users (e.g. in ps and"
            " shell history); prefer $CHASM_PASSWORD or --password_file",
            file=sys.stderr,
        )
        return args.password
    if args.password_file:
        try:
            text = pathlib.Path(args.password_file).read_text()
        except OSError as e:
            raise UsageError(f"failed to read --password_file: {e}") from e
        return text.split("\n", 1)[0].rstrip("\r")
    return os.environ.get(PASSWORD_ENV, "")


def _prompt_password() -> str:
    """Prompts for the password: without echo on a terminal, else a line."""
    prompt = "Machine requires a password. Enter password: "
    if sys.stdin.isatty():
        return getpass.getpass(prompt)
    sys.stderr.write(prompt)
    sys.stderr.flush()
    line = sys.stdin.readline()
    sys.stderr.write("\n")
    return line.rstrip("\r\n")


def _open_target(args: argparse.Namespace) -> transports.Transport:
    if args.command_argv:
        return transports.spawn(args.command_argv)
    if args.spawn:
        return transports.spawn(args.spawn)
    if args.serial:
        spec = serialport.parse_serial_spec(
            args.serial, os.environ.get(SERIAL_PARAMS_ENV, "")
        )
        return serialport.open_serial(spec)
    host, sep, port = args.connect.rpartition(":")
    if not sep or not host or not port.isdigit():
        raise UsageError(f"--connect needs HOST:PORT: {args.connect!r}")
    return transports.connect(host.strip("[]"), int(port))


class _RedactingWriter:
    """Writes device output with secret values replaced.

    A secret may be split across writes, so output that ends with the start of
    a secret is held back until the next write (or flush) shows whether the
    secret follows.
    """

    def __init__(self, out: TextIO):
        self._out = out
        self._pending = ""
        self._secrets: list[str] = []

    def write(self, text: str, secrets: set[str]) -> None:
        self._secrets = sorted((s for s in secrets if s), key=len, reverse=True)
        text = self._pending + text
        for secret in self._secrets:
            text = text.replace(secret, views.REDACTED)
        hold = _held_back(text, self._secrets)
        self._pending = text[len(text) - hold :]
        self._out.write(text[: len(text) - hold])
        self._out.flush()

    def flush(self) -> None:
        text = self._pending
        for secret in self._secrets:
            text = text.replace(secret, views.REDACTED)
        self._out.write(text)
        self._out.flush()
        self._pending = ""


def _held_back(text: str, secrets: list[str]) -> int:
    """The length of the longest suffix of text that starts a secret."""
    longest = 0
    for secret in secrets:
        for n in range(min(len(secret) - 1, len(text)), longest, -1):
            if text.endswith(secret[:n]):
                longest = n
                break
    return longest


# verify, convert, dump, version.


def _cmd_verify(args: argparse.Namespace) -> int:
    failed = 0
    for path in args.files:
        try:
            m = read_machine(path)
        except LoadError as e:
            print(f"✗ {path}: failed to load machine: {e}", file=sys.stderr)
            failed += 1
            continue
        try:
            compiled = compile_machine(m)
        except ValidationError as e:
            print(
                f'✗ {path} ("{m.name}"): verification failed: {e}',
                file=sys.stderr,
            )
            failed += 1
            continue
        print(
            f'✓ {path}: Machine "{m.name}" verified successfully'
            f" ({len(compiled.states)} states,"
            f" {len(compiled.variables)} variables)"
        )
    if failed:
        raise UsageError(f"{failed} machine(s) failed verification")
    return EXIT_OK


_CONVERT_FORMATS = {
    "proto": Format.TEXTPROTO,
    "textproto": Format.TEXTPROTO,
    "json": Format.JSON,
    "yaml": Format.YAML,
    "binary": Format.BINARY,
    "bin": Format.BINARY,
}


def _cmd_convert(args: argparse.Namespace) -> int:
    fmt = _CONVERT_FORMATS.get(args.to.lower())
    if fmt is None:
        raise UsageError(
            f"unsupported --to {args.to!r} (expected proto/textproto, json,"
            " yaml or binary/bin)"
        )
    data = _read_input(args.input)
    kind = args.type.lower()
    if kind == "machine":
        msg = parse_message(data, chasm_pb2.Machine, path=args.input)
    elif kind == "history":
        msg = parse_message(data, chasm_pb2.History, path=args.input)
    elif kind == "":
        try:
            histories = views.parse_run(data)
        except ValueError:
            histories = []
        if len(histories) > 1:
            raise UsageError(
                f"{args.input!r} is a saved run of {len(histories)} histories;"
                " use chasm-py dump, or convert one history at a time"
            )
        msg = _decode_any(data, args.input)
    else:
        raise UsageError(
            f"unsupported --type {args.type!r} (expected machine or history)"
        )
    formatted = dump_message(msg, fmt).rstrip(b"\n")
    if args.output:
        pathlib.Path(args.output).write_bytes(formatted)
        if args.verbose:
            print(f"Converted {args.input} successfully to {args.output!r}")
    else:
        sys.stdout.flush()
        sys.stdout.buffer.write(formatted + b"\n")
        sys.stdout.buffer.flush()
    return EXIT_OK


def _cmd_dump(args: argparse.Namespace) -> int:
    selected = views.parse_views(args.output)
    data = _read_input(args.input)

    def render(out: TextIO) -> None:
        # A saved run (one History per line) is tried first, as the YAML
        # loader would otherwise read it as one document.
        try:
            histories = views.parse_run(data)
        except ValueError:
            msg = _decode_any(data, args.input)
            if isinstance(msg, chasm_pb2.History):
                views.render_histories(out, [msg], selected)
            else:
                views.render_machine(out, msg, selected)
        else:
            views.render_histories(out, histories, selected)

    if args.out_file:
        with open(args.out_file, "w", encoding="utf-8") as f:
            render(f)
    else:
        render(sys.stdout)
    return EXIT_OK


def _decode_any(
    data: bytes, path: str
) -> chasm_pb2.Machine | chasm_pb2.History:
    """Decodes a Machine, or failing that a History."""
    try:
        return parse_message(data, chasm_pb2.Machine, path=path)
    except LoadError as machine_error:
        try:
            return parse_message(data, chasm_pb2.History, path=path)
        except LoadError:
            raise LoadError(f"{machine_error} (also not a History)") from None


def _read_input(path: str) -> bytes:
    if path in ("", "-"):
        return sys.stdin.buffer.read()
    try:
        return pathlib.Path(path).read_bytes()
    except OSError as e:
        raise UsageError(f"failed to read {path!r}: {e}") from e


def _cmd_version(args: argparse.Namespace) -> int:
    del args  # Unused.
    try:
        version = metadata.version("chasm-engine")
    except metadata.PackageNotFoundError:
        version = "(development)"
    print(f"chasm-py {version}")
    return EXIT_OK


# conformance, ports, serve (chasm-py only).


def _cmd_conformance(args: argparse.Namespace) -> int:
    cases_dir = args.cases or _find_cases()
    if cases_dir is None:
        raise UsageError(
            "cannot find spec/conformance/cases; give its path with --cases"
        )
    known = (
        runner.load_known_failures(args.known_failures)
        if args.known_failures
        else {}
    )
    counts = {"pass": 0, "fail": 0, "known": 0}
    for loaded in runner.load_cases(cases_dir):
        name = loaded.case.name
        failures = runner.run_case(loaded.case)
        if name in known:
            if failures:
                counts["known"] += 1
                if args.list:
                    print(f"KNOWN {name}: {known[name]}")
                continue
            failures = [
                f"passed, but is listed as a known failure ({known[name]})"
            ]
        if failures:
            counts["fail"] += 1
            print(f"FAIL  {name}")
            for f in failures:
                print(f"        {f}")
        else:
            counts["pass"] += 1
            if args.list:
                print(f"PASS  {name}")
    print(
        f"{counts['pass']} passed, {counts['fail']} failed,"
        f" {counts['known']} known failures"
    )
    return EXIT_OK if counts["fail"] == 0 else EXIT_FAILED


def _find_cases() -> pathlib.Path | None:
    for parent in [pathlib.Path.cwd(), *pathlib.Path.cwd().parents]:
        candidate = parent / "spec" / "conformance" / "cases"
        if candidate.is_dir():
            return candidate
    return None


def _cmd_ports(args: argparse.Namespace) -> int:
    del args  # Unused.
    ports = serialport.list_serial_ports()
    if not ports:
        print("No serial ports found.")
    for device, description in ports:
        print(f"{device}\t{description}")
    return EXIT_OK


def _cmd_serve(args: argparse.Namespace) -> int:
    # The machine's output is the device's output: log nothing, as stderr is
    # often the same terminal.
    logging.disable(logging.CRITICAL)
    machine = load_machine(args.file)
    variables = {}
    for pair in args.var:
        name, sep, value = pair.partition("=")
        if not sep:
            raise UsageError(f"invalid variable {pair!r}: expected key=value")
        variables[name] = value
    res = run_machine(
        machine,
        transports.from_files(sys.stdin.fileno(), sys.stdout.fileno()),
        variables=variables,
    )
    return EXIT_OK if succeeded(res) else EXIT_FAILED
