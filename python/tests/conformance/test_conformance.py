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

"""Runs the spec/conformance suite against the Python engine.

Each case is a separate test. Cases listed in known_failures.txtpb are
expected to fail; one that passes fails the test, so the list stays current.
"""

import pathlib

import pytest

from chasm.conformance import runner

_HERE = pathlib.Path(__file__).resolve().parent
_CASES_DIR = _HERE.parents[2] / "spec" / "conformance" / "cases"
_KNOWN_FAILURES = _HERE / "known_failures.txtpb"


def _cases() -> list[runner.LoadedCase]:
    if not _CASES_DIR.is_dir():
        return []
    return list(runner.load_cases(_CASES_DIR))


_LOADED = _cases()
_KNOWN = runner.load_known_failures(_KNOWN_FAILURES)


@pytest.mark.skipif(not _LOADED, reason="spec/conformance not found")
def test_cases_found():
    assert len(_LOADED) > 30


@pytest.mark.parametrize(
    "loaded", _LOADED, ids=[loaded.case.name for loaded in _LOADED]
)
def test_conformance(loaded):
    name = loaded.case.name
    failures = runner.run_case(loaded.case)
    if name in _KNOWN:
        if not failures:
            pytest.fail(
                f"passed, but is listed in {_KNOWN_FAILURES.name}"
                f" ({_KNOWN[name]}); remove it from the list"
            )
        pytest.skip(f"known failure: {_KNOWN[name]}\n" + "\n".join(failures))
    assert not failures, "\n".join(failures)


@pytest.mark.skipif(not _LOADED, reason="spec/conformance not found")
def test_known_failures_are_cases():
    names = {loaded.case.name for loaded in _LOADED}
    assert not set(_KNOWN) - names, "known failures that are not cases"
