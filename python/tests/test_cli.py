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

"""Tests for the chasm-py CLI, which follows the Go engine's chasm command."""

import io
import json
import pathlib
import shutil
import sys

import pytest

from chasm import cli
from chasm.serialport import SerialSpec
from chasm.serialport import parse_serial_spec

_EXAMPLES = pathlib.Path(__file__).resolve().parents[1] / "examples"
_POSIX = pytest.mark.skipif(sys.platform == "win32", reason="needs a POSIX pty")


def _serve(name: str) -> list[str]:
    """A command running a mock device machine."""
    path = _EXAMPLES / "mockdevice" / f"{name}.yaml"
    return [sys.executable, "-m", "chasm", "serve", str(path)]


def _write(tmp_path, name: str, text: str) -> str:
    path = tmp_path / name
    path.write_text(text)
    return str(path)


@_POSIX
def test_run_against_spawned_mock(samples_dir, tmp_path, capsys, monkeypatch):
    monkeypatch.setenv("CHASM_PASSWORD", "hunter2")
    save = tmp_path / "run.jsonl"
    status = cli.main(
        [
            "run",
            str(samples_dir / "cisco_show_version.yaml"),
            "--username",
            "admin",
            "--save",
            str(save),
            "-o",
            "result,vars",
            "--",
            *_serve("cisco"),
        ]
    )
    out = capsys.readouterr().out
    assert status == cli.EXIT_OK, out
    assert "  STARTING MACHINE [cisco-show-version]" in out
    assert "Result: R_SUCCESS" in out
    assert "  version: 15.0(2)SE4" in out
    assert "  password: <secret_redacted>" in out
    assert "=== Events:" not in out  # Not a selected view.
    assert "hunter2" not in out
    # The saved run is JSON Lines that `dump` reads back.
    lines = save.read_text().splitlines()
    assert len(lines) == 1 and "hunter2" not in lines[0]
    assert json.loads(lines[0])["machine"]["name"] == "cisco-show-version"
    assert cli.main(["dump", str(save), "-o", "result,events"]) == cli.EXIT_OK
    dumped = capsys.readouterr().out
    assert "Result: R_SUCCESS" in dumped
    assert 'Entered state "Version"' in dumped


@_POSIX
def test_stream_buffer_redacts_secrets(samples_dir, tmp_path, capsys):
    password_file = _write(tmp_path, "pw", "hunter2\n")
    status = cli.main(
        [
            "run",
            "-m",
            str(samples_dir / "cisco_show_version.yaml"),
            "--password-file",  # Kebab-case works too.
            password_file,
            "--stream",
            "buffer",
            "-o",
            "result",
            "--",
            *_serve("cisco"),
        ]
    )
    out = capsys.readouterr().out
    assert status == cli.EXIT_OK
    assert "router# show version" in out  # The device's output is streamed,
    assert "hunter2" not in out  # but not the password the terminal echoed.
    assert "Password: <secret_redacted>" in out


@_POSIX
def test_stream_redacts_harvested_secret(tmp_path, capsys):
    machine = _write(
        tmp_path,
        "harvest.textproto",
        'name: "harvest"'
        ' parameters { variable { name: "token" secret: true } }'
        ' state { name: "Start" case {'
        ' regexp: "token=(?P<token>\\\\w+)\\\\r?\\\\n"'
        ' goto: "Again" } }'
        ' state { name: "Again" case { regexp: "again (\\\\w+)"'
        ' result: R_SUCCESS goto: "End" } }',
    )
    device = [
        sys.executable,
        "-c",
        "import time; print('token=s3cr3t'); time.sleep(0.5);"
        " print('again s3cr3t', flush=True); time.sleep(1)",
    ]
    status = cli.main(
        ["run", machine, "--stream", "buffer", "-o", "result", "--", *device]
    )
    out = capsys.readouterr().out
    assert status == cli.EXIT_OK, out
    # Once harvested, the secret is redacted from the streamed output.
    assert "again <secret_redacted>" in out


@_POSIX
def test_pipeline_with_chained_vars(samples_dir, capsys):
    if shutil.which("bash") is None:
        pytest.skip("needs bash")
    status = cli.main(
        [
            "run",
            "--spawn",
            "bash --norc --noprofile",
            "--chained_vars",
            "os,kernel",
            "--nopass",
            str(samples_dir / "chain_m1.yaml"),
            str(samples_dir / "chain_m2.yaml"),
        ]
    )
    out = capsys.readouterr().out
    assert status == cli.EXIT_OK, out
    assert out.splitlines().count("Result: R_SUCCESS") == 2
    assert "MACHINE: chain-m2-report" in out


@_POSIX
def test_stops_after_a_failure(tmp_path, capsys):
    failing = _write(
        tmp_path,
        "fail.textproto",
        'name: "fail" state { name: "Start" case { regexp: "Hello"'
        ' result: R_FAILURE goto: "End" } }',
    )
    status = cli.main(["run", failing, failing, "--", *_serve("flaky")])
    captured = capsys.readouterr()
    assert status == cli.EXIT_FAILED
    assert captured.out.count("STARTING MACHINE") == 1
    assert (
        'Machine "fail" ended with result R_FAILURE. Stopping.' in captured.out
    )
    assert "not every machine succeeded" in captured.err


