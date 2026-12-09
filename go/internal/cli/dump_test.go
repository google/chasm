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
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

func gatewayMachine() *pb.Machine {
	return pb.Machine_builder{
		Name:       proto.String("Gateway Test"),
		Parameters: pb.Parameters_builder{StartState: proto.String("GetGateway")}.Build(),
		State: []*pb.State{
			pb.State_builder{
				Name: proto.String("GetGateway"),
				Case: []*pb.Case{pb.Case_builder{
					Label:  proto.String("found gateway"),
					Regexp: proto.String(`> to (\S+) via`),
					Goto:   proto.String("PingGateway"),
				}.Build()},
			}.Build(),
			pb.State_builder{
				Name: proto.String("PingGateway"),
				Case: []*pb.Case{pb.Case_builder{
					Label:  proto.String("ping ok"),
					Regexp: proto.String(`0% packet loss`),
					Result: pb.Result_R_SUCCESS.Enum(),
				}.Build()},
			}.Build(),
		},
	}.Build()
}

func TestGenerateMermaid(t *testing.T) {
	got := generateMermaid(gatewayMachine())
	for _, want := range []string{
		"stateDiagram-v2",
		"[*] --> GetGateway",
		"GetGateway --> PingGateway: found gateway",
		"PingGateway --> [*]: ping ok (R_SUCCESS)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generateMermaid() missing %q:\n%s", want, got)
		}
	}
}

func TestTruncateIsRuneSafe(t *testing.T) {
	if got := truncate("ééééééé", 5); got != "éé..." {
		t.Errorf("truncate() = %q, want %q", got, "éé...")
	}
}

func sampleHistory() *pb.History {
	now := time.Now().UnixMilli()
	return pb.History_builder{
		StartTimeMs: proto.Int64(now - 5000),
		EndTimeMs:   proto.Int64(now),
		Buffer:      proto.String("show route 0/0\n> to 192.168.0.1 via eth0\n"),
		Machine: pb.Machine_builder{
			Name: proto.String("GetGateway"),
			Runtime: pb.Runtime_builder{Variable: []*pb.Variable{
				pb.Variable_builder{Name: proto.String("DefaultGateway"), Value: proto.String("192.168.0.1")}.Build(),
				pb.Variable_builder{Name: proto.String("password"), Value: proto.String("hunter2"), Secret: proto.Bool(true)}.Build(),
			}}.Build(),
		}.Build(),
		Event: []*pb.Event{
			pb.Event_builder{TimestampMs: proto.Int64(now - 5000), MachineStart: &pb.MachineStartEvent{}}.Build(),
			pb.Event_builder{
				TimestampMs: proto.Int64(now - 4000),
				StateChange: pb.StateChangeEvent_builder{
					StateName: proto.String("GetGateway"),
					Sent:      proto.String("show route 0/0 exact\n"),
				}.Build(),
			}.Build(),
			pb.Event_builder{
				TimestampMs: proto.Int64(now - 3000),
				CaseMatch: pb.CaseMatchEvent_builder{
					StateName:     proto.String("GetGateway"),
					CaseLabel:     proto.String("matched gateway"),
					MatchedString: proto.String("> to 192.168.0.1 via"),
					ChangedVariable: []*pb.Variable{
						pb.Variable_builder{Name: proto.String("DefaultGateway"), Value: proto.String("192.168.0.1")}.Build(),
					},
				}.Build(),
				LogMessage: proto.String("Found gateway at 192.168.0.1"),
			}.Build(),
			pb.Event_builder{
				TimestampMs: proto.Int64(now),
				MachineEnd: pb.MachineEndEvent_builder{
					Result:        pb.Result_R_SUCCESS.Enum(),
					ResultMessage: proto.String("Gateway discovered"),
				}.Build(),
			}.Build(),
		},
	}.Build()
}

func TestRenderDumpHistory(t *testing.T) {
	var buf bytes.Buffer
	opts := dumpOptions{Events: true, Buffer: true, Result: true, Vars: true, Mermaid: true}
	if err := renderDump(&buf, sampleHistory(), opts); err != nil {
		t.Fatalf("renderDump() failed: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"Result: R_SUCCESS",
		"Result Message: Gateway discovered",
		"DefaultGateway: 192.168.0.1",
		"password: <secret_redacted>",
		`Entered state "GetGateway"`,
		`Matched case matched gateway on "> to 192.168.0.1 via"`,
		`Variable "DefaultGateway" set to "192.168.0.1"`,
		"Log: Found gateway at 192.168.0.1",
		"=== BEGIN BUFFER ===\nshow route 0/0\n",
		"=== Mermaid Diagram:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("renderDump() output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "hunter2") {
		t.Errorf("renderDump() leaked a secret value:\n%s", out)
	}
}

func TestRenderDumpRawWithOtherViews(t *testing.T) {
	var buf bytes.Buffer
	if err := renderDump(&buf, sampleHistory(), dumpOptions{Raw: true, Result: true}); err != nil {
		t.Fatalf("renderDump() failed: %v", err)
	}
	if out := buf.String(); !strings.Contains(out, "start_time_ms:") || !strings.Contains(out, "Result: R_SUCCESS") {
		t.Errorf("renderDump(raw, result) did not render both views:\n%s", out)
	}
}

func TestParseDumpOptions(t *testing.T) {
	if got, _ := parseDumpOptions(nil); got != (dumpOptions{Result: true, Vars: true, Events: true}) {
		t.Errorf("parseDumpOptions(nil) = %+v, want the defaults", got)
	}
	if got, _ := parseDumpOptions([]string{"all"}); got.Raw || !got.Mermaid || !got.Buffer {
		t.Errorf("parseDumpOptions(all) = %+v, want everything except raw", got)
	}
	if _, err := parseDumpOptions([]string{"events,bogus"}); err == nil {
		t.Error("parseDumpOptions(bogus) succeeded, want an error")
	}
}

func TestDumpCommand(t *testing.T) {
	src := writeFile(t, "m.yaml", validMachineYAML)
	code, stdout, stderr := run(t, "dump", src, "-o", "mermaid,vars")
	if code != ExitOK || !strings.Contains(stdout, "[*] --> Start") || !strings.Contains(stdout, "host:") {
		t.Errorf("dump machine: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if code, _, stderr := run(t, "dump", src, "-o", "nope"); code != ExitUsage || !strings.Contains(stderr, "unknown output view") {
		t.Errorf("dump -o nope: code %d, stderr %q", code, stderr)
	}
}
