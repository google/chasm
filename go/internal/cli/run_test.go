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
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/chasm/go/chasm"
)

// fakeDevice is an in-process device: for each line it receives, it writes the response for the
// first matching prefix in replies.
type fakeDevice struct {
	greeting string
	replies  map[string]string

	mu       sync.Mutex
	received []string
}

func (d *fakeDevice) transport() transport {
	return func(ctx context.Context) (*chasm.Buffer, func() error, error) {
		devR, cliW := io.Pipe() // CLI -> device
		cliR, devW := io.Pipe() // device -> CLI
		go func() {
			if d.greeting != "" {
				devW.Write([]byte(d.greeting))
			}
			sc := bufio.NewScanner(devR)
			for sc.Scan() {
				line := strings.TrimRight(sc.Text(), "\r")
				d.mu.Lock()
				d.received = append(d.received, line)
				d.mu.Unlock()
				for prefix, reply := range d.replies {
					if strings.HasPrefix(line, prefix) {
						devW.Write([]byte(reply))
						break
					}
				}
			}
		}()
		closer := func() error {
			cliW.Close()
			devW.Close()
			return nil
		}
		return &chasm.Buffer{In: cliR, Out: cliW}, closer, nil
	}
}

func (d *fakeDevice) lines() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.received...)
}

// useDevice makes run use d instead of spawning a command, for the duration of the test.
func useDevice(t *testing.T, d *fakeDevice) {
	t.Helper()
	orig := newTransport
	newTransport = func(*runOptions) (transport, error) { return d.transport(), nil }
	t.Cleanup(func() { newTransport = orig })
}

const loginMachineYAML = `name: "login"
parameters:
  default_timeout_ms: 2000
  global_timeout_ms: 5000
  variable:
    - name: "username"
    - name: "password"
      secret: true
    - name: "model"
state:
  - name: "Start"
    case:
      - regexp: "login:"
        send: "{{{V.username.Value}}}\n"
        goto: "Password"
  - name: "Password"
    case:
      - regexp: "Password:"
        send: "{{{V.password.Value}}}\n"
        goto: "Prompt"
  - name: "Prompt"
    case:
      - regexp: "model (?P<model>\\S+)\\s*#"
        result: R_SUCCESS
        goto: "End"
`

func loginDevice() *fakeDevice {
	return &fakeDevice{
		greeting: "login: ",
		replies:  map[string]string{"alice": "Password: ", "s3cret": "model X1 #"},
	}
}

