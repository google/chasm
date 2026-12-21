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

"""Tests for chasm.drivers and chasm.pipeline, over real transports."""

import asyncio
import os
import socket
import sys
import threading
import time

from google.protobuf import text_format
import pytest

import chasm
from chasm import Result
from chasm import pb

from device import ScriptedDevice
from device import pipe_pair

LOGIN = """
  name: "login"
  parameters {
    default_timeout_ms: 2000
    variable { name: "username" }
    variable { name: "password" secret: true }
    variable { name: "os" }
  }
  state {
    name: "Start"
    case { regexp: "Username:" send: "{{{V.username.Value}}}\\n" }
    case { regexp: "Password:" send: "{{{V.password.Value}}}\\n" }
    case { regexp: "Welcome to (?P<os>\\\\w+)" goto: "Prompt" }
  }
  state {
    name: "Prompt"
    case { regexp: "# " send: "exit\\n" result: R_SUCCESS goto: "End" }
  }
"""


def _machine(text: str) -> pb.Machine:
    return text_format.Parse(text, pb.Machine())


def _pipes(script, *, close=False):
    m_read, m_write, d_read, d_write, d_close = pipe_pair()
    device = ScriptedDevice(
        d_read, d_write, script, close=d_close if close else None
    )
    device.start()
    return chasm.transport.from_files(m_read, m_write), device


def test_run_over_pipes():
    t, device = _pipes(
        [
            (None, "Username: "),
            ("ben\n", "Password: "),
            ("hunter2\n", "Welcome to Linux\nrouter# "),
            ("exit\n", None),  # Sent by the final case, then flushed.
        ]
    )
    events = []
    res = chasm.run(
        _machine(LOGIN),
        t,
        variables={"username": "ben", "password": "hunter2"},
        on_event=events.append,
    )
    device.check()
    assert res.result is Result.R_SUCCESS
    assert res.variables["os"] == "Linux"
    assert res.state_path == ("Start", "Prompt")
    assert "hunter2" not in text_format.MessageToString(res.history)
    assert events[-1].HasField("machine_end")


def test_eof():
    t, device = _pipes([(None, "Username: ")], close=True)
    res = chasm.run(_machine(LOGIN), t)
    device.check()
    assert res.result is Result.R_FAILURE
    assert res.result_message == "EOF received in state 'Start'"


def test_state_timeout_in_real_time():
    t, _ = _pipes([])
    machine = _machine(
        "parameters { default_timeout_ms: 200 }"
        ' state { name: "Start" case { regexp: "x" goto: "End" } }'
    )
    started = time.monotonic()
    res = chasm.run(machine, t)
    elapsed = time.monotonic() - started
    assert res.result is Result.R_TIMEOUT
    assert 0.15 < elapsed < 2


def test_cancel_event():
    t, _ = _pipes([])
    cancel = threading.Event()
    threading.Timer(0.1, cancel.set).start()
    res = chasm.run(_machine(LOGIN), t, cancel=cancel)
    assert res.result is Result.R_CANCELLED


def test_session_shares_the_buffer_between_machines():
    t, device = _pipes([(None, "first second\n")])
    first = _machine(
        'state { name: "Start" case { regexp: "first" goto: "End" } }'
    )
    second = _machine(
        'state { name: "Start" case { regexp: "second" result: R_SUCCESS'
        ' goto: "End" } }'
    )
    with chasm.Session(t) as session:
        assert session.run(first).result is Result.R_UNKNOWN
        assert session.run(second).result is Result.R_SUCCESS
    device.check()


def test_write_failure():
    m_read, _, *_ = pipe_pair()
    r, w = os.pipe()
    os.close(r)  # Writes now fail with EPIPE.
    t = chasm.transport.from_files(m_read, w)
    machine = _machine(
        'state { name: "Start" send_first: "hello" case { regexp: "x"'
        ' goto: "End" } }'
    )
    res = chasm.run(machine, t)
    assert res.result is Result.R_FAILURE
    assert res.result_message.startswith("Error in state 'Start':")


