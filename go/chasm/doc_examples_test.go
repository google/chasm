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

package chasm_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/chasm/go/chasm"
)

// These tests keep the machine examples in the documentation and samples valid: each is loaded
// and validated as a user would load it.

// repoRoot is the repository root, relative to this package.
const repoRoot = "../.."

// fenceRE matches fenced code blocks containing machine definitions.
var fenceRE = regexp.MustCompile("(?s)```(yaml|json|protobuf|textproto)\n(.*?)```")

// statesRE and nameRE match the top level of a machine definition's states and name. Examples
// with both are complete machines; partial snippets (such as a few states) are not checked.
var (
	statesRE = regexp.MustCompile(`(?m)^(state:|state \{|  "state": )`)
	nameRE   = regexp.MustCompile(`(?m)^(name:|  "name": )`)
)

var extensions = map[string]string{"yaml": ".yaml", "json": ".json", "protobuf": ".txtpb", "textproto": ".txtpb"}

func loadSnippet(t *testing.T, name, lang, body string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "machine"+extensions[lang])
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
	if _, err := chasm.LoadMachine(path); err != nil {
		t.Errorf("%s: %v", name, err)
	}
}

func TestDocExamplesLoad(t *testing.T) {
	var files []string
	for _, pattern := range []string{"README.md", "docs/*.md", "spec/*.md"} {
		matches, err := filepath.Glob(filepath.Join(repoRoot, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	checked := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, m := range fenceRE.FindAllStringSubmatch(string(data), -1) {
			if !statesRE.MatchString(m[2]) || !nameRE.MatchString(m[2]) {
				continue
			}
			checked++
			rel, _ := filepath.Rel(repoRoot, f)
			loadSnippet(t, rel+" (block "+string(rune('1'+i))+")", m[1], m[2])
		}
	}
	if checked == 0 {
		t.Fatal("no complete machine examples found")
	}
}

func TestSamplesLoad(t *testing.T) {
	samples, err := filepath.Glob(filepath.Join(repoRoot, "samples", "*.yaml"))
	if err != nil || len(samples) == 0 {
		t.Fatalf("no samples found: %v", err)
	}
	for _, s := range samples {
		if _, err := chasm.LoadMachine(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

// TestCodelabMachineLoads assembles the Juniper codelab's machine from its step-by-step snippets
// (the parameters, then the states) and checks that it loads.
func TestCodelabMachineLoads(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, "docs", "codelab_juniper_ssh.md"))
	if err != nil {
		t.Fatal(err)
	}
	var blocks []string
	for _, m := range fenceRE.FindAllStringSubmatch(string(data), -1) {
		if m[1] == "yaml" {
			blocks = append(blocks, strings.TrimRight(m[2], "\n"))
		}
	}
	if len(blocks) < 2 || !strings.HasPrefix(blocks[1], "state:") {
		t.Fatalf("unexpected codelab structure: want a parameters block, then a block starting with \"state:\", then further states")
	}
	loadSnippet(t, "codelab_juniper_ssh.md (assembled)", "yaml", strings.Join(blocks, "\n")+"\n")
}
