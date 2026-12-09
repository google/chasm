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
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.bug.st/serial"

	"github.com/google/chasm/go/chasm"
)

// serialSpec is a parsed --serial value.
type serialSpec struct {
	port string
	mode serial.Mode
}

// Defaults for the optional parts of a --serial value.
const (
	defaultBaudRate = 9600
	defaultFraming  = "8N1"
)

// serialParamsEnv names the environment variable that sets defaults for the optional parts of a
// --serial value, in the same form without a port (e.g. "115200" or "115200,7E1").
const serialParamsEnv = "CHASM_SERIAL_PARAMS"

var (
	// framingRE matches framing: data bits, parity and stop bits, e.g. 8N1 or 7e1.5.
	framingRE = regexp.MustCompile(`^(?i)[5-8][NEOMS](1|1\.5|2)$`)
	// nearFramingRE matches parts that were probably meant as framing, to explain why they are
	// invalid rather than taking them as a port.
	nearFramingRE = regexp.MustCompile(`^[0-9][A-Za-z][0-9]`)
	// flowControls are the flow control names of a --serial value. Only "none" is supported, as the
	// serial library has no flow control; they are recognised so that the form matches chasm-py's.
	flowControls = []string{"none", "rtscts", "dsrdtr", "xonxoff"}
)

// serialParts holds the parts of a --serial value (or of its defaults), by kind.
type serialParts struct {
	port, baud, framing string
}

// parseSerialSpec parses a --serial value: the port, and optionally the baud rate, framing and
// flow control, as comma-separated parts in any order, each recognised by its shape:
//
//   - containing "/", "\" or ":": the port (e.g. /dev/ttyUSB0)
//   - digits only: the baud rate (e.g. 115200)
//   - data bits (5-8), parity (N, E, O, M or S) and stop bits (1, 1.5 or 2): the framing (e.g. 7E1)
//   - none, rtscts, dsrdtr or xonxoff: flow control (only none is supported)
//   - anything else: the port (e.g. COM3)
//
// So "/dev/ttyUSB0", "/dev/ttyUSB0,115200", "COM3,9600,7E1" and "7E1,COM3" are all valid. Omitted
// parts are taken from defaults (the value of $CHASM_SERIAL_PARAMS, in the same form without a
// port), and otherwise default to 9600 and 8N1. The Python engine's chasm-py accepts the same form.
func parseSerialSpec(spec, defaults string) (serialSpec, error) {
	parts, err := splitSerialParts(spec, "--serial")
	if err != nil {
		return serialSpec{}, err
	}
	if parts.port == "" {
		return serialSpec{}, fmt.Errorf("invalid --serial %q: the port is required", spec)
	}
	baudFrom, framingFrom := "--serial", "--serial"
	if strings.TrimSpace(defaults) != "" {
		d, err := splitSerialParts(defaults, "$"+serialParamsEnv)
		if err != nil {
			return serialSpec{}, err
		}
		if d.port != "" {
			return serialSpec{}, fmt.Errorf("invalid $%s %q: a port cannot be a default", serialParamsEnv, defaults)
		}
		if parts.baud == "" && d.baud != "" {
			parts.baud, baudFrom = d.baud, "$"+serialParamsEnv
		}
		if parts.framing == "" && d.framing != "" {
			parts.framing, framingFrom = d.framing, "$"+serialParamsEnv
		}
	}

	s := serialSpec{port: parts.port}
	s.mode.BaudRate = defaultBaudRate
	if parts.baud != "" {
		baud, err := strconv.Atoi(parts.baud)
		if err != nil || baud <= 0 {
			return serialSpec{}, fmt.Errorf("invalid %s baud rate %q: expected a positive integer", baudFrom, parts.baud)
		}
		s.mode.BaudRate = baud
	}
	framing := parts.framing
	if framing == "" {
		framing = defaultFraming
	}
	if err := parseFraming(strings.ToUpper(framing), &s.mode); err != nil {
		return serialSpec{}, fmt.Errorf("%s: %w", framingFrom, err)
	}
	return s, nil
}

// splitSerialParts classifies the comma-separated parts of value (a --serial value, or its
// defaults, named by from in errors).
func splitSerialParts(value, from string) (serialParts, error) {
	var p serialParts
	set := func(kind string, field *string, part string) error {
		if *field != "" {
			return fmt.Errorf("invalid %s %q: %s given twice (%q and %q)", from, value, kind, *field, part)
		}
		*field = part
		return nil
	}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		var err error
		switch {
		case part == "":
		case strings.ContainsAny(part, `/\:`):
			err = set("port", &p.port, part)
		case isDigits(part):
			err = set("baud rate", &p.baud, part)
		case framingRE.MatchString(part):
			err = set("framing", &p.framing, part)
		case slices.Contains(flowControls, strings.ToLower(part)):
			if strings.ToLower(part) != "none" {
				err = fmt.Errorf("invalid %s %q: flow control %q is not supported (only none)", from, value, part)
			}
		case nearFramingRE.MatchString(part):
			err = fmt.Errorf("invalid %s %q: %q looks like framing, but framing is data bits (5-8), parity (N, E, O, M, S) and stop bits (1, 1.5, 2), e.g. 8N1", from, value, part)
		default:
			err = set("port", &p.port, part)
		}
		if err != nil {
			return serialParts{}, err
		}
	}
	return p, nil
}

// isDigits reports whether s is a non-empty string of ASCII digits.
func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// parseFraming parses framing such as "8N1" or "7E1.5" into mode.
func parseFraming(framing string, mode *serial.Mode) error {
	bad := func() error {
		return fmt.Errorf("invalid framing %q: expected data bits (5-8), parity (N, E, O, M, S) and stop bits (1, 1.5, 2), e.g. 8N1", framing)
	}
	if len(framing) < 3 {
		return bad()
	}
	switch framing[0] {
	case '5', '6', '7', '8':
		mode.DataBits = int(framing[0] - '0')
	default:
		return bad()
	}
	switch framing[1] {
	case 'N':
		mode.Parity = serial.NoParity
	case 'E':
		mode.Parity = serial.EvenParity
	case 'O':
		mode.Parity = serial.OddParity
	case 'M':
		mode.Parity = serial.MarkParity
	case 'S':
		mode.Parity = serial.SpaceParity
	default:
		return bad()
	}
	switch framing[2:] {
	case "1":
		mode.StopBits = serial.OneStopBit
	case "1.5":
		mode.StopBits = serial.OnePointFiveStopBits
	case "2":
		mode.StopBits = serial.TwoStopBits
	default:
		return bad()
	}
	return nil
}

func (s serialSpec) String() string {
	parity := map[serial.Parity]string{
		serial.NoParity: "N", serial.EvenParity: "E", serial.OddParity: "O",
		serial.MarkParity: "M", serial.SpaceParity: "S",
	}[s.mode.Parity]
	stop := map[serial.StopBits]string{
		serial.OneStopBit: "1", serial.OnePointFiveStopBits: "1.5", serial.TwoStopBits: "2",
	}[s.mode.StopBits]
	return fmt.Sprintf("%s,%d,%d%s%s", s.port, s.mode.BaudRate, s.mode.DataBits, parity, stop)
}

// serialTransport opens the serial port described by spec. Reads block until data arrives;
// closing the port unblocks them.
func serialTransport(spec serialSpec) transport {
	return func(ctx context.Context) (*chasm.Buffer, func() error, error) {
		port, err := serial.Open(spec.port, &spec.mode)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to open serial port %s: %w", spec, err)
		}
		return &chasm.Buffer{In: port, Out: port}, port.Close, nil
	}
}
