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

"""Reading and writing Machine definitions in YAML, JSON, textproto and binary.

Decoding follows the Go engine (go/chasm/loader.go): the format implied by the
file name is attempted first, then the others in turn (content sniffing).
Unknown fields are rejected, and input that decodes to an empty Machine is an
error.
"""

from collections.abc import Callable
from collections.abc import Mapping
import enum
import functools
import json
import os
import sys
from typing import Any
from typing import TypeVar

from google.protobuf import descriptor
from google.protobuf import json_format
from google.protobuf import message
from google.protobuf import text_format
import yaml

from chasm import compiled
from chasm.v1 import chasm_pb2

_M = TypeVar("_M", chasm_pb2.Machine, chasm_pb2.History)


class Format(enum.Enum):
    """A serialization format for a Machine definition."""

    YAML = "yaml"
    JSON = "json"
    TEXTPROTO = "textproto"
    BINARY = "binary"


class LoadError(ValueError):
    """A Machine definition could not be read or decoded."""


# File name suffixes and the formats they imply, matched case-insensitively
# against the end of the path, so multi-part suffixes such as ".pb.txt" work.
_EXTENSION_FORMATS = (
    (".yaml", Format.YAML),
    (".yml", Format.YAML),
    (".json", Format.JSON),
    (".textproto", Format.TEXTPROTO),
    (".prototxt", Format.TEXTPROTO),
    (".pb.txt", Format.TEXTPROTO),
    (".txtpb", Format.TEXTPROTO),
    (".textpb", Format.TEXTPROTO),
    (".pb", Format.BINARY),
    (".bin", Format.BINARY),
    (".binary", Format.BINARY),
)

# The order in which formats are attempted when the format cannot be determined
# from the file name, or the implied format fails to decode. Binary is last, as
# almost any input decodes as some binary proto.
_SNIFF_ORDER = (Format.JSON, Format.YAML, Format.TEXTPROTO, Format.BINARY)


def format_for_path(path: str) -> Format | None:
    """Returns the format implied by the file name suffix of path, if any."""
    lower = path.lower()
    for suffix, fmt in _EXTENSION_FORMATS:
        if lower.endswith(suffix):
            return fmt
    return None


def load_machine(path: str | os.PathLike[str]) -> chasm_pb2.Machine:
    """Reads, decodes and validates a Machine from a file (or stdin for "-").

    Args:
      path: The file to read, or "-" (or "") for stdin.

    Returns:
      The validated Machine.

    Raises:
      LoadError: The file could not be read or decoded.
      ValidationError: The machine failed static validation.
    """
    machine = read_machine(path)
    compiled.compile_machine(machine)
    return machine


def read_machine(path: str | os.PathLike[str]) -> chasm_pb2.Machine:
    """Reads and decodes a Machine from a file, or from stdin if path is "-".

    The machine is decoded but not validated.

    Args:
      path: The file to read, or "-" (or "") for stdin.

    Returns:
      The decoded Machine.

    Raises:
      LoadError: The file could not be read or decoded.
    """
    path = os.fspath(path)
    try:
        if path in ("", "-"):
            data = sys.stdin.buffer.read()
        else:
            with open(path, "rb") as f:
                data = f.read()
    except OSError as e:
        raise LoadError(f"failed to read machine config file: {e}") from e
    return parse_machine(data, path=path)


def parse_machine(
    data: bytes | str,
    format: Format | str | None = None,
    *,
    path: str = "",
) -> chasm_pb2.Machine:
    """Decodes a Machine from data.

    Args:
      data: The serialized machine.
      format: The format of data. If None, the format implied by path is
        attempted first, then the others in turn.
      path: The file name data was read from, used to pick the preferred format
        and in error messages.

    Returns:
      The decoded Machine, which has not been validated.

    Raises:
      LoadError: data could not be decoded.
    """
    return parse_message(data, chasm_pb2.Machine, format, path=path)


def parse_message(
    data: bytes | str,
    message_type: type[_M],
    format: Format | str | None = None,
    *,
    path: str = "",
) -> _M:
    """Decodes a message of the schema (a Machine or a History) from data.

    Args:
      data: The serialized message.
      message_type: The message class, for example chasm_pb2.History.
      format: The format of data. If None, the format implied by path is
        attempted first, then the others in turn.
      path: The file name data was read from, used to pick the preferred format
        and in error messages.

    Returns:
      The decoded message.

    Raises:
      LoadError: data could not be decoded.
    """
    if isinstance(data, str):
        data = data.encode("utf-8")
    if format is not None:
        fmt = Format(format)
        try:
            return _decode_as(fmt, data, message_type)
        except _DecodeError as e:
            raise LoadError(
                f"failed to decode {_name(path)} as {fmt.value}: {e}"
            ) from e

    preferred = format_for_path(path) if path else None
    preferred_error = None
    if preferred is not None:
        try:
            return _decode_as(preferred, data, message_type)
        except _DecodeError as e:
            preferred_error = e

    for fmt in _SNIFF_ORDER:
        if fmt is preferred:
            continue  # Already attempted.
        try:
            return _decode_as(fmt, data, message_type)
        except _DecodeError:
            pass

    if preferred_error is not None:
        # Report the error for the format the user evidently intended.
        raise LoadError(
            f"failed to decode {_name(path)} as {preferred.value}:"
            f" {preferred_error}"
        ) from preferred_error
    raise LoadError(
        f"unable to decode a {message_type.DESCRIPTOR.name} from {_name(path)}"
        " (unrecognized format or empty message); supported formats are YAML,"
        " JSON, TextProto and binary proto"
    )


