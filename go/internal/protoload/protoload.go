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

// Package protoload decodes Chasm protos (such as Machine and History) from files in any of the
// supported serialization formats, using the file name to choose the preferred format and falling
// back to content sniffing.
package protoload

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

// Format is a serialization format for a Chasm proto.
type Format int

// Supported formats.
const (
	FormatUnknown Format = iota
	FormatYAML
	FormatJSON
	FormatText
	FormatBinary
)

func (f Format) String() string {
	switch f {
	case FormatYAML:
		return "YAML"
	case FormatJSON:
		return "JSON"
	case FormatText:
		return "TextProto"
	case FormatBinary:
		return "binary proto"
	default:
		return "unknown"
	}
}

// extensionFormats maps file name suffixes to the format they imply. Suffixes are matched
// case-insensitively against the end of the path, so multi-part suffixes such as ".pb.txt" work.
var extensionFormats = []struct {
	suffix string
	format Format
}{
	{".yaml", FormatYAML},
	{".yml", FormatYAML},
	{".json", FormatJSON},
	{".textproto", FormatText},
	{".prototxt", FormatText},
	{".pb.txt", FormatText},
	{".txtpb", FormatText},
	{".textpb", FormatText},
	{".pb", FormatBinary},
	{".bin", FormatBinary},
	{".binary", FormatBinary},
}

// sniffOrder is the order in which formats are attempted when the format cannot be determined
// from the file name, or the implied format fails to decode. Binary is attempted last, as almost
// any input decodes as some binary proto.
var sniffOrder = []Format{FormatJSON, FormatYAML, FormatText, FormatBinary}

// FormatForPath returns the format implied by the path's suffix, or FormatUnknown.
func FormatForPath(path string) Format {
	lower := strings.ToLower(path)
	for _, ef := range extensionFormats {
		if strings.HasSuffix(lower, ef.suffix) {
			return ef.format
		}
	}
	return FormatUnknown
}

// ReadInput reads the file at path, or stdin if path is "" or "-".
func ReadInput(path string) ([]byte, error) {
	if path == "" || path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

// ErrEmpty indicates that data decoded without error, but contained no content of the expected
// message type.
var ErrEmpty = errors.New("decoded message is empty")

// Decode decodes data into msg, preferring the format implied by path and then sniffing the other
// formats. populated reports whether a decoded message has content, guarding against inputs that
// decode without error but are not of the expected type (e.g. arbitrary bytes as binary proto).
// kind names the message type in errors (e.g. "Machine").
func Decode(path string, data []byte, msg proto.Message, populated func(proto.Message) bool, kind string) error {
	preferred := FormatForPath(path)
	var preferredErr error
	if preferred != FormatUnknown {
		err := DecodeAs(preferred, data, msg, populated)
		if err == nil {
			return nil
		}
		preferredErr = err
	}

	for _, f := range sniffOrder {
		if f == preferred {
			continue // Already attempted.
		}
		if err := DecodeAs(f, data, msg, populated); err == nil {
			return nil
		}
	}

	if preferredErr != nil {
		// Report the error for the format the user evidently intended.
		return fmt.Errorf("failed to decode %q as %s: %w", path, preferred, preferredErr)
	}
	return fmt.Errorf("unable to decode a %s from %q (unrecognized format or empty %s); supported formats are YAML, JSON, TextProto and binary proto", kind, path, strings.ToLower(kind))
}

// DecodeAs decodes data in the given format into msg, which is reset first. Unknown fields are
// rejected.
func DecodeAs(f Format, data []byte, msg proto.Message, populated func(proto.Message) bool) error {
	proto.Reset(msg)
	var err error
	switch f {
	case FormatYAML:
		var jsonData []byte
		if jsonData, err = YAMLToJSON(data); err != nil {
			return fmt.Errorf("failed to convert YAML to JSON: %w", err)
		}
		err = protojson.Unmarshal(jsonData, msg)
	case FormatJSON:
		err = protojson.Unmarshal(data, msg)
	case FormatText:
		err = prototext.Unmarshal(data, msg)
	case FormatBinary:
		err = proto.Unmarshal(data, msg)
	default:
		return fmt.Errorf("unsupported format %s", f)
	}
	if err != nil {
		return err
	}
	if populated != nil && !populated(msg) {
		return ErrEmpty
	}
	return nil
}

// YAMLToJSON converts a YAML document to JSON.
func YAMLToJSON(data []byte) ([]byte, error) {
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return json.Marshal(normalizeYAML(v))
}

// JSONToYAML converts a JSON document to 2-space indented YAML.
func JSONToYAML(data []byte) ([]byte, error) {
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// normalizeYAML converts any map[any]any values (produced by yaml.v3 for
// non-string keys) into map[string]any so encoding/json can marshal them.
func normalizeYAML(v any) any {
	switch x := v.(type) {
	case map[any]any:
		m := make(map[string]any, len(x))
		for k, val := range x {
			m[fmt.Sprint(k)] = normalizeYAML(val)
		}
		return m
	case map[string]any:
		for k, val := range x {
			x[k] = normalizeYAML(val)
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = normalizeYAML(val)
		}
		return x
	default:
		return v
	}
}
