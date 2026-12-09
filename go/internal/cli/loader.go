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
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/ghodss/yaml"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"github.com/google/chasm/go/internal/protoload"
	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// loadMachineProto loads a Machine proto from a file (or stdin for "" or "-") in any supported
// format, without building it.
func loadMachineProto(path string) (*pb.Machine, error) {
	data, err := protoload.ReadInput(path)
	if err != nil {
		return nil, err
	}
	pm := &pb.Machine{}
	if err := protoload.Decode(path, data, pm, machinePopulated, "Machine"); err != nil {
		return nil, err
	}
	return pm, nil
}

func machinePopulated(m proto.Message) bool {
	pm, ok := m.(*pb.Machine)
	return ok && (len(pm.GetState()) > 0 || pm.GetName() != "" || pm.GetParameters() != nil)
}

// loadHistoryProto loads a History proto from a file (or stdin for "" or "-").
func loadHistoryProto(path string) (*pb.History, error) {
	data, err := protoload.ReadInput(path)
	if err != nil {
		return nil, err
	}
	h := &pb.History{}
	if err := protoload.Decode(path, data, h, historyPopulated, "History"); err != nil {
		return nil, err
	}
	return h, nil
}

func historyPopulated(m proto.Message) bool {
	h, ok := m.(*pb.History)
	return ok && (h.GetMachine() != nil || len(h.GetEvent()) > 0 || h.GetBuffer() != "")
}

// loadAny loads a Machine or a History from a file (or stdin for "" or "-"), detecting the type.
// Unknown fields are rejected when decoding, so the two types are distinguished by content.
func loadAny(path string) (proto.Message, error) {
	data, err := protoload.ReadInput(path)
	if err != nil {
		return nil, err
	}
	return decodeAny(path, data)
}

// decodeAny decodes a Machine or a History from data, as loadAny.
func decodeAny(path string, data []byte) (proto.Message, error) {
	pm := &pb.Machine{}
	machineErr := protoload.Decode(path, data, pm, machinePopulated, "Machine")
	if machineErr == nil {
		return pm, nil
	}
	h := &pb.History{}
	if err := protoload.Decode(path, data, h, historyPopulated, "History"); err == nil {
		return h, nil
	}
	return nil, fmt.Errorf("%w (also not a History)", machineErr)
}

// formatProto serializes msg in the named format: proto/textproto, json, yaml or binary/bin. JSON
// and YAML use the proto field names (e.g. start_state), as in the documentation and samples.
func formatProto(msg proto.Message, format string) ([]byte, error) {
	switch strings.ToLower(format) {
	case "proto", "textproto", "":
		return prototext.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(msg)
	case "json":
		return protojson.MarshalOptions{Multiline: true, Indent: "  ", UseProtoNames: true}.Marshal(msg)
	case "yaml":
		j, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(msg)
		if err != nil {
			return nil, err
		}
		return yaml.JSONToYAML(j)
	case "bin", "binary":
		return proto.Marshal(msg)
	default:
		return nil, fmt.Errorf("unsupported target format %q (expected proto, json, yaml or binary)", format)
	}
}

// saveRun writes a run's histories to path as JSON Lines: one History (JSON, proto field names)
// per line.
func saveRun(path string, histories []*pb.History) error {
	var b bytes.Buffer
	for _, h := range histories {
		line, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(h)
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		return fmt.Errorf("failed to save the run to %q: %w", path, err)
	}
	return nil
}

// parseRun parses a saved run (JSON Lines, one History per line). Blank lines are ignored.
func parseRun(data []byte) ([]*pb.History, error) {
	var histories []*pb.History
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		h := &pb.History{}
		if err := protoload.DecodeAs(protoload.FormatJSON, line, h, historyPopulated); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		histories = append(histories, h)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(histories) == 0 {
		return nil, fmt.Errorf("no histories found")
	}
	return histories, nil
}
