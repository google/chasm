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
	"fmt"

	"google.golang.org/protobuf/proto"

	"github.com/google/chasm/go/internal/protoload"
	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// LoadMachine reads a Chasm FSM configuration from a file, or from stdin if path is "" or "-".
// It decodes the configuration and returns a validated, build-complete Machine instance ready for
// execution.
//
// Supported formats are YAML (.yaml, .yml), JSON (.json), TextProto (.textproto, .prototxt,
// .pb.txt, .txtpb, .textpb) and binary proto (.pb, .bin, .binary). The format implied by the file
// name is attempted first. If the file name implies no format, or the implied format fails to
// decode, the other formats are attempted in turn (content sniffing).
func LoadMachine(path string) (*Machine, error) {
	data, err := protoload.ReadInput(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read machine config file: %w", err)
	}

	pm, err := decodeMachine(path, data)
	if err != nil {
		return nil, err
	}

	m := FromProto(pm)
	if err := m.Build(); err != nil {
		return nil, fmt.Errorf("failed to build machine: %w", err)
	}

	return &m, nil
}

// decodeMachine decodes a Machine proto from data, preferring the format implied by path.
func decodeMachine(path string, data []byte) (*pb.Machine, error) {
	pm := &pb.Machine{}
	if err := protoload.Decode(path, data, pm, isPopulatedMachine, "Machine"); err != nil {
		return nil, err
	}
	return pm, nil
}

// isPopulatedMachine reports whether m (a *pb.Machine) has any content, guarding against inputs
// that decode without error but are not Machine definitions (e.g. arbitrary bytes as binary
// proto).
func isPopulatedMachine(m proto.Message) bool {
	pm, ok := m.(*pb.Machine)
	return ok && (len(pm.GetState()) > 0 || pm.GetName() != "" || pm.GetParameters() != nil)
}
