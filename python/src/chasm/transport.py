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

"""Transports: the byte streams machines run over (spec section 2).

A transport connects a machine to a device. This module provides local
processes run on a pseudo-terminal (`spawn`), TCP connections (`connect`) and
existing file descriptors or binary files (`from_files`). Serial ports are in
`chasm.serialport`.

Any object with the `Transport` methods can be used, for example a wrapper
around an SSH channel.
"""

from collections.abc import Sequence
import errno
import os
import shlex
import socket
import struct
import subprocess
import sys
from typing import BinaryIO
from typing import Protocol
from typing import runtime_checkable


@runtime_checkable
class Transport(Protocol):
    """A bidirectional byte stream to a device."""

    def read(self, max_bytes: int) -> bytes:
        """Reads up to max_bytes, blocking until some data is available.

        Args:
          max_bytes: The most to read.

        Returns:
          The data read, or b"" at the end of the stream.

        Raises:
          OSError: The stream failed.
        """
        ...

    def write(self, data: bytes) -> None:
        """Writes all of data.

        Args:
          data: The data to write.

        Raises:
          OSError: The stream failed.
        """
        ...

    def fileno(self) -> int | None:
        """Returns a file descriptor that selectors can wait on, if any.

        Transports without one are read by a background thread instead.
        """
        ...

    def close(self) -> None:
        """Closes the stream."""
        ...


class _ContextManager:
    """Closes the transport on leaving a `with` block."""

    def close(self) -> None:
        raise NotImplementedError

    def __enter__(self):
        return self

    def __exit__(self, *exc_info) -> None:
        self.close()


def _write_all(fd: int, data: bytes) -> None:
    view = memoryview(data)
    while view:
        n = os.write(fd, view)
        view = view[n:]


class ProcessTransport(_ContextManager):
    """A local process running on a pseudo-terminal. Created by `spawn`."""

    def __init__(self, process: subprocess.Popen[bytes], master_fd: int):
        self.process = process
        self._fd = master_fd

    def read(self, max_bytes: int) -> bytes:
        try:
            return os.read(self._fd, max_bytes)
        except OSError as e:
            # Linux reports EIO on the terminal once the process has exited.
            if e.errno == errno.EIO:
                return b""
            raise

    def write(self, data: bytes) -> None:
        _write_all(self._fd, data)

    def fileno(self) -> int:
        return self._fd

    def close(self, timeout: float = 2.0) -> None:
        """Terminates the process if it is still running, and closes."""
        # Close the terminal first: on macOS a process may not finish exiting,
        # even when killed, while its terminal is open with output unread.
        if self._fd >= 0:
            os.close(self._fd)
            self._fd = -1
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()


def spawn(
    command: str | Sequence[str],
    *,
    env: dict[str, str] | None = None,
    cwd: str | None = None,
    rows: int = 24,
    columns: int = 80,
) -> ProcessTransport:
    """Runs a command on a new pseudo-terminal, as an interactive user would.

    The terminal becomes the process's controlling terminal, so programs that
    prompt on it (such as ssh asking for a password) work. Requires a POSIX
    system.

    Args:
      command: The command, as a shell-style string (for example
        "ssh admin@router" or "picocom -b 9600 /dev/ttyUSB0") or a sequence of
        arguments.
      env: The environment, if not the current one.
      cwd: The working directory, if not the current one.
      rows: The terminal height.
      columns: The terminal width.

    Returns:
      The transport.

    Raises:
      OSError: The command could not be started, or the system has no
        pseudo-terminals.
    """
    if sys.platform == "win32":
        raise OSError(
            "spawn needs a POSIX pseudo-terminal; on Windows, connect to the"
            " device with connect() or a serial port instead"
        )
    import fcntl  # POSIX only.
    import pty
    import termios

    args = shlex.split(command) if isinstance(command, str) else list(command)
    if not args:
        raise ValueError("no command given")
    master, slave = pty.openpty()
    try:
        fcntl.ioctl(
            slave, termios.TIOCSWINSZ, struct.pack("HHHH", rows, columns, 0, 0)
        )

        def make_controlling_terminal() -> None:
            # Runs in the child after setsid(), with the terminal as stdin.
            # subprocess has no other way to set a controlling terminal. This
            # only calls an already imported function, which is safe even if
            # the parent has other threads.
            fcntl.ioctl(0, termios.TIOCSCTTY, 0)

        process = subprocess.Popen(
            args,
            stdin=slave,
            stdout=slave,
            stderr=slave,
            env=env,
            cwd=cwd,
            start_new_session=True,
            preexec_fn=make_controlling_terminal,
        )
    except BaseException:
        os.close(master)
        raise
    finally:
        os.close(slave)
    return ProcessTransport(process, master)


class SocketTransport(_ContextManager):
    """A TCP (or other stream socket) connection. Created by `connect`."""

    def __init__(self, sock: socket.socket):
        self.socket = sock

    def read(self, max_bytes: int) -> bytes:
        return self.socket.recv(max_bytes)

    def write(self, data: bytes) -> None:
        self.socket.sendall(data)

    def fileno(self) -> int:
        return self.socket.fileno()

    def close(self) -> None:
        try:
            self.socket.shutdown(socket.SHUT_RDWR)
        except OSError:
            pass  # Already disconnected.
        self.socket.close()


def connect(host: str, port: int, *, timeout: float = 10.0) -> SocketTransport:
    """Opens a TCP connection, for example to a console server's raw port.

    Args:
      host: The host name or address.
      port: The port.
      timeout: How long to wait for the connection to be established.

    Returns:
      The transport.

    Raises:
      OSError: The connection failed.
    """
    sock = socket.create_connection((host, port), timeout=timeout)
    sock.settimeout(None)
    return SocketTransport(sock)


class FileTransport(_ContextManager):
    """File descriptors or binary files. Created by `from_files`."""

    def __init__(
        self,
        read_file: int | BinaryIO,
        write_file: int | BinaryIO,
        *,
        close: bool,
    ):
        self._read = read_file
        self._write = write_file
        self._close = close
        self._read_fd = _fileno(read_file)

    def read(self, max_bytes: int) -> bytes:
        if self._read_fd is not None:
            return os.read(self._read_fd, max_bytes)
        return self._read.read1(max_bytes)  # type: ignore[union-attr]

    def write(self, data: bytes) -> None:
        if isinstance(self._write, int):
            _write_all(self._write, data)
        else:
            self._write.write(data)
            self._write.flush()

    def fileno(self) -> int | None:
        return self._read_fd

    def close(self) -> None:
        if not self._close:
            return
        for f in {
            id(self._read): self._read,
            id(self._write): self._write,
        }.values():
            if isinstance(f, int):
                os.close(f)
            else:
                f.close()


def from_files(
    read_file: int | BinaryIO,
    write_file: int | BinaryIO | None = None,
    *,
    close: bool = False,
) -> FileTransport:
    """Uses existing file descriptors or binary files as a transport.

    Args:
      read_file: The descriptor or file to read device output from.
      write_file: The descriptor or file to write to; defaults to read_file.
      close: Whether closing the transport closes them.

    Returns:
      The transport.
    """
    return FileTransport(
        read_file, read_file if write_file is None else write_file, close=close
    )


def _fileno(f: int | BinaryIO) -> int | None:
    if isinstance(f, int):
        return f
    try:
        return f.fileno()
    except (AttributeError, OSError, ValueError):
        return None
