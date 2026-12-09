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

r"""Serial ports, such as the console ports of network devices.

A port is described by a serial spec: comma-separated parts, in any order,
each recognised by its shape. Only the port is required.

    /dev/ttyUSB0                  9600 baud, 8N1, no flow control
    /dev/ttyUSB0,115200           115200 baud, 8N1
    COM3,7E1,rtscts               9600 baud, 7E1, RTS/CTS flow control
    115200,ttyUSB0                Any order; resolves to /dev/ttyUSB0
    rfc2217://cons1.lab:7001      A console server, via pyserial

Parts are classified in this order:

1. Containing "/", "\" or ":": the port (a device path or pyserial URL).
2. Digits only: the baud rate.
3. <bits><parity><stop>, such as 8N1 or 7e2: bits 5 to 8; parity N(one),
   E(ven), O(dd), M(ark) or S(pace); stop bits 1, 1.5 or 2.
4. none, rtscts, dsrdtr or xonxoff: flow control.
5. Anything else: the port (such as COM3).

If the device disappears while a machine runs (for example, a USB serial
adapter is unplugged), the machine gets S_ERROR with the reason "serial port
... disconnected", not S_EOF, as a serial line never ends of its own accord.
"""

import dataclasses
import errno
import os
import re
from typing import Any

import serial
from serial.tools import list_ports

from chasm.transport import _ContextManager

DEFAULT_BAUD = 9600
FLOW_CONTROLS = ("none", "rtscts", "dsrdtr", "xonxoff")
_PARITIES = {
    "N": serial.PARITY_NONE,
    "E": serial.PARITY_EVEN,
    "O": serial.PARITY_ODD,
    "M": serial.PARITY_MARK,
    "S": serial.PARITY_SPACE,
}
_STOP_BITS = {
    "1": serial.STOPBITS_ONE,
    "1.5": serial.STOPBITS_ONE_POINT_FIVE,
    "2": serial.STOPBITS_TWO,
}
_OPTIONS_RE = re.compile(r"([5-8])([NEOMS])(1|1\.5|2)", re.IGNORECASE)
# A part that is probably meant as options, to explain why it is invalid.
_NEAR_OPTIONS_RE = re.compile(r"\d[A-Za-z]\d")


class SerialPortError(OSError):
    """A serial port could not be opened or used."""


@dataclasses.dataclass(frozen=True)
class SerialSpec:
    """A serial port and its line settings.

    Attributes:
      port: The device path, name or pyserial URL.
      baud: The baud rate.
      bits: Data bits: 5 to 8.
      parity: "N", "E", "O", "M" or "S".
      stop: Stop bits: "1", "1.5" or "2".
      flow: Flow control: "none", "rtscts", "dsrdtr" or "xonxoff".
    """

    port: str
    baud: int = DEFAULT_BAUD
    bits: int = 8
    parity: str = "N"
    stop: str = "1"
    flow: str = "none"

    def __str__(self) -> str:
        """The canonical spec, for example "/dev/ttyUSB0,9600,8N1"."""
        text = f"{self.port},{self.baud},{self.bits}{self.parity}{self.stop}"
        return text if self.flow == "none" else f"{text},{self.flow}"


def parse_serial_spec(spec: str, defaults: str = "") -> SerialSpec:
    """Parses a serial spec (see the module docstring).

    Args:
      spec: The spec, for example "/dev/ttyUSB0,115200,8N1".
      defaults: Defaults for the parts the spec omits, in the same order-free
        form but without a port, for example "115200,7E1". The CLI takes these
        from $CHASM_SERIAL_PARAMS, as the Go engine's CLI does.

    Returns:
      The parsed spec.

    Raises:
      ValueError: The spec or the defaults are malformed.
    """
    values = _parse_parts(spec, "serial spec")
    if "port" not in values:
        raise ValueError(
            f"serial spec {spec!r}: no port given (expected for example"
            " /dev/ttyUSB0 or COM3)"
        )
    if defaults.strip():
        default_values = _parse_parts(defaults, "serial defaults")
        if "port" in default_values:
            raise ValueError(
                f"serial defaults {defaults!r}: a port cannot be a default"
            )
        values = {**default_values, **values}
    return SerialSpec(**values)


def _parse_parts(text: str, what: str) -> dict[str, Any]:
    """Classifies and parses the comma-separated parts of a serial spec."""
    found: dict[str, str] = {}
    values: dict[str, Any] = {}
    for part in (p.strip() for p in text.split(",")):
        if not part:
            continue
        kind = _classify(part)
        if kind in found:
            raise ValueError(
                f"{what} {text!r}: {kind} given twice ({found[kind]!r},"
                f" {part!r})"
            )
        found[kind] = part
        if kind == "baud":
            baud = int(part)
            if baud <= 0:
                raise ValueError(f"{what} {text!r}: baud must be positive")
            values["baud"] = baud
        elif kind == "options":
            m = _OPTIONS_RE.fullmatch(part)
            values["bits"] = int(m.group(1))
            values["parity"] = m.group(2).upper()
            values["stop"] = m.group(3)
        elif kind == "flow":
            values["flow"] = part.lower()
        else:
            values["port"] = part
    return values