def test_run_async():
    async def main():
        a, b = socket.socketpair()
        reader, writer = await asyncio.open_connection(sock=a)
        device = ScriptedDevice(
            lambda: b.recv(4096),
            b.sendall,
            [
                (None, "Username: "),
                ("ben\n", "Password: "),
                ("pw\n", "Welcome to BSD\n# "),
                ("exit\n", None),
            ],
        )
        device.start()
        res = await chasm.run_async(
            _machine(LOGIN),
            reader,
            writer,
            variables={"username": "ben", "password": "pw"},
        )
        device.check()
        writer.close()
        b.close()
        return res

    res = asyncio.run(main())
    assert res.result is Result.R_SUCCESS
    assert res.variables["os"] == "BSD"


def test_run_async_cancel():
    async def main():
        a, b = socket.socketpair()
        reader, writer = await asyncio.open_connection(sock=a)
        cancel = asyncio.Event()
        asyncio.get_running_loop().call_later(0.1, cancel.set)
        res = await chasm.run_async(
            _machine(LOGIN), reader, writer, cancel=cancel
        )
        writer.close()
        b.close()
        return res

    assert asyncio.run(main()).result is Result.R_CANCELLED


@pytest.mark.skipif(sys.platform == "win32", reason="needs a POSIX pty")
def test_spawn_process_with_controlling_terminal():
    script = (
        "import sys\n"
        "open('/dev/tty', 'w').write('tty ok\\n')\n"
        "line = input('ready> ')\n"
        "print('got', line)\n"
    )
    machine = _machine(
        """
        parameters { default_timeout_ms: 5000 }
        state {
          name: "Start"
          case { regexp: "tty ok" }
          case { regexp: "ready> " send: "hi\\n" goto: "Reply" }
        }
        state {
          name: "Reply"
          case { regexp: "got hi" result: R_SUCCESS goto: "End" }
        }
        """
    )
    with chasm.transport.spawn([sys.executable, "-c", script]) as t:
        res = chasm.run(machine, t)
    assert res.result is Result.R_SUCCESS, res.result_message


@pytest.mark.skipif(sys.platform == "win32", reason="needs a POSIX pty")
def test_spawn_eof_when_process_exits():
    machine = _machine(
        "parameters { default_timeout_ms: 5000 }"
        ' state { name: "Start" case { regexp: "never" goto: "End" } }'
    )
    with chasm.transport.spawn("echo bye") as t:
        res = chasm.run(machine, t)
    assert res.result_message == "EOF received in state 'Start'"


@pytest.mark.skipif(sys.platform == "win32", reason="needs a POSIX pty")
def test_spawn_close_after_shell_exits() -> None:
    # As at the end of a run: the machine sends "exit" to a shell and closes
    # the transport, with the echoed "exit" still unread. On macOS the shell
    # then cannot finish exiting, even when killed, until its terminal is
    # closed, so close() must close the terminal before waiting for it.
    t: chasm.transport.ProcessTransport = chasm.transport.spawn(
        ["sh", "-c", "printf 'ready> '; read line; exit 0"]
    )
    received: bytes = b""
    while b"ready> " not in received:
        data: bytes = t.read(1024)
        assert data, received
        received += data
    t.write(b"exit\n")
    closer: threading.Thread = threading.Thread(target=t.close, daemon=True)
    closer.start()
    closer.join(10)
    hung: bool = closer.is_alive()
    # If close() hung, drain the terminal so that the shell can exit.
    while closer.is_alive() and t.read(65536):
        pass
    assert not hung, "close() hung after the shell exited"


def test_connect_tcp():
    server = socket.create_server(("127.0.0.1", 0))
    port = server.getsockname()[1]

    def serve():
        conn, _ = server.accept()
        conn.sendall(b"Escape character is '^]'.\nrouter> ")
        conn.close()

    threading.Thread(target=serve, daemon=True).start()
    machine = _machine(
        'state { name: "Start" case { regexp: "router> " result: R_SUCCESS'
        ' goto: "End" } }'
    )
    with chasm.transport.connect("127.0.0.1", port) as t:
        res = chasm.run(machine, t)
    server.close()
    assert res.result is Result.R_SUCCESS


