// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cli

import (
	"bufio"
	"runtime"
	"strings"
	"testing"

	"github.com/creack/pty"
	"go.bug.st/serial"
	"golang.org/x/term"
)

func TestParseSerialSpec(t *testing.T) {
	tests := []struct {
		spec string
		want string
	}{
		{"/dev/ttyUSB0", "/dev/ttyUSB0,9600,8N1"},
		{"/dev/ttyUSB0,115200", "/dev/ttyUSB0,115200,8N1"},
		{"COM3,9600,7e1", "COM3,9600,7E1"},
		{"/dev/ttyS0,,8O2", "/dev/ttyS0,9600,8O2"},
		{" /dev/ttyS0 , 19200 , 5S1.5 ", "/dev/ttyS0,19200,5S1.5"},
		// Parts may be given in any order.
		{"115200,/dev/ttyUSB0", "/dev/ttyUSB0,115200,8N1"},
		{"7e1,COM3,2400", "COM3,2400,7E1"},
		{"8N2,ttyS0", "ttyS0,9600,8N2"},
		// A path is a port, even if it ends in something framing-like.
		{"/dev/8N1", "/dev/8N1,9600,8N1"},
		{`\\.\COM10,4800`, `\\.\COM10,4800,8N1`},
		{"/dev/ttyUSB0,none", "/dev/ttyUSB0,9600,8N1"},
	}
	for _, test := range tests {
		got, err := parseSerialSpec(test.spec, "")
		if err != nil {
			t.Errorf("parseSerialSpec(%q) failed: %v", test.spec, err)
			continue
		}
		if got.String() != test.want {
			t.Errorf("parseSerialSpec(%q) = %s, want %s", test.spec, got, test.want)
		}
	}
	if got, _ := parseSerialSpec("/dev/ttyUSB0", ""); got.mode != (serial.Mode{BaudRate: 9600, DataBits: 8, Parity: serial.NoParity, StopBits: serial.OneStopBit}) {
		t.Errorf("parseSerialSpec defaults = %+v", got.mode)
	}
}

func TestParseSerialSpecErrors(t *testing.T) {
	for _, spec := range []string{"", ",9600", "/dev/x,fast", "/dev/x,-1", "/dev/x,9600,9N1", "/dev/x,9600,8X1", "/dev/x,9600,8N3", "/dev/x,9600,8N1,extra"} {
		if _, err := parseSerialSpec(spec, ""); err == nil {
			t.Errorf("parseSerialSpec(%q) succeeded, want an error", spec)
		}
	}
	for _, test := range []struct{ spec, want string }{
		{"9600,8N1", "the port is required"},
		{"/dev/a,/dev/b", "port given twice"},
		{"/dev/x,9600,19200", "baud rate given twice"},
		{"/dev/x,8N1,7E1", "framing given twice"},
		{"/dev/x,8X1", "looks like framing"},
		{"/dev/x,rtscts", "flow control \"rtscts\" is not supported"},
	} {
		if _, err := parseSerialSpec(test.spec, ""); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("parseSerialSpec(%q) error = %v, want one containing %q", test.spec, err, test.want)
		}
	}
}

func TestParseSerialSpecEnvDefaults(t *testing.T) {
	tests := []struct {
		spec, defaults, want string
	}{
		{"/dev/ttyUSB0", "115200", "/dev/ttyUSB0,115200,8N1"},
		{"/dev/ttyUSB0", "115200,7E1", "/dev/ttyUSB0,115200,7E1"},
		{"/dev/ttyUSB0", ",7E1", "/dev/ttyUSB0,9600,7E1"},
		{"/dev/ttyUSB0,19200", "115200,7E1", "/dev/ttyUSB0,19200,7E1"},
		{"/dev/ttyUSB0,19200,8N2", "115200,7E1", "/dev/ttyUSB0,19200,8N2"},
		// Defaults may be in any order too, and apply to the parts the spec omits.
		{"8N2,/dev/ttyUSB0", "7E1,115200", "/dev/ttyUSB0,115200,8N2"},
	}
	for _, test := range tests {
		got, err := parseSerialSpec(test.spec, test.defaults)
		if err != nil {
			t.Errorf("parseSerialSpec(%q, %q) failed: %v", test.spec, test.defaults, err)
			continue
		}
		if got.String() != test.want {
			t.Errorf("parseSerialSpec(%q, %q) = %s, want %s", test.spec, test.defaults, got, test.want)
		}
	}
	for _, defaults := range []string{"fast", "9600,9N1", "9600,8N1,extra", "/dev/ttyS1"} {
		if _, err := parseSerialSpec("/dev/ttyUSB0", defaults); err == nil || !strings.Contains(err.Error(), "CHASM_SERIAL_PARAMS") {
			t.Errorf("parseSerialSpec(defaults %q) error = %v, want one naming $CHASM_SERIAL_PARAMS", defaults, err)
		}
	}
}

func TestRunTransportFlagsAreExclusive(t *testing.T) {
	m := writeFile(t, "m.yaml", validMachineYAML)
	if code, _, stderr := run(t, "run", "--spawn", "bash", "--serial", "/dev/null", m); code != ExitUsage || !strings.Contains(stderr, "mutually exclusive") {
		t.Errorf("run --spawn --serial: code %d, stderr %q", code, stderr)
	}
	if code, _, stderr := run(t, "run", m); code != ExitUsage || !strings.Contains(stderr, "one of --spawn, --serial") {
		t.Errorf("run without a transport: code %d, stderr %q", code, stderr)
	}
}

// TestRunSerial runs a machine over --serial against a fake device on the other side of a
// pseudo-terminal, which behaves like a serial line.
func TestRunSerial(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses a Linux pseudo-terminal as the serial port")
	}
	device, port, err := pty.Open()
	if err != nil {
		t.Skipf("pty.Open() failed: %v", err)
	}
	defer device.Close()
	// Keep this end open while the CLI opens the port again by name: on Linux, the device side
	// reads EIO whenever no process has the port open.
	defer port.Close()
	portName := port.Name()
	// Make the line raw, like a serial line: otherwise the pseudo-terminal echoes the device's
	// output back to it until the CLI opens the port (which also sets raw mode).
	if _, err := term.MakeRaw(int(port.Fd())); err != nil {
		t.Fatalf("term.MakeRaw() failed: %v", err)
	}

	go func() {
		device.Write([]byte("login: "))
		sc := bufio.NewScanner(device)
		for sc.Scan() {
			switch strings.TrimRight(sc.Text(), "\r") {
			case "alice":
				device.Write([]byte("Password: "))
			case "s3cret":
				device.Write([]byte("model X1 #"))
			}
		}
	}()

	m := writeFile(t, "login.yaml", loginMachineYAML)
	code, stdout, stderr := run(t, "run", "--serial", portName+",115200", "--username", "alice", "--password", "s3cret", "-o", "result,vars", m)
	if code != ExitOK || !strings.Contains(stdout, "Result: R_SUCCESS") || !strings.Contains(stdout, "model: X1") {
		t.Errorf("run --serial: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
