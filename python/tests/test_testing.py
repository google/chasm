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

"""Tests for chasm.testing, with the samples and the mock devices."""

import pathlib

from google.protobuf import text_format
import pytest

import chasm
from chasm import Result
from chasm import pb
from chasm.testing import DualHarness

_EXAMPLES = pathlib.Path(__file__).resolve().parents[1] / "examples"


def _mock(name: str) -> pb.Machine:
    return chasm.load_machine(_EXAMPLES / "mockdevice" / f"{name}.yaml")


def test_cisco_sample_against_mock_device(samples_dir):
    client, device = DualHarness(
        chasm.load_machine(samples_dir / "cisco_show_version.yaml"),
        _mock("cisco"),
        client_variables={"username": "admin", "password": "hunter2"},
    ).run()
    assert client.result is Result.R_SUCCESS, client.result_message
    assert client.variables["version"] == "15.0(2)SE4"
    assert client.variables["model"] == "WS-C2960-24TT-L"
    assert client.state_path == (
        "Start",
        "Password",
        "Prompt",
        "EnablePassword",
        "Prompt",
        "Version",
    )
    # The client's final "exit" ends the device too.
    assert device.state_path[-1] == "EnabledPrompt"
    assert "hunter2" not in text_format.MessageToString(client.history)


def test_resilience_sample_retries_against_flaky_device(samples_dir):
    run = DualHarness(
        chasm.load_machine(samples_dir / "resilience_demo.yaml"),
        _mock("flaky"),
    ).run()
    assert run.client.result is Result.R_SUCCESS
    # The first ping was dropped: the sample waited out its 2s timeout and
    # retried, in virtual time.
    assert run.elapsed_ms >= 2000
    timeouts = [
        e
        for e in run.client.history.event
        if e.HasField("case_match") and "retrying" in e.log_message
    ]
    assert len(timeouts) == 1


def test_device_ending_closes_the_clients_input():
    client = text_format.Parse(
        'state { name: "Start" case { regexp: "never" goto: "End" } }',
        pb.Machine(),
    )
    device = text_format.Parse(
        'state { name: "Start" send_first: "bye\\n" case { goto: "End" } }',
        pb.Machine(),
    )
    run = DualHarness(client, device).run()
    assert run.client.result_message == "EOF received in state 'Start'"


def test_limit():
    client = text_format.Parse(
        "parameters { default_timeout_ms: 100000 global_timeout_ms: 200000 }"
        ' state { name: "Start" case { regexp: "never" goto: "End" } }',
        pb.Machine(),
    )
    device = text_format.Parse(
        "parameters { default_timeout_ms: 100000 global_timeout_ms: 200000 }"
        ' state { name: "Start" case { regexp: "never" goto: "End" } }',
        pb.Machine(),
    )
    with pytest.raises(TimeoutError):
        DualHarness(client, device).run(limit_ms=50_000)
