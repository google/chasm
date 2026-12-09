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
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

var emptyProtoMachine = pb.Machine_builder{
	Parameters: pb.Parameters_builder{}.Build(),
}.Build()

var basicProtoMachine = pb.Machine_builder{
	Name: proto.String("Name"),
	State: []*pb.State{
		pb.State_builder{
			Name: proto.String("Name"),
			Mode: pb.State_C_ANY.Enum(),
			Case: []*pb.Case{
				pb.Case_builder{
					Label:  proto.String("timeout case"),
					Signal: pb.Signal_S_TIMEOUT.Enum(),
					Goto:   proto.String("End"),
				}.Build(),
			}}.Build(),
	},
	Parameters: pb.Parameters_builder{}.Build(),
}.Build()

var fullProtoMachine = pb.Machine_builder{
	Name:        proto.String("Name"),
	Description: proto.String("Description"),
	Version:     proto.String("Version"),
	State: []*pb.State{
		pb.State_builder{
			Name: proto.String("Name"),
			Mode: pb.State_C_ANY.Enum(),
			Case: []*pb.Case{
				pb.Case_builder{
					Signal: pb.Signal_S_TIMEOUT.Enum(),
					Goto:   proto.String("End"),
				}.Build(),
			}}.Build(),
		pb.State_builder{
			Name:        proto.String("Name2"),
			Mode:        pb.State_C_ANY.Enum(),
			MaxAttempts: proto.Int32(10),
			Case: []*pb.Case{
				pb.Case_builder{
					Goto: proto.String("End"),
				}.Build(),
			}}.Build(),
		pb.State_builder{
			Name:       proto.String("Name3"),
			SendFirst:  proto.String("SendFirst"),
			Mode:       pb.State_C_SEQUENCE.Enum(),
			TimeoutMs:  proto.Int64(1000),
			PreSleepMs: proto.Int64(1000),
			Case: []*pb.Case{
				pb.Case_builder{
					Signal:        pb.Signal_S_ERROR.Enum(),
					SignalReason:  proto.String("a signal reason"),
					PreSleepMs:    proto.Int64(1000),
					Send:          proto.String("Send"),
					PostSleepMs:   proto.Int64(1000),
					Flush:         proto.Bool(true),
					Result:        pb.Result_R_FAILURE.Enum(),
					ResultMessage: proto.String("ResultMessage"),
					LogMessage:    proto.String("LogMessage"),
					SetVariable: []*pb.Variable{
						pb.Variable_builder{
							Name:  proto.String("Variable"),
							Value: proto.String("Value2"),
						}.Build(),
					},
					SetTimeoutMs: proto.Int64(1000),
					Goto:         proto.String("End"),
				}.Build(),
				pb.Case_builder{
					Regexp:   proto.String("Regexp"),
					MatchVar: proto.String("Variable"),
					Goto:     proto.String("End"),
				}.Build(),
			}}.Build(),
	},
	Parameters: pb.Parameters_builder{
		StartState:       proto.String("StartState"),
		DefaultTimeoutMs: proto.Int64(1000),
		GlobalTimeoutMs:  proto.Int64(2000),
		Variable: []*pb.Variable{
			pb.Variable_builder{
				Name:   proto.String("Variable"),
				Value:  proto.String("Value"),
				Secret: proto.Bool(true),
			}.Build(),
		},
	}.Build(),
	Runtime: pb.Runtime_builder{
		CurrentState:  proto.String("Name3"),
		Result:        pb.Result_R_FAILURE.Enum(),
		ResultMessage: proto.String("ResultMessage"),
		StateAttempts: proto.Int32(2),
		Variable: []*pb.Variable{
			pb.Variable_builder{
				Name:   proto.String("Variable"),
				Value:  proto.String("Value2"),
				Secret: proto.Bool(true),
			}.Build(),
		},
	}.Build(),
}.Build()

var emptyGoMachine = Machine{
	Parameters: Parameters{
		Variables: Variables{},
	},
}

