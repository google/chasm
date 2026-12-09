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

"""Tests for chasm.serialport."""

import itertools
import os
import sys

from google.protobuf import text_format
import pytest

import chasm
from chasm import Result
from chasm import pb
from chasm.serialport import SerialSpec
from chasm.serialport import parse_serial_spec
from chasm.serialport import resolve_port

from device import ScriptedDevice


@pytest.mark.parametrize(
    ("spec", "want"),
    [
        ("/dev/ttyUSB0", SerialSpec("/dev/ttyUSB0")),
        ("/dev/ttyUSB0,9600,8N1", SerialSpec("/dev/ttyUSB0")),
        ("/dev/ttyUSB0,115200", SerialSpec("/dev/ttyUSB0", baud=115200)),
        (
            "COM3,7e1,rtscts",
            SerialSpec("COM3", bits=7, parity="E", flow="rtscts"),
        ),
        ("8N2, 2400 ,ttyS0", SerialSpec("ttyS0", baud=2400, stop="2")),
        ("5O1.5,x", SerialSpec("x", bits=5, parity="O", stop="1.5")),
        ("rfc2217://cons1.lab:7001", SerialSpec("rfc2217://cons1.lab:7001")),
        ("\\\\.\\COM10,XONXOFF", SerialSpec("\\\\.\\COM10", flow="xonxoff")),
        # A path is a port, even if it ends in something option-like.
        ("/dev/8N1", SerialSpec("/dev/8N1")),
        ("/dev/ttyUSB0,,,", SerialSpec("/dev/ttyUSB0")),
    ],
)
def test_parse(spec, want):
    assert parse_serial_spec(spec) == want


def test_any_order():
    parts = ["/dev/ttyUSB0", "115200", "7E1", "rtscts"]
    want = parse_serial_spec(",".join(parts))
    for perm in itertools.permutations(parts):
        assert parse_serial_spec(",".join(perm)) == want


@pytest.mark.parametrize(
    ("spec", "error"),
    [
        ("9600,8N1", "no port given"),
        ("", "no port given"),
        ("/dev/a,/dev/b", "port given twice"),
        ("COM1,9600,19200", "baud given twice"),
        ("COM1,8N1,7E1", "options given twice"),
        ("COM1,rtscts,xonxoff", "flow given twice"),
        ("COM1,0", "baud must be positive"),
        ("COM1,8X1", "parity one of N,E,O,M,S"),
        ("COM1,9N1", "looks like line options"),
        ("COM1,8N3", "looks like line options"),
    ],
)
def test_parse_errors(spec, error):
    with pytest.raises(ValueError, match=error):
        parse_serial_spec(spec)


@pytest.mark.parametrize(
    ("spec", "want"),
    [
        ("COM3", "COM3,9600,8N1"),
        ("7e2,ttyS1,1200,rtscts", "ttyS1,1200,7E2,rtscts"),
        ("x,5n1.5", "x,9600,5N1.5"),
    ],
)
def test_canonical_form(spec, want):
    assert str(parse_serial_spec(spec)) == want
    assert parse_serial_spec(str(parse_serial_spec(spec))) == parse_serial_spec(
        spec
    )


@pytest.mark.skipif(os.name != "posix", reason="POSIX device names")
def test_resolve_port(tmp_path):
    (tmp_path / "ttyUSB0").touch()
    assert resolve_port("ttyUSB0", str(tmp_path)) == str(tmp_path / "ttyUSB0")
    assert resolve_port("ttyUSB9", str(tmp_path)) == "ttyUSB9"
    assert resolve_port("/dev/ttyUSB0", str(tmp_path)) == "/dev/ttyUSB0"


def test_loopback_url():
    machine = text_format.Parse(
        'state { name: "Start" send_first: "ping\\n"'
        ' case { regexp: "ping" result: R_SUCCESS goto: "End" } }',
        pb.Machine(),
    )
    with chasm.open_serial("loop://,115200") as t:
        assert t.fileno() is None  # Read by a background thread.
        res = chasm.run(machine, t)
    assert res.result is Result.R_SUCCESS


@pytest.mark.skipif(sys.platform == "win32", reason="needs a POSIX pty")
def test_serial_port_end_to_end():
    """A pty's slave side is a real tty, so it stands in for a serial port."""
    import pty

    master, slave = pty.openpty()
    device = ScriptedDevice(
        lambda: os.read(master, 4096),
        lambda data: os.write(master, data),
        [(None, "\r\nrouter> "), ("enable\r", "router# ")],
    )
    machine = text_format.Parse(
        """
        state {
          name: "Start"
          case { regexp: "router> " send: "enable\\r" goto: "Enabled" }
        }
        state {
          name: "Enabled"
          case { regexp: "router# " result: R_SUCCESS goto: "End" }
        }
        """,
        pb.Machine(),
    )
    with chasm.open_serial(f"{os.ttyname(slave)},115200,8N1") as t:
        assert t.spec.baud == 115200
        # Opening a port discards input already waiting, so the device starts
        # once the port is open (as a real console prompts when connected).
        device.start()
        res = chasm.run(machine, t)
    device.check()
    os.close(master)
    os.close(slave)
    assert res.result is Result.R_SUCCESS


@pytest.mark.skipif(os.name != "posix", reason="POSIX locking")
def test_exclusive_lock_reports_port_in_use():
    import pty

    master, slave = pty.openpty()
    name = os.ttyname(slave)
    with chasm.open_serial(name):
        with pytest.raises(chasm.serialport.SerialPortError, match="in use"):
            chasm.open_serial(name)
    os.close(master)
    os.close(slave)


class _FakePort:
    """A port whose descriptor is the read end of a pipe."""

    def __init__(self, fd: int):
        self._fd = fd
        self.is_open = True

    def fileno(self) -> int:
        return self._fd

    def close(self) -> None:
        self.is_open = False


@pytest.mark.skipif(os.name != "posix", reason="POSIX descriptors")
def test_port_that_ends_is_disconnected():
    r, w = os.pipe()
    port = chasm.serialport.SerialTransport(_FakePort(r), SerialSpec("/dev/x"))
    os.write(w, b"ok")
    assert port.read(16) == b"ok"
    os.close(w)  # The port now reads as ended, as an unplugged adapter does.
    with pytest.raises(
        chasm.serialport.SerialPortError, match="/dev/x disconnected"
    ):
        port.read(16)
    os.close(r)


@pytest.mark.skipif(sys.platform == "win32", reason="needs a POSIX pty")
def test_hangup_raises_s_error():
    """Closing a pty's master hangs up its slave, as unplugging an adapter."""
    import pty

    master, slave = pty.openpty()
    name = os.ttyname(slave)
    machine = text_format.Parse(
        'state { name: "Start" case { regexp: "never" goto: "End" } }',
        pb.Machine(),
    )
    with chasm.open_serial(name) as t:
        os.close(slave)
        os.write(master, b"login: ")
        os.close(master)
        res = chasm.run(machine, t)
    assert res.result is Result.R_FAILURE
    assert res.result_message.startswith(
        f"Error in state 'Start': serial port {name} disconnected"
    ), res.result_message


def test_missing_port():
    with pytest.raises(chasm.serialport.SerialPortError):
        chasm.open_serial("/dev/does-not-exist-chasm")
