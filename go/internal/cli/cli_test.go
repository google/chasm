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
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// run executes the CLI with args, returning the exit code, stdout and stderr.
func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(args, strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// writeFile writes content to name in a temporary directory and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	return path
}

const validMachineYAML = `name: "valid"
parameters:
  variable:
    - name: "host"
state:
  - name: "Start"
    case:
      - regexp: "(?P<host>\\S+)#"
        goto: "End"
`

func TestVerify(t *testing.T) {
	valid := writeFile(t, "valid.yaml", validMachineYAML)
	invalid := writeFile(t, "invalid.yaml", `name: "invalid"
state:
  - name: "Start"
    case:
      - regexp: "#"
        goto: "Nowhere"
`)

	code, stdout, _ := run(t, "verify", valid)
	if code != ExitOK || !strings.Contains(stdout, `✓ `+valid+`: Machine "valid" verified successfully (2 states, 1 variables)`) {
		t.Errorf("verify valid: code %d, stdout %q", code, stdout)
	}

	code, _, stderr := run(t, "verify", valid, invalid)
	if code != ExitUsage || !strings.Contains(stderr, "Nowhere") || !strings.Contains(stderr, "1 machine(s) failed verification") {
		t.Errorf("verify invalid: code %d, stderr %q", code, stderr)
	}
}

func TestVersion(t *testing.T) {
	code, stdout, _ := run(t, "version")
	if code != ExitOK || !strings.HasPrefix(stdout, "chasm ") {
		t.Errorf("version: code %d, stdout %q", code, stdout)
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	if code, _, stderr := run(t, "frobnicate"); code != ExitUsage || !strings.Contains(stderr, "unknown command") {
		t.Errorf("unknown command: code %d, stderr %q", code, stderr)
	}
}

func TestCompletionIsAvailable(t *testing.T) {
	if code, stdout, _ := run(t, "completion", "bash"); code != ExitOK || !strings.Contains(stdout, "bash completion") {
		t.Errorf("completion bash: code %d", code)
	}
}

func TestConvertRoundTrip(t *testing.T) {
	src := writeFile(t, "m.yaml", validMachineYAML)
	for _, to := range []string{"proto", "json", "yaml", "binary"} {
		t.Run(to, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out")
			if code, _, stderr := run(t, "convert", src, "-t", to, "-o", out); code != ExitOK {
				t.Fatalf("convert -t %s: code %d, stderr %q", to, code, stderr)
			}
			// The converted file (with no extension) must load back, by content sniffing, and verify.
			if code, stdout, stderr := run(t, "verify", out); code != ExitOK || !strings.Contains(stdout, `Machine "valid"`) {
				t.Errorf("verify converted %s: code %d, stdout %q, stderr %q", to, code, stdout, stderr)
			}
		})
	}
}

func TestConvertUsesProtoFieldNames(t *testing.T) {
	src := writeFile(t, "m.yaml", "name: m\nparameters:\n  start_state: Start\nstate:\n  - name: Start\n    case:\n      - goto: End\n")
	for _, to := range []string{"json", "yaml"} {
		if _, stdout, _ := run(t, "convert", src, "-t", to); !strings.Contains(stdout, "start_state") {
			t.Errorf("convert -t %s output lacks start_state: %q", to, stdout)
		}
	}
}

func TestConvertHistory(t *testing.T) {
	src := writeFile(t, "h.textproto", `machine { name: "m" } buffer: "device output"`)
	code, stdout, stderr := run(t, "convert", src, "-t", "json")
	// protojson output has unstable whitespace, so compare without it.
	if code != ExitOK || !strings.Contains(strings.Join(strings.Fields(stdout), ""), `"buffer":"deviceoutput"`) {
		t.Errorf("convert history: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if code, _, stderr := run(t, "convert", src, "--type", "machine"); code != ExitUsage || !strings.Contains(stderr, "conversion failed") {
		t.Errorf("convert history --type machine: code %d, stderr %q", code, stderr)
	}
}
