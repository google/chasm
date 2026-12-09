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

"""Python enums mirroring the enums of the Chasm schema (chasm/v1/chasm.proto).

Generated protobuf enums are plain ints, which are awkward to print and
compare. These IntEnums have the same member names and values as the schema,
so they interoperate with the generated messages directly, for example
`Result(history.machine.runtime.result)` or `pb.Case(result=Result.R_SUCCESS)`.
Unit tests check that they stay in step with the schema.
"""

import enum


class Result(enum.IntEnum):
    """The outcome of a machine execution (chasm.v1.Result)."""

    R_UNKNOWN = 0
    R_SUCCESS = 1
    R_FAILURE = 2
    R_TIMEOUT = 3
    R_LOOPING = 4
    R_CANCELLED = 5


class Signal(enum.IntEnum):
    """Signals that a case may match (chasm.v1.Signal)."""

    S_UNKNOWN = 0
    S_EOF = 1
    S_CANCEL = 2
    S_TIMEOUT = 3
    S_ERROR = 4
    S_GLOBAL_TIMEOUT = 5
    S_MAX_ATTEMPTS = 6


class CaseMode(enum.IntEnum):
    """How a state matches its cases (chasm.v1.State.CaseMode)."""

    C_ANY = 0
    C_SEQUENCE = 1