# Pipelines.

HARVEST = """
  name: "harvest"
  parameters { variable { name: "os" } }
  state {
    name: "Start"
    case { regexp: "OS=(?P<os>\\\\w+)" result: R_SUCCESS goto: "End" }
  }
"""
USE = """
  name: "use"
  parameters { variable { name: "os" } }
  state {
    name: "Start"
    send_first: "os is {{{V.os.Value}}}\\n"
    case { regexp: "ok" result: R_SUCCESS goto: "End" }
  }
"""
FAIL = """
  name: "fail"
  state { name: "Start" case { regexp: "OS=" result: R_FAILURE goto: "End" } }
"""


def test_pipeline_chains_variables():
    t, device = _pipes([(None, "OS=Linux\n"), ("os is Linux\n", "ok\n")])
    pipeline = chasm.Pipeline(
        [_machine(HARVEST), _machine(USE)], chained_vars={"os"}
    )
    results = pipeline.run(t)
    device.check()
    assert [r.result for r in results] == [Result.R_SUCCESS] * 2


def test_pipeline_halts_on_failure():
    t, _ = _pipes([(None, "OS=Linux\n")])
    pipeline = chasm.Pipeline([_machine(FAIL), _machine(HARVEST)])
    results = pipeline.run(t)
    assert [r.result for r in results] == [Result.R_FAILURE]


def test_pipeline_continue_on_error():
    t, _ = _pipes([(None, "OS=Linux\nOS=BSD\n")])
    pipeline = chasm.Pipeline(
        [_machine(FAIL), _machine(HARVEST)], on_error="continue"
    )
    results = pipeline.run(t)
    assert [r.result for r in results] == [Result.R_FAILURE, Result.R_SUCCESS]
    assert results[1].variables["os"] == "BSD"


def test_pipeline_continue_on_error_stops_on_keyboard_interrupt(monkeypatch):
    t, _ = _pipes([(None, "OS=Linux\n")])
    m1 = _machine(
        'name: "wait" state { name: "Start"'
        ' case { regexp: "never" goto: "End" } }'
    )
    m2 = _machine(
        'name: "second" state { name: "Start"'
        ' case { result: R_SUCCESS goto: "End" } }'
    )
    pipeline = chasm.Pipeline([m1, m2], on_error="continue")
    cancel = threading.Event()
    interrupted = False

    def interrupt_once(orig):
        def wait(self, timeout):
            nonlocal interrupted
            if not interrupted:
                interrupted = True
                raise KeyboardInterrupt
            return orig(self, timeout)

        return wait

    monkeypatch.setattr(
        chasm.drivers._SelectorSource,
        "wait",
        interrupt_once(chasm.drivers._SelectorSource.wait),
    )
    monkeypatch.setattr(
        chasm.drivers._ThreadSource,
        "wait",
        interrupt_once(chasm.drivers._ThreadSource.wait),
    )
    results = pipeline.run(t, cancel=cancel)
    assert cancel.is_set()
    assert [r.result for r in results] == [Result.R_CANCELLED]


def test_pipeline_variables_apply_where_declared():
    t, device = _pipes([("os is given\n", "ok\n")])
    results = chasm.Pipeline([_machine(USE)]).run(t, variables={"os": "given"})
    device.check()
    assert results[0].result is Result.R_SUCCESS


@pytest.mark.parametrize(
    ("second", "problem"),
    [
        ('parameters { variable { name: "os" secret: true } }', "secret"),
        ('parameters { variable { name: "os" value: "x" } }', "initial value"),
    ],
)
def test_pipeline_chaining_rules(second, problem):
    other = _machine(
        second + ' state { name: "Start" case { regexp: "x" goto: "End" } }'
    )
    with pytest.raises(chasm.ValidationError, match=problem):
        chasm.Pipeline([_machine(HARVEST), other], chained_vars={"os"})
