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

"""Hatchling build hook that generates the protobuf Python code.

Generated code is not checked in. It is generated from the schema in spec/
when a wheel is built, using the protoc bundled with grpcio-tools (a build-time
requirement only), so the package and the schema cannot drift apart.

* Wheels: the code is generated into a temporary directory and added to the
  wheel.
* Editable installs: the code is generated into src/ (ignored by git), as an
  editable install imports from there.

The sdist carries the .proto files under proto/, so building a wheel from the
sdist works the same way.
"""

import pathlib
import shutil
import tempfile
from typing import Any

from grpc_tools import protoc
from hatchling.builders.hooks.plugin.interface import BuildHookInterface

# The schema files, relative to their proto root.
_PROTOS = (
    "chasm/v1/chasm.proto",
    "chasm/conformance/v1/conformance.proto",
)


class ProtoBuildHook(BuildHookInterface):
    """Generates *_pb2.py and *_pb2.pyi files from the Chasm schema."""

    PLUGIN_NAME = "custom"

    def initialize(self, version: str, build_data: dict[str, Any]) -> None:
        if self.target_name != "wheel":
            return  # The sdist ships the .proto files instead.
        root = pathlib.Path(self.root)
        proto_paths = _proto_paths(root)
        if version == "editable":
            _generate(proto_paths, root / "src")
            return
        self._tmp = pathlib.Path(tempfile.mkdtemp(prefix="chasm-protos-"))
        _generate(proto_paths, self._tmp)
        for path in sorted(self._tmp.rglob("*_pb2.py*")):
            rel = path.relative_to(self._tmp).as_posix()
            build_data["force_include"][str(path)] = rel
        # Include the repository LICENSE when building directly from python/
        # (in an unpacked sdist, LICENSE is at root and handled by
        # project.license-files).
        if (
            not (root / "LICENSE").is_file()
            and (root.parent / "LICENSE").is_file()
        ):
            build_data["extra_metadata"][str(root.parent / "LICENSE")] = (
                "LICENSE"
            )

    def finalize(
        self, version: str, build_data: dict[str, Any], artifact_path: str
    ) -> None:
        tmp = getattr(self, "_tmp", None)
        if tmp is not None:
            shutil.rmtree(tmp, ignore_errors=True)


def _proto_paths(root: pathlib.Path) -> list[pathlib.Path]:
    """Returns the protoc include paths for the schema.

    Args:
      root: The project root (the python/ directory, or an unpacked sdist).

    Returns:
      The include paths that together contain every file in _PROTOS.

    Raises:
      RuntimeError: The schema could not be found.
    """
    candidates = (
        # In the repository.
        [
            root.parent / "spec" / "proto",
            root.parent / "spec" / "conformance" / "proto",
        ],
        # In an unpacked sdist.
        [root / "proto"],
    )
    for paths in candidates:
        if all(any((p / proto).is_file() for p in paths) for proto in _PROTOS):
            return paths
    raise RuntimeError(
        "cannot find the Chasm schema (spec/proto) to generate protobuf code"
    )


def _generate(proto_paths: list[pathlib.Path], out: pathlib.Path) -> None:
    """Runs protoc (from grpcio-tools) to generate Python code into out."""
    out.mkdir(parents=True, exist_ok=True)
    args = ["protoc"]
    args += [f"-I{p}" for p in proto_paths]
    args += [f"--python_out={out}", f"--pyi_out={out}"]
    args += list(_PROTOS)
    if protoc.main(args) != 0:
        raise RuntimeError(f"protoc failed: {' '.join(args)}")
