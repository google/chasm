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

"""Tests that every conformance case in spec/conformance parses.

The conformance runner itself comes later; this checks the schema and the case
files are usable from Python.
"""

from google.protobuf import text_format

from chasm.conformance.v1 import conformance_pb2


def test_conformance_cases_parse(spec_dir):
    cases_dir = spec_dir / "conformance" / "cases"
    paths = sorted(cases_dir.rglob("*.textproto"))
    assert paths, f"no cases found in {cases_dir}"
    for path in paths:
        case = text_format.Parse(path.read_text(), conformance_pb2.Case())
        # A case's name must match its path, as the porting guide requires.
        want = path.relative_to(cases_dir).with_suffix("").as_posix()
        assert case.name == want, path
        assert case.machine.state or case.expect.HasField("rejected"), path
        assert case.expect.WhichOneof("outcome"), path