@_POSIX
def test_end_without_result_succeeds(tmp_path, capsys):
    no_result = _write(
        tmp_path,
        "plain.textproto",
        'name: "plain" state { name: "Start" case { regexp: "Hello"'
        ' goto: "End" } }',
    )
    status = cli.main(["run", no_result, "-c", "--", *_serve("flaky")])
    assert status == cli.EXIT_OK
    assert "Result: R_UNKNOWN" in capsys.readouterr().out


def test_var_must_be_declared_by_some_machine(samples_dir, tmp_path, capsys):
    status = cli.main(
        [
            "run",
            "--connect",
            "127.0.0.1:1",
            str(samples_dir / "unix_diag.yaml"),
            str(samples_dir / "chain_m1.yaml"),
            "--var",
            "disk_used=1",  # Declared by unix_diag only: allowed.
            "--var",
            "nope=1",
        ]
    )
    assert status == cli.EXIT_USAGE
    assert "variable 'nope' is not declared by any machine" in (
        capsys.readouterr().err
    )


@pytest.mark.parametrize(
    ("argv", "error"),
    [
        (["run", "m.yaml"], "one of --spawn, --serial, --connect"),
        (
            ["run", "--spawn", "bash", "--serial", "x", "m.yaml"],
            "mutually exclusive",
        ),
        (["run", "--spawn", "bash"], "at least one machine file"),
        (["run", "--spawn", "bash", "-o", "bogus", "m.yaml"], "unknown output"),
        (["verify", "m.yaml", "--", "x"], "only for run"),
    ],
)
def test_usage_errors(argv, error, capsys):
    assert cli.main(argv) == cli.EXIT_USAGE
    assert error in capsys.readouterr().err


def test_serial_defaults_from_environment():
    assert parse_serial_spec("/dev/ttyUSB0", "115200,7E1") == SerialSpec(
        "/dev/ttyUSB0", baud=115200, bits=7, parity="E"
    )
    # The spec's own parts take precedence, and parts may be in any order.
    assert parse_serial_spec("8N1,/dev/ttyUSB0", "7E1,115200") == SerialSpec(
        "/dev/ttyUSB0", baud=115200
    )
    with pytest.raises(ValueError, match="cannot be a default"):
        parse_serial_spec("/dev/a", "/dev/b")


def test_verify(samples_dir, tmp_path, capsys):
    bad = _write(
        tmp_path,
        "bad.yaml",
        "state:\n  - name: Start\n    case:\n      - goto: X\n",
    )
    good = str(samples_dir / "unix_diag.yaml")
    status = cli.main(["verify", good, bad])
    captured = capsys.readouterr()
    assert status == cli.EXIT_USAGE
    assert captured.out.startswith(f'✓ {good}: Machine "unix-diag" verified')
    assert f"✗ {bad}" in captured.err
    assert cli.main(["validate", good]) == cli.EXIT_OK  # An alias.


def test_convert_machine_and_history(samples_dir, tmp_path, capsys):
    sample = str(samples_dir / "unix_diag.yaml")
    assert cli.main(["convert", sample]) == cli.EXIT_OK  # Default: textproto.
    assert 'name: "unix-diag"' in capsys.readouterr().out
    binary = tmp_path / "m.bin"
    assert cli.main(["convert", sample, "-t", "bin", "-o", str(binary)]) == 0
    assert cli.main(["verify", str(binary)]) == cli.EXIT_OK
    history = _write(
        tmp_path,
        "h.json",
        '{"machine": {"name": "x"}, "event": [{"machine_start": {}}]}',
    )
    capsys.readouterr()
    assert cli.main(["convert", history, "-t", "yaml"]) == cli.EXIT_OK
    assert "machine_start: {}" in capsys.readouterr().out


def test_convert_from_stdin(samples_dir, monkeypatch, capsys):
    data = (samples_dir / "unix_diag.yaml").read_bytes()
    monkeypatch.setattr(sys, "stdin", io.TextIOWrapper(io.BytesIO(data)))
    assert cli.main(["convert", "-t", "json"]) == cli.EXIT_OK
    assert json.loads(capsys.readouterr().out)["name"] == "unix-diag"


def test_dump_machine_mermaid(samples_dir, capsys):
    path = str(samples_dir / "unix_diag.yaml")
    assert cli.main(["dump", path, "-o", "mermaid"]) == cli.EXIT_OK
    out = capsys.readouterr().out
    assert "stateDiagram-v2" in out
    assert "[*] --> Start" in out
    assert "Exit --> End" in out


def test_conformance(spec_dir, capsys):
    status = cli.main(
        ["conformance", "--cases", str(spec_dir / "conformance" / "cases")]
    )
    assert status == cli.EXIT_OK
    assert "0 failed" in capsys.readouterr().out


def test_version_and_ports(capsys):
    assert cli.main(["version"]) == cli.EXIT_OK
    assert capsys.readouterr().out.startswith("chasm-py ")
    assert cli.main(["ports"]) == cli.EXIT_OK


def test_verbose_before_or_after_the_command(samples_dir):
    path = str(samples_dir / "unix_diag.yaml")
    assert cli.main(["-v", "verify", path]) == cli.EXIT_OK
    assert cli.main(["verify", "-v", path]) == cli.EXIT_OK


def test_no_command(capsys):
    assert cli.main([]) == cli.EXIT_USAGE
