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

"""Shared test fixtures."""

import pathlib

import pytest

# The repository root (the parent of python/), which holds spec/ and samples/.
REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]


def _repo_dir(name: str) -> pathlib.Path:
    path = REPO_ROOT / name
    if not path.is_dir():
        pytest.skip(f"{name}/ not found (tests run outside the repository?)")
    return path


@pytest.fixture
def spec_dir() -> pathlib.Path:
    """The spec/ directory of the repository."""
    return _repo_dir("spec")


@pytest.fixture
def samples_dir() -> pathlib.Path:
    """The samples/ directory of the repository."""
    return _repo_dir("samples")
