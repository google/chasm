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

"""Tests that the Python enums match the schema enums."""

import pytest

from chasm import CaseMode
from chasm import Result
from chasm import Signal
from chasm import pb


@pytest.mark.parametrize(
    ("py_enum", "proto_enum"),
    [
        (Result, pb.Result.DESCRIPTOR),
        (Signal, pb.Signal.DESCRIPTOR),
        (CaseMode, pb.State.CaseMode.DESCRIPTOR),
    ],
)
def test_enum_matches_schema(py_enum, proto_enum):
    want = {v.name: v.number for v in proto_enum.values}
    got = {m.name: m.value for m in py_enum}
    assert got == want


def test_enums_interoperate_with_messages():
    c = pb.Case(result=Result.R_SUCCESS, signal=Signal.S_TIMEOUT)
    assert Result(c.result) is Result.R_SUCCESS
    assert Signal(c.signal) is Signal.S_TIMEOUT
    s = pb.State(mode=CaseMode.C_SEQUENCE)
    assert CaseMode(s.mode) is CaseMode.C_SEQUENCE