def _classify(part: str) -> str:
    """Returns the kind of a part of a serial spec."""
    if any(c in part for c in "/\\:"):
        return "port"
    if part.isdigit():
        return "baud"
    if _OPTIONS_RE.fullmatch(part):
        return "options"
    if part.lower() in FLOW_CONTROLS:
        return "flow"
    if _NEAR_OPTIONS_RE.match(part):
        raise ValueError(
            f"serial spec part {part!r} looks like line options, but must be"
            " <bits><parity><stop>: bits 5-8, parity one of N,E,O,M,S, stop"
            " bits 1, 1.5 or 2 (for example 8N1)"
        )
    return "port"


def resolve_port(port: str, dev_dir: str = "/dev") -> str:
    """Resolves a bare device name, such as ttyUSB0, to its path on POSIX.

    Args:
      port: The port from a serial spec.
      dev_dir: The device directory.

    Returns:
      dev_dir/port if port is a bare name that does not exist as given but
      does exist there; otherwise port unchanged.
    """
    if os.name != "posix" or any(c in port for c in "/\\:"):
        return port
    candidate = os.path.join(dev_dir, port)
    if not os.path.exists(port) and os.path.exists(candidate):
        return candidate
    return port


def list_serial_ports() -> list[tuple[str, str]]:
    """Returns the local serial ports, as (device, description) pairs."""
    return sorted((p.device, p.description) for p in list_ports.comports())


class SerialTransport(_ContextManager):
    """An open serial port. Created by `open_serial`."""

    def __init__(self, port: Any, spec: SerialSpec):
        self.port = port
        self.spec = spec

    def read(self, max_bytes: int) -> bytes:
        """Reads data from the port.

        A serial line never ends of its own accord, so if the port stops
        delivering data (it reads as ended, or reports an I/O error), the
        device is gone, for example a USB adapter that was unplugged. That is
        raised as an error (S_ERROR), rather than reported as EOF.

        Args:
          max_bytes: The most to read.

        Returns:
          The data read, or b"" if the port was closed by close().

        Raises:
          SerialPortError: The port failed or was disconnected.
        """
        fd = self.fileno()
        try:
            if fd is not None:
                # The driver only reads once the port is readable, so take
                # whatever has arrived. pyserial's read() waits for exactly
                # the size asked for, which can block indefinitely if
                # in_waiting overstates what is readable.
                data = os.read(fd, max_bytes)
                if not data:
                    raise self._disconnected()
                return data
            # No descriptor: called from a reader thread, so it may block
            # until at least one byte arrives (the port has no timeout).
            waiting = getattr(self.port, "in_waiting", 0)
            data = self.port.read(max(1, min(waiting, max_bytes)))
        except serial.SerialException as e:
            raise SerialPortError(str(e)) from e
        except SerialPortError:
            raise
        except OSError as e:
            if e.errno in (errno.EIO, errno.ENXIO, errno.ENODEV):
                raise self._disconnected(e.strerror) from e
            raise SerialPortError(str(e)) from e
        if not data and not self.port.is_open:
            return b""  # Closed by close(), which releases a blocked read.
        return data

    def _disconnected(self, detail: str | None = None) -> SerialPortError:
        suffix = f" ({detail})" if detail else ""
        return SerialPortError(
            f"serial port {self.spec.port} disconnected{suffix}"
        )

    def write(self, data: bytes) -> None:
        try:
            self.port.write(data)
            self.port.flush()
        except serial.SerialException as e:
            raise SerialPortError(str(e)) from e

    def fileno(self) -> int | None:
        # Only local ports on POSIX can be waited on with selectors.
        fileno = getattr(self.port, "fileno", None)
        if os.name != "posix" or fileno is None:
            return None
        try:
            return fileno()
        except (AttributeError, OSError, ValueError, serial.SerialException):
            return None

    def close(self) -> None:
        cancel = getattr(self.port, "cancel_read", None)
        if cancel is not None:
            try:
                cancel()  # Releases a reader blocked in read().
            except (OSError, serial.SerialException):
                pass
        self.port.close()


def open_serial(
    spec: SerialSpec | str, *, exclusive: bool = True
) -> SerialTransport:
    """Opens a serial port.

    Args:
      spec: The port and settings, as a SerialSpec or a spec string.
      exclusive: Lock the port so no other process can use it at the same time
        (POSIX; Windows ports are always exclusive).

    Returns:
      The transport.

    Raises:
      SerialPortError: The port could not be opened, for example because it
        does not exist or another program is using it.
      ValueError: The spec is malformed.
    """
    if isinstance(spec, str):
        spec = parse_serial_spec(spec)
    port = resolve_port(spec.port)
    kwargs: dict[str, Any] = dict(
        baudrate=spec.baud,
        bytesize=spec.bits,
        parity=_PARITIES[spec.parity],
        stopbits=_STOP_BITS[spec.stop],
        rtscts=spec.flow == "rtscts",
        dsrdtr=spec.flow == "dsrdtr",
        xonxoff=spec.flow == "xonxoff",
        timeout=None,
    )
    if exclusive and os.name == "posix" and "://" not in port:
        kwargs["exclusive"] = True
    try:
        handle = serial.serial_for_url(port, **kwargs)
    except serial.SerialException as e:
        message = str(e)
        if "lock" in message.lower() or "busy" in message.lower():
            message = (
                f"serial port {port} is in use by another program (is a"
                f" terminal such as picocom still running?): {message}"
            )
        raise SerialPortError(message) from e
    return SerialTransport(handle, dataclasses.replace(spec, port=port))