var basicGoMachine = Machine{
	Name: "Name",
	States: []*State{
		&State{
			Name: "Name",
			Cases: []*Case{
				&Case{
					Label:       "timeout case",
					SetVariable: make(map[string]string),
					Signal:      SignalTimeout,
					Goto:        "End",
				},
			},
		},
	},
	Parameters: Parameters{
		Variables: Variables{},
	},
}

var fullGoMachine = Machine{
	Name:        "Name",
	Description: "Description",
	Version:     "Version",
	States: []*State{
		&State{
			Name: "Name",
			Cases: []*Case{
				&Case{
					SetVariable: make(map[string]string),
					Signal:      SignalTimeout,
					Goto:        "End",
				},
			},
		},
		&State{
			Name:        "Name2",
			MaxAttempts: 10,
			Cases: []*Case{
				&Case{
					SetVariable: make(map[string]string),
					Goto:        "End",
				},
			},
		},
		&State{
			Name:        "Name3",
			PreSleep:    time.Second,
			SendInitial: "SendFirst",
			Cases: []*Case{
				&Case{
					SetVariable:      map[string]string{"Variable": "Value2"},
					Signal:           SignalError,
					SignalReason:     "a signal reason",
					PreSleep:         time.Second,
					Send:             "Send",
					PostSleep:        time.Second,
					Flush:            true,
					SetResult:        ResultFailure,
					SetResultMessage: "ResultMessage",
					LogMessage:       "LogMessage",
					SetTimeout:       time.Second,
					Goto:             "End",
				},
				&Case{
					SetVariable: make(map[string]string),
					Regexp:      "Regexp",
					MatchVar:    "Variable",
					Goto:        "End",
				},
			},
			CaseMode: CaseModeSequence,
			Timeout:  time.Second,
		},
	},
	Parameters: Parameters{
		StartState:     "StartState",
		DefaultTimeout: time.Second,
		GlobalTimeout:  time.Second * 2,
		Variables: Variables{
			"Variable": &Variable{
				Name:   "Variable",
				Value:  "Value",
				Secret: true,
			},
		},
	},
	Runtime: &Runtime{
		CurrentState:  "Name3",
		Result:        ResultFailure,
		ResultMessage: "ResultMessage",
		StateAttempts: 2,
		V: Variables{
			"Variable": &Variable{
				Name:   "Variable",
				Value:  "Value2",
				Secret: true,
			},
		},
	},
}

