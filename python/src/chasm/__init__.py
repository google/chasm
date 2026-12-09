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

"""Chasm: a declarative CLI host automation state machine engine.

A Machine definition is the generated protobuf message `chasm.pb.Machine`
(chasm.v1.Machine in spec/proto/chasm/v1/chasm.proto). Definitions are usually
loaded from YAML, JSON or textproto files with `load_machine`, which also
checks them against the static validation rules of the specification.

Machines run over a transport (`chasm.transport`, `chasm.serialport`):

    machine = chasm.load_machine("samples/unix_diag.yaml")
    with chasm.transport.spawn("bash") as t:
        result = chasm.run(machine, t)
    print(result.result.name, result.variables)
"""

from chasm import serialport
from chasm import transport
from chasm.buffer import BufferConfig
from chasm.compiled import ValidationError
from chasm.compiled import validate
from chasm.drivers import Session
from chasm.drivers import run
from chasm.drivers import run_async
from chasm.durations import format_duration_ms
from chasm.engine import Execution
from chasm.engine import RunResult
from chasm.enums import CaseMode
from chasm.enums import Result
from chasm.enums import Signal
from chasm.load import Format
from chasm.load import LoadError
from chasm.load import dump_machine
from chasm.load import load_machine
from chasm.load import parse_machine
from chasm.load import read_machine
from chasm.pipeline import Pipeline
from chasm.serialport import SerialSpec
from chasm.serialport import open_serial
from chasm.serialport import parse_serial_spec
from chasm.v1 import chasm_pb2 as pb

__all__ = [
    "BufferConfig",
    "CaseMode",
    "Execution",
    "Format",
    "LoadError",
    "Pipeline",
    "Result",
    "RunResult",
    "SerialSpec",
    "Session",
    "Signal",
    "ValidationError",
    "dump_machine",
    "format_duration_ms",
    "load_machine",
    "open_serial",
    "parse_machine",
    "parse_serial_spec",
    "pb",
    "read_machine",
    "run",
    "run_async",
    "serialport",
    "transport",
    "validate",
]
