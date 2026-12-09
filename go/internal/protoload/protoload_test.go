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

package protoload

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

func historyPopulated(m proto.Message) bool {
	h, ok := m.(*pb.History)
	return ok && (h.GetMachine() != nil || len(h.GetEvent()) > 0)
}

func TestDecodeHistory(t *testing.T) {
	tests := []struct {
		path string
		data string
	}{
		{path: "h.textproto", data: `machine { name: "m" } buffer: "out"`},
		{path: "h.json", data: `{"machine": {"name": "m"}, "buffer": "out"}`},
		{path: "h.yaml", data: "machine:\n  name: m\nbuffer: out\n"},
		{path: "no_extension", data: `{"machine": {"name": "m"}, "buffer": "out"}`},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			h := &pb.History{}
			if err := Decode(test.path, []byte(test.data), h, historyPopulated, "History"); err != nil {
				t.Fatalf("Decode() failed: %v", err)
			}
			if h.GetMachine().GetName() != "m" || h.GetBuffer() != "out" {
				t.Errorf("Decode() = %v, want machine m and buffer out", h)
			}
		})
	}
}

func TestDecodeAsRejectsEmpty(t *testing.T) {
	if err := DecodeAs(FormatJSON, []byte(`{}`), &pb.History{}, historyPopulated); !errors.Is(err, ErrEmpty) {
		t.Errorf("DecodeAs({}) error = %v, want ErrEmpty", err)
	}
}

func TestFormatForPath(t *testing.T) {
	for path, want := range map[string]Format{
		"a.YAML": FormatYAML, "a.pb.txt": FormatText, "a.txt": FormatUnknown, "a.pb": FormatBinary,
	} {
		if got := FormatForPath(path); got != want {
			t.Errorf("FormatForPath(%q) = %s, want %s", path, got, want)
		}
	}
}