func TestRunSucceeds(t *testing.T) {
	d := loginDevice()
	useDevice(t, d)
	m := writeFile(t, "login.yaml", loginMachineYAML)

	code, stdout, stderr := run(t, "run", "--username", "alice", "--password", "s3cret", "-o", "result,vars", m)
	if code != ExitOK {
		t.Fatalf("run: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, want := range []string{"STARTING MACHINE [login]", "Result: R_SUCCESS", "model: X1", "password: <secret_redacted>"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("run output missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "s3cret") {
		t.Errorf("run output leaked the password:\n%s", stdout)
	}
	if got := d.lines(); len(got) != 2 || got[0] != "alice" || got[1] != "s3cret" {
		t.Errorf("device received %q, want [alice s3cret]", got)
	}
}

func TestRunFailureExitCode(t *testing.T) {
	useDevice(t, &fakeDevice{greeting: "nothing useful\n"})
	m := writeFile(t, "timeout.yaml", `name: "timeout"
parameters:
  default_timeout_ms: 200
state:
  - name: "Start"
    case:
      - regexp: "never_matches"
        goto: "End"
`)
	code, stdout, _ := run(t, "run", "-o", "result", m)
	if code != ExitMachineFailed || !strings.Contains(stdout, "Result: R_TIMEOUT") {
		t.Errorf("run: code %d (want %d), stdout %q", code, ExitMachineFailed, stdout)
	}
}

func TestRunPromptsForPassword(t *testing.T) {
	useDevice(t, loginDevice())
	m := writeFile(t, "login.yaml", loginMachineYAML)
	var stdout, stderr strings.Builder
	code := Execute([]string{"run", "--username", "alice", "-o", "result", m}, strings.NewReader("s3cret\n"), &stdout, &stderr)
	if code != ExitOK || !strings.Contains(stderr.String(), "Enter password") {
		t.Errorf("run: code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestRunRejectsUndeclaredVariable(t *testing.T) {
	useDevice(t, loginDevice())
	m := writeFile(t, "login.yaml", loginMachineYAML)
	code, _, stderr := run(t, "run", "--nopass", "--vars", "nosuch=1", m)
	if code != ExitUsage || !strings.Contains(stderr, `variable "nosuch" is not declared`) {
		t.Errorf("run: code %d, stderr %q", code, stderr)
	}
}

func TestRunChainsVariablesAndAcceptsKebabCase(t *testing.T) {
	d := &fakeDevice{greeting: "os=Linux\n", replies: map[string]string{"echo": "done\n"}}
	useDevice(t, d)
	m1 := writeFile(t, "m1.yaml", `name: "m1"
parameters:
  variable:
    - name: "os"
state:
  - name: "Start"
    case:
      - regexp: "os=(?P<os>\\w+)"
        result: R_SUCCESS
        goto: "End"
`)
	m2 := writeFile(t, "m2.yaml", `name: "m2"
parameters:
  variable:
    - name: "os"
state:
  - name: "Start"
    send_first: "echo {{{V.os.Value}}}\n"
    case:
      - regexp: "done"
        result: R_SUCCESS
        goto: "End"
`)
	code, stdout, stderr := run(t, "run", "--chained-vars", "os", "-o", "result", m1, m2)
	if code != ExitOK {
		t.Fatalf("run: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := d.lines(); len(got) != 1 || got[0] != "echo Linux" {
		t.Errorf("device received %q, want [echo Linux]", got)
	}
}

func TestRunStreamsEventsBeforeSummary(t *testing.T) {
	useDevice(t, loginDevice())
	m := writeFile(t, "login.yaml", loginMachineYAML)
	code, stdout, _ := run(t, "run", "--username", "alice", "--password", "s3cret", "--stream", "events", "-o", "result", m)
	end := strings.Index(stdout, "Result: R_SUCCESS")
	streamed := strings.LastIndex(stdout, "MachineEnd")
	if code != ExitOK || streamed < 0 || end < 0 || streamed > end {
		t.Errorf("run --stream events: code %d; want the streamed MachineEnd event before the summary:\n%s", code, stdout)
	}
}

func TestRunCancelledByContext(t *testing.T) {
	useDevice(t, &fakeDevice{greeting: "waiting\n"})
	m := writeFile(t, "wait.yaml", `name: "wait"
parameters:
  default_timeout_ms: 5000
state:
  - name: "Start"
    case:
      - regexp: "never_matches"
        goto: "End"
`)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var stdout, stderr strings.Builder
	code := executeContext(ctx, []string{"run", "-o", "result", m}, strings.NewReader(""), &stdout, &stderr)
	if code != ExitMachineFailed || !strings.Contains(stdout.String(), "Result: R_CANCELLED") {
		t.Errorf("cancelled run: code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestRunWithoutResultSucceeds(t *testing.T) {
	useDevice(t, &fakeDevice{greeting: "ready\n"})
	m := writeFile(t, "noresult.yaml", `name: "noresult"
state:
  - name: "Start"
    case:
      - regexp: "ready"
        goto: "End"
`)
	if code, stdout, _ := run(t, "run", "-o", "result", m); code != ExitOK || !strings.Contains(stdout, "Result: R_UNKNOWN") {
		t.Errorf("run without result: code %d, stdout %q", code, stdout)
	}
}

// TestRunSpawnedCommandExitIsEOF checks that a spawned command exiting is seen as the end of the
// stream (S_EOF), not as a read error.
func TestRunSpawnedCommandExitIsEOF(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a pseudo-terminal")
	}
	m := writeFile(t, "eof.yaml", `name: "eof"
parameters:
  default_timeout_ms: 5000
state:
  - name: "Start"
    case:
      - regexp: "never_matches"
        goto: "End"
`)
	code, stdout, stderr := run(t, "run", "--spawn", "echo bye", "-o", "result", m)
	if code != ExitMachineFailed || !strings.Contains(stdout, "EOF received in state 'Start'") {
		t.Errorf("run --spawn 'echo bye': code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRedactingWriterSplitSecret(t *testing.T) {
	var out strings.Builder
	w := &redactingWriter{w: &out}
	w.setSecrets(func() []string { return []string{"s3cret"} })
	for _, chunk := range []string{"password is s3", "cret, again s", "3cret", " done s3"} {
		w.Write([]byte(chunk))
	}
	w.Flush()
	if got, want := out.String(), "password is <secret_redacted>, again <secret_redacted> done s3"; got != want {
		t.Errorf("redacted output = %q, want %q", got, want)
	}
}

func TestRunStreamRedactsHarvestedSecret(t *testing.T) {
	useDevice(t, &fakeDevice{greeting: "token=abc123\n", replies: map[string]string{"show": "your token is abc123\ndone\n"}})
	m := writeFile(t, "token.yaml", `name: "token"
parameters:
  variable:
    - name: "token"
      secret: true
state:
  - name: "Start"
    case:
      - regexp: "token=(?P<token>\\w+)"
        send: "show\n"
        goto: "Done"
  - name: "Done"
    case:
      - regexp: "done"
        result: R_SUCCESS
        goto: "End"
`)
	code, stdout, stderr := run(t, "run", "--stream", "buffer", "-o", "result", m)
	if code != ExitOK {
		t.Fatalf("run: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// The first occurrence is how the secret is learnt, so only later occurrences can be redacted.
	if !strings.Contains(stdout, "your token is <secret_redacted>") {
		t.Errorf("run --stream buffer did not redact the harvested secret:\n%s", stdout)
	}
}

func TestRunPasswordSources(t *testing.T) {
	m := writeFile(t, "login.yaml", loginMachineYAML)
	pwFile := writeFile(t, "pw", "s3cret\nignored\n")

	useDevice(t, loginDevice())
	if code, _, stderr := run(t, "run", "--username", "alice", "--password_file", pwFile, "-o", "result", m); code != ExitOK || strings.Contains(stderr, "warning") {
		t.Errorf("--password_file: code %d, stderr %q", code, stderr)
	}

	useDevice(t, loginDevice())
	t.Setenv("CHASM_PASSWORD", "s3cret")
	if code, _, stderr := run(t, "run", "--username", "alice", "-o", "result", m); code != ExitOK || strings.Contains(stderr, "Enter password") {
		t.Errorf("$CHASM_PASSWORD: code %d, stderr %q", code, stderr)
	}

	useDevice(t, loginDevice())
	if code, _, stderr := run(t, "run", "--username", "alice", "--password", "s3cret", "-o", "result", m); code != ExitOK || !strings.Contains(stderr, "warning: --password is visible") {
		t.Errorf("--password: code %d, stderr %q", code, stderr)
	}

	if code, _, stderr := run(t, "run", "--password", "a", "--password_file", pwFile, m); code != ExitUsage || !strings.Contains(stderr, "mutually exclusive") {
		t.Errorf("--password with --password_file: code %d, stderr %q", code, stderr)
	}
}

func TestRunVarAllowsCommas(t *testing.T) {
	d := &fakeDevice{greeting: "ready\n", replies: map[string]string{"echo": "done\n"}}
	useDevice(t, d)
	m := writeFile(t, "echo.yaml", `name: "echo"
parameters:
  variable:
    - name: "msg"
state:
  - name: "Start"
    send_first: "echo {{{V.msg.Value}}}\n"
    case:
      - regexp: "done"
        result: R_SUCCESS
        goto: "End"
`)
	if code, stdout, stderr := run(t, "run", "--var", "msg=a,b,c", "-o", "result", m); code != ExitOK {
		t.Fatalf("run --var: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := d.lines(); len(got) != 1 || got[0] != "echo a,b,c" {
		t.Errorf("device received %q, want [echo a,b,c]", got)
	}
}

// TestRunCommandAfterDash runs a command given after "--" whose argument contains spaces.
func TestRunCommandAfterDash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a pseudo-terminal")
	}
	m := writeFile(t, "dash.yaml", `name: "dash"
parameters:
  default_timeout_ms: 5000
state:
  - name: "Start"
    case:
      - regexp: "one two  three"
        result: R_SUCCESS
        goto: "End"
`)
	code, stdout, stderr := run(t, "run", "-o", "result", m, "--", "printf", "%s\n", "one two  three")
	if code != ExitOK || !strings.Contains(stdout, "Result: R_SUCCESS") {
		t.Errorf("run -- printf: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if code, _, stderr := run(t, "run", "--spawn", "bash", m, "--", "bash"); code != ExitUsage || !strings.Contains(stderr, "mutually exclusive") {
		t.Errorf("run --spawn with --: code %d, stderr %q", code, stderr)
	}
}

func TestRunSaveAndDump(t *testing.T) {
	useDevice(t, loginDevice())
	m := writeFile(t, "login.yaml", loginMachineYAML)
	saved := filepath.Join(t.TempDir(), "run.jsonl")
	if code, stdout, stderr := run(t, "run", "--username", "alice", "--password", "s3cret", "--save", saved, "-o", "result", m, m); code != ExitMachineFailed && code != ExitOK {
		t.Fatalf("run --save: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	data, err := os.ReadFile(saved)
	if err != nil {
		t.Fatalf("ReadFile(saved) failed: %v", err)
	}
	if strings.Contains(string(data), "s3cret") {
		t.Errorf("saved run contains the password:\n%s", data)
	}
	code, stdout, stderr := run(t, "dump", saved, "-o", "result,vars")
	if code != ExitOK || strings.Count(stdout, "MACHINE: login") != 2 || !strings.Contains(stdout, "model: X1") {
		t.Errorf("dump saved run: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if code, _, stderr := run(t, "convert", saved); code != ExitUsage || !strings.Contains(stderr, "saved run of 2 histories") {
		t.Errorf("convert saved run: code %d, stderr %q", code, stderr)
	}
	if code, stdout, _ := run(t, "dump", saved, "-o", "raw"); code != ExitOK || strings.Contains(stdout, "s3cret") {
		t.Errorf("dump -o raw of a saved run: code %d, or leaked the password:\n%s", code, stdout)
	}
}
