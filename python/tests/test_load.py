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

"""Tests for chasm.load."""

import pytest

import chasm
from chasm import Format
from chasm import LoadError
from chasm import Result
from chasm import Signal
from chasm import pb

_YAML = """\
name: "demo"
parameters:
  default_timeout_ms: 5000
  variable:
    - name: "password"
      secret: true
state:
  - name: "Start"
    case:
      - regexp: "#"
        result: R_SUCCESS
        goto: "End"
      - signal: S_TIMEOUT
        result: 3
        goto: "End"
"""


def _demo() -> pb.Machine:
    return chasm.parse_machine(_YAML, Format.YAML)


def test_parse_yaml():
    m = _demo()
    assert m.name == "demo"
    assert m.parameters.default_timeout_ms == 5000
    assert m.parameters.variable[0].secret
    start = m.state[0]
    assert start.case[0].regexp == "#"
    assert start.case[0].result == Result.R_SUCCESS
    # Enums may be given by name or by number.
    assert start.case[1].signal == Signal.S_TIMEOUT
    assert start.case[1].result == Result.R_TIMEOUT


@pytest.mark.parametrize("fmt", list(Format))
def test_round_trip(fmt):
    m = _demo()
    data = chasm.dump_machine(m, fmt)
    assert chasm.parse_machine(data, fmt) == m


@pytest.mark.parametrize("fmt", list(Format))
def test_sniffs_format_without_extension(fmt):
    m = _demo()
    data = chasm.dump_machine(m, fmt)
    assert chasm.parse_machine(data, path="machine") == m


def test_sniffs_when_extension_is_wrong():
    # The implied format fails, so the others are attempted.
    data = chasm.dump_machine(_demo(), Format.TEXTPROTO)
    assert chasm.parse_machine(data, path="machine.json") == _demo()


def test_yaml_dump_uses_numbers_for_int64():
    text = chasm.dump_machine(_demo(), Format.YAML).decode()
    assert "default_timeout_ms: 5000\n" in text


def test_json_accepts_camel_case_names():
    m = chasm.parse_machine(
        '{"name": "x", "parameters": {"startState": "Begin"}}', Format.JSON
    )
    assert m.parameters.start_state == "Begin"


@pytest.mark.parametrize(
    ("data", "fmt"),
    [
        ('{"name": "x", "bogus": 1}', Format.JSON),
        ("name: x\nbogus: 1\n", Format.YAML),
        ('name: "x" bogus: 1', Format.TEXTPROTO),
    ],
)
def test_unknown_fields_are_rejected(data, fmt):
    with pytest.raises(LoadError):
        chasm.parse_machine(data, fmt)


def test_regexp_and_signal_are_exclusive():
    data = (
        "state:\n"
        "  - name: Start\n"
        "    case:\n"
        "      - regexp: x\n"
        "        signal: S_EOF\n"
    )
    with pytest.raises(LoadError):
        chasm.parse_machine(data, Format.YAML)


@pytest.mark.parametrize("data", [b"", b"{}", b"# just a comment\n", b"[1, 2]"])
def test_empty_or_non_machine_input_is_rejected(data):
    with pytest.raises(LoadError):
        chasm.parse_machine(data)


def test_error_names_the_intended_format():
    with pytest.raises(LoadError, match=r"as yaml"):
        chasm.parse_machine(b"name: [unclosed\n", path="broken.yaml")


def test_read_machine_missing_file(tmp_path):
    with pytest.raises(LoadError, match="failed to read"):
        chasm.read_machine(tmp_path / "missing.yaml")


def test_read_machine_from_file(tmp_path):
    path = tmp_path / "m.textproto"
    path.write_bytes(chasm.dump_machine(_demo(), Format.TEXTPROTO))
    assert chasm.read_machine(path) == _demo()


def test_samples_parse(samples_dir):
    paths = sorted(samples_dir.glob("*.yaml"))
    assert paths, "no samples found"
    for path in paths:
        m = chasm.read_machine(path)
        assert m.state, path
