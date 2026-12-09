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

package chasm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

func TestLoadMachine(t *testing.T) {
	tempDir := t.TempDir()

	yamlContent := `
name: "yaml-machine"
description: "A machine loaded from YAML"
version: "1.0"
parameters:
  start_state: "Start"
state:
  - name: "Start"
    case:
      - regexp: "hello"
        goto: "End"
`

	jsonContent := `{
  "name": "json-machine",
  "description": "A machine loaded from JSON",
  "version": "1.0",
  "parameters": {
    "startState": "Start"
  },
  "state": [
    {
      "name": "Start",
      "case": [
        {
          "regexp": "hello",
          "goto": "End"
        }
      ]
    }
  ]
}`

	textpbContent := `
name: "textpb-machine"
description: "A machine loaded from TextProto"
version: "1.0"
parameters {
  start_state: "Start"
}
state {
  name: "Start"
  case {
    regexp: "hello"
    goto: "End"
  }
}
`

	binaryContent, err := proto.Marshal(pb.Machine_builder{
		Name:       proto.String("binary-machine"),
		Parameters: pb.Parameters_builder{StartState: proto.String("Start")}.Build(),
		State: []*pb.State{pb.State_builder{
			Name: proto.String("Start"),
			Case: []*pb.Case{pb.Case_builder{Regexp: proto.String("hello"), Goto: proto.String("End")}.Build()},
		}.Build()},
	}.Build())
	if err != nil {
		t.Fatalf("proto.Marshal() failed: %v", err)
	}

	tests := []struct {
		name     string
		filename string
		content  string
		wantName string
	}{
		{
			name:     "YAML Loader",
			filename: "machine.yaml",
			content:  yamlContent,
			wantName: "yaml-machine",
		},
		{
			name:     "YML Loader",
			filename: "machine.yml",
			content:  yamlContent,
			wantName: "yaml-machine",
		},
		{
			name:     "JSON Loader",
			filename: "machine.json",
			content:  jsonContent,
			wantName: "json-machine",
		},
		{
			name:     "TextProto Loader (.textpb)",
			filename: "machine.textpb",
			content:  textpbContent,
			wantName: "textpb-machine",
		},
		{
			name:     "TextProto Loader (.txtpb)",
			filename: "machine.txtpb",
			content:  textpbContent,
			wantName: "textpb-machine",
		},
		{
			name:     "TextProto Loader (.textproto)",
			filename: "machine.textproto",
			content:  textpbContent,
			wantName: "textpb-machine",
		},
		{
			name:     "TextProto Loader (.prototxt)",
			filename: "machine.prototxt",
			content:  textpbContent,
			wantName: "textpb-machine",
		},
		{
			name:     "TextProto Loader (.pb.txt)",
			filename: "machine.pb.txt",
			content:  textpbContent,
			wantName: "textpb-machine",
		},
		{
			name:     "Upper case extension",
			filename: "machine.JSON",
			content:  jsonContent,
			wantName: "json-machine",
		},
		{
			name:     "Binary Loader (.pb)",
			filename: "machine.pb",
			content:  string(binaryContent),
			wantName: "binary-machine",
		},
		{
			name:     "Sniffed JSON (unknown extension)",
			filename: "machine.conf",
			content:  jsonContent,
			wantName: "json-machine",
		},
		{
			name:     "Sniffed YAML (no extension)",
			filename: "machine",
			content:  yamlContent,
			wantName: "yaml-machine",
		},
		{
			name:     "Sniffed TextProto (mismatched .json extension)",
			filename: "machine-really-textproto.json",
			content:  textpbContent,
			wantName: "textpb-machine",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(tempDir, tc.filename)
			if err := os.WriteFile(path, []byte(tc.content), 0644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}

			m, err := LoadMachine(path)
			if err != nil {
				t.Fatalf("LoadMachine() failed: %v", err)
			}

			if m.Name != tc.wantName {
				t.Errorf("Machine.Name = %q, want %q", m.Name, tc.wantName)
			}
			if m.Parameters.StartState != "Start" {
				t.Errorf("Machine.Parameters.StartState = %q, want 'Start'", m.Parameters.StartState)
			}
			if len(m.States) != 2 || m.States[0].Name != "Start" || m.States[1].Name != "End" {
				t.Errorf("Expected 2 states ('Start' and 'End'), got: %v", m.States)
			}
		})
	}
}

func TestLoadMachineUnrecognized(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "machine.txt")
	if err := os.WriteFile(path, []byte("some content"), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	_, err := LoadMachine(path)
	if err == nil {
		t.Fatal("Expected LoadMachine to fail for unrecognized content, but it succeeded")
	}
	if !strings.Contains(err.Error(), "unable to decode") {
		t.Errorf("LoadMachine() error = %v, want it to contain %q", err, "unable to decode")
	}
}

// TestLoadMachineReportsPreferredFormatError verifies that when the file name implies a format,
// and no format can decode the file, the error from the implied format is reported (rather than a
// generic error), as it is the most useful diagnostic.
func TestLoadMachineReportsPreferredFormatError(t *testing.T) {
	tempDir := t.TempDir()
	path := filepath.Join(tempDir, "machine.json")
	// Valid JSON, but with a field that is not in the schema.
	if err := os.WriteFile(path, []byte(`{"name": "m", "no_such_field": 1}`), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	_, err := LoadMachine(path)
	if err == nil {
		t.Fatal("Expected LoadMachine to fail for an unknown field, but it succeeded")
	}
	for _, want := range []string{"as JSON", "no_such_field"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("LoadMachine() error = %v, want it to contain %q", err, want)
		}
	}
}