func TestToAndFromProto(t *testing.T) {
	tests := []struct {
		description  string
		protoMachine *pb.Machine
		goMachine    Machine
	}{
		{
			description:  "empty machine",
			protoMachine: emptyProtoMachine,
			goMachine:    emptyGoMachine,
		},
		{
			description:  "basic machine",
			protoMachine: basicProtoMachine,
			goMachine:    basicGoMachine,
		},
		{
			description:  "machine with all fields",
			protoMachine: fullProtoMachine,
			goMachine:    fullGoMachine,
		},
	}
	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			goGot := FromProto(test.protoMachine)
			if diff := cmp.Diff(test.goMachine, goGot, cmpopts.IgnoreUnexported(Machine{}, State{}, Case{}, Runtime{})); diff != "" {
				t.Fatalf("FromProto() diff (-want +got):\n%s", diff)
			}

			protoGot := ToProto(test.goMachine)
			if diff := cmp.Diff(test.protoMachine, protoGot, protocmp.Transform()); diff != "" {
				t.Errorf("ToProto() diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestHistoryToProto(t *testing.T) {
	tm, _ := time.Parse("2006-Jan-02", "2024-Feb-03")
	tests := []struct {
		name string
		h    *History
		want *pb.History
	}{
		{
			name: "empty history",
			h:    &History{},
			want: pb.History_builder{
				Buffer: proto.String(""),
			}.Build(),
		},
		{
			name: "basic history",
			h: &History{
				StartTime: tm.Add(-time.Hour),
				EndTime:   tm,
				Buffer:    "some buffer text",
			},
			want: pb.History_builder{
				Buffer:      proto.String("some buffer text"),
				StartTimeMs: proto.Int64(tm.Add(-time.Hour).UnixMilli()),
				EndTimeMs:   proto.Int64(tm.UnixMilli()),
			}.Build(),
		},
		{
			name: "history with some events",
			h: &History{
				StartTime: tm.Add(-time.Hour),
				EndTime:   tm,
				Buffer:    "some buffer text",
				Result:    ResultSuccess,
				events: []Event{
					&EventMachineStart{
						BaseEvent{Timestamp: tm},
					},
					&EventStateChange{
						BaseEvent: BaseEvent{Timestamp: tm},
						StateName: "Blah",
						Sent:      "sent something",
					},
					&EventCaseMatch{
						BaseEvent: BaseEvent{Timestamp: tm},
						StateName: "Blah",
						Case: &Case{
							Label: "someCase",
						},
						MatchedString: "matched something",
						ChangedVariables: Variables{
							"var1": &Variable{
								Name:  "var1",
								Value: "value1",
							},
							"var2": &Variable{
								Name:  "var2",
								Value: "value2",
							},
						},
						SequenceCase: 3,
						Sent:         "sent something else",
					},
					&EventMachineEnd{
						BaseEvent: BaseEvent{Timestamp: tm},
						Result:    ResultSuccess,
						Reason:    "reason something",
					},
				},
			},
			want: pb.History_builder{
				Buffer:      proto.String("some buffer text"),
				StartTimeMs: proto.Int64(tm.Add(-time.Hour).UnixMilli()),
				EndTimeMs:   proto.Int64(tm.UnixMilli()),
				Event: []*pb.Event{
					pb.Event_builder{
						TimestampMs:  proto.Int64(tm.UnixMilli()),
						MachineStart: &pb.MachineStartEvent{},
					}.Build(),
					pb.Event_builder{
						TimestampMs: proto.Int64(tm.UnixMilli()),
						StateChange: pb.StateChangeEvent_builder{
							StateName: proto.String("Blah"),
							Sent:      proto.String("sent something"),
						}.Build(),
					}.Build(),
					pb.Event_builder{
						TimestampMs: proto.Int64(tm.UnixMilli()),
						CaseMatch: pb.CaseMatchEvent_builder{
							StateName:     proto.String("Blah"),
							CaseLabel:     proto.String("someCase"),
							MatchedString: proto.String("matched something"),
							ChangedVariable: []*pb.Variable{
								pb.Variable_builder{
									Name:  proto.String("var1"),
									Value: proto.String("value1"),
								}.Build(),
								pb.Variable_builder{
									Name:  proto.String("var2"),
									Value: proto.String("value2"),
								}.Build(),
							},
							SequenceNumber: proto.Int32(3),
							Sent:           proto.String("sent something else"),
						}.Build(),
					}.Build(),
					pb.Event_builder{
						TimestampMs: proto.Int64(tm.UnixMilli()),
						MachineEnd: pb.MachineEndEvent_builder{
							Result:        pb.Result_R_SUCCESS.Enum(),
							ResultMessage: proto.String("reason something"),
						}.Build(),
					}.Build(),
				},
			}.Build(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := HistoryToProto(tc.h)
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("HistoryToProto(%v) returned an unexpected diff (-want +got): %v", tc.h, diff)
			}
		})
	}
}

func TestHistoryProtoRedactsSecrets(t *testing.T) {
	m := &Machine{
		Name: "secrets",
		Parameters: Parameters{Variables: Variables{
			"password": &Variable{Name: "password", Secret: true, Value: "hunter2"},
			"user":     &Variable{Name: "user", Value: "alice"},
		}},
		States: []*State{{Name: DefaultStartState, Cases: []*Case{{Regexp: "#", Goto: EndState}}}},
	}
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	m.Runtime.V["password"].Value = "runtime-secret"

	h := m.HistoryProto()
	text := prototext.Format(h)
	for _, secret := range []string{"hunter2", "runtime-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("HistoryProto() contains secret %q:\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "alice") || !strings.Contains(text, RedactionString) {
		t.Errorf("HistoryProto() lacks the non-secret value or the redaction marker:\n%s", text)
	}
	// ToProto is a faithful conversion, and keeps the values.
	if !strings.Contains(prototext.Format(ToProto(*m)), "hunter2") {
		t.Error("ToProto() unexpectedly redacted a secret")
	}
}