def dump_machine(
    machine: chasm_pb2.Machine,
    format: Format | str,
) -> bytes:
    """Serializes a Machine.

    Args:
      machine: The machine to serialize.
      format: The output format.

    Returns:
      The serialized machine. Text formats are UTF-8 encoded.
    """
    return dump_message(machine, format)


def dump_message(msg: message.Message, format: Format | str) -> bytes:
    """Serializes a message of the schema (a Machine or a History).

    Args:
      msg: The message to serialize.
      format: The output format.

    Returns:
      The serialized message. Text formats are UTF-8 encoded.
    """
    fmt = Format(format)
    if fmt is Format.BINARY:
        return msg.SerializeToString()
    if fmt is Format.TEXTPROTO:
        return text_format.MessageToString(msg).encode("utf-8")
    if fmt is Format.JSON:
        return (
            json_format.MessageToJson(
                msg, preserving_proto_field_name=True, indent=2
            )
            + "\n"
        ).encode("utf-8")
    # YAML: the JSON mapping, with 64-bit integers as numbers rather than the
    # strings canonical JSON uses, as hand-written YAML has them.
    obj = json_format.MessageToDict(msg, preserving_proto_field_name=True)
    obj = _int64_strings_to_ints(obj, msg.DESCRIPTOR)
    return yaml.safe_dump(
        obj, sort_keys=False, allow_unicode=True, default_flow_style=False
    ).encode("utf-8")


class _DecodeError(Exception):
    """data could not be decoded in a particular format."""


def _name(path: str) -> str:
    return repr(path) if path not in ("", "-") else "<stdin>"


def _decode_as(fmt: Format, data: bytes, message_type: type[_M]) -> _M:
    """Decodes a message from data in the given format."""
    machine = message_type()
    try:
        if fmt is Format.BINARY:
            machine.ParseFromString(data)
        else:
            text = data.decode("utf-8")
            if fmt is Format.TEXTPROTO:
                text_format.Parse(text, machine)
            elif fmt is Format.JSON:
                json_format.ParseDict(json.loads(text), machine)
            else:
                json_format.ParseDict(_yaml_mapping(text), machine)
    except (
        UnicodeDecodeError,
        ValueError,  # Includes json.JSONDecodeError.
        yaml.YAMLError,
        json_format.ParseError,
        text_format.ParseError,
        message.DecodeError,
        TypeError,
        AttributeError,
    ) as e:
        raise _DecodeError(str(e)) from e
    if not _is_populated(machine):
        raise _DecodeError(f"decoded {message_type.DESCRIPTOR.name} is empty")
    return machine


def _yaml_mapping(text: str) -> Mapping[str, Any]:
    """Parses a YAML document, which must be a mapping.

    Args:
      text: The YAML document.

    Returns:
      The parsed mapping.

    Raises:
      ValueError: The document is not a mapping.
      yaml.YAMLError: The document is not valid YAML.
    """
    obj = yaml.safe_load(text)
    if not isinstance(obj, Mapping):
        raise ValueError("YAML document is not a mapping")
    return obj


def _is_populated(msg: message.Message) -> bool:
    """Reports whether a decoded message has any content.

    This guards against inputs that decode without error but are not what was
    asked for (for example arbitrary bytes as binary proto).

    Args:
      msg: The decoded Machine or History.

    Returns:
      For a Machine, whether it has a state, a name or parameters; for a
      History, whether it has events or a machine.
    """
    if isinstance(msg, chasm_pb2.History):
        return bool(msg.event) or msg.HasField("machine")
    return bool(msg.state) or bool(msg.name) or msg.HasField("parameters")


_INT64_TYPES = frozenset(
    (
        descriptor.FieldDescriptor.TYPE_INT64,
        descriptor.FieldDescriptor.TYPE_UINT64,
        descriptor.FieldDescriptor.TYPE_SINT64,
        descriptor.FieldDescriptor.TYPE_FIXED64,
        descriptor.FieldDescriptor.TYPE_SFIXED64,
    )
)


def _int64_strings_to_ints(
    obj: dict[str, Any], desc: descriptor.Descriptor
) -> dict[str, Any]:
    """Converts the string-encoded 64-bit integers in a JSON mapping to ints."""
    out = {}
    for key, value in obj.items():
        field = desc.fields_by_name.get(key)
        if field is not None and field.type in _INT64_TYPES:
            out[key] = _map_value(int, value)
        elif field is not None and field.message_type is not None:
            out[key] = _map_value(
                functools.partial(
                    _int64_strings_to_ints, desc=field.message_type
                ),
                value,
            )
        else:
            out[key] = value
    return out


def _map_value(convert: Callable[[Any], Any], value: Any) -> Any:
    """Applies convert to value, or to each element if value is a list."""
    if isinstance(value, list):
        return [convert(v) for v in value]
    return convert(value)
