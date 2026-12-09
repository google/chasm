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
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/sync/errgroup"
)

func TestValidateMachine(t *testing.T) {
	tests := []struct {
		description string
		machine     Machine
		wantErrStr  string
	}{
		{
			description: "Very basic machine, validate ok",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "one",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
					},
				},
			},
			wantErrStr: "",
		},
		{
			description: "Less basic machine, validate ok",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two", SetVariable: map[string]string{"foo": "one"}},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
							&Case{MatchVar: "foo", Regexp: "blah", Goto: "End"},
							&Case{Signal: SignalError, SignalReason: "bad stuff", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalEOF, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "",
		},
		{
			description: "SignalReason defined without Signal",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "one",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{SignalReason: "a reason", Send: "john\r", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "",
		},
		{
			description: "Less basic machine with CaseModeSequence, validate ok",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name:     DefaultStartState,
						CaseMode: CaseModeSequence,
						Cases: []*Case{
							&Case{Regexp: "login", Send: "john\r"},
							&Case{Regexp: "password", Send: "hunter2\r"},
							&Case{Regexp: "prompt>", Send: "exit\r"},
							&Case{Regexp: "logging out", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "",
		},
		{
			description: "CaseModeSequence, <2 cases",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name:     DefaultStartState,
						CaseMode: CaseModeSequence,
						Cases: []*Case{
							&Case{Regexp: "login", Send: "john\r"},
						},
					},
				},
			},
			wantErrStr: "For CaseModeSequence, at least two Cases must have a 'Regexp' directive",
		},
		{
			description: "Undefined SetVariable var",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two", SetVariable: map[string]string{"bar": "one"}},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalEOF, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "Variable 'bar' must be defined in the machine's Parameters",
		},
		{
			description: "Undefined MatchVar variable",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{MatchVar: "bar", Regexp: "one", Send: "two"},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalEOF, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "Variable 'bar' must be defined in the machine's Parameters",
		},
		{
			description: "More than 1 match directive",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Label: "first", Regexp: "one", Signal: SignalTimeout, Send: "two"},
							&Case{Regexp: "three", Send: "foud", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalEOF, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "Case [first]: Must have at most one match criteria (Regexp or Signal)",
		},
		{
			description: "Default timeout > global timeout",
			machine: Machine{
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Minute,
					GlobalTimeout:  time.Minute,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
					},
				},
			},
			wantErrStr: "GlobalTimeout must be greater than DefaultTimeout",
		},
		{
			description: "Variable map key mismatch",
			machine: Machine{
				Parameters: Parameters{
					Variables: Variables{
						"one": &Variable{
							Name:  "foo",
							Value: "one",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
					},
				},
			},
			wantErrStr: "Name field mismatches map key",
		},
		{
			description: "Missing/Wrong start state",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: "Begin",
					},
				},
			},
			wantErrStr: "StartState",
		},
		{
			description: "Missing/Wrong start state in parameters",
			machine: Machine{
				Parameters: Parameters{
					StartState: "MyStartState",
				},
				States: []*State{
					&State{
						Name: "Begin",
					},
				},
			},
			wantErrStr: "StartState",
		},
		{
			description: "Duplicate state name",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two", Goto: "End"},
						},
					},
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "three", Send: "four", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "State 'Start' is defined more than once",
		},
		{
			description: "Duplicate End state name",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two", Goto: "End"},
						},
					},
					&State{
						Name: EndState,
					},
					&State{
						Name: EndState,
					},
				},
			},
			wantErrStr: "State 'End' is defined more than once",
		},
		{
			description: "Undeclared capture group, (?<name>) form",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "(?<unknown>\\d+)", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "Regexp capture group 'unknown'",
		},
		{
			description: "Undeclared capture group in signal_reason",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Signal: SignalError, SignalReason: "(?P<unknown>.*)", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "Regexp capture group 'unknown'",
		},
		{
			description: "Undeclared variable in send template",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Send: "{{{V.unknown.Value}}}", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "send template references variable 'unknown'",
		},
		{
			description: "Undeclared variable in result_message template",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{SetResultMessage: "{{V.unknown.Value}}", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "result_message template references variable 'unknown'",
		},
		{
			description: "Undeclared variable in set_variable template",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{SetVariable: map[string]string{"known": "{{{V.unknown.Value}}}"}, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "set_variable known template references variable 'unknown'",
		},
		{
			description: "Undeclared variable in section",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{LogMessage: "{{#V.unknown}}x{{/V.unknown}}", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "log_message template references variable 'unknown'",
		},
		{
			description: "Undeclared variable in send_first template",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "{{{ .V.unknown.Value }}}",
						Cases: []*Case{
							&Case{Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "send_first template references variable 'unknown'",
		},
		{
			description: "Declared variables and capture groups are accepted",
			machine: Machine{
				Parameters: Parameters{Variables: Variables{"known": &Variable{Name: "known"}}},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "{{#V.known}}{{Value}}{{/V.known}}",
						Cases: []*Case{
							&Case{Regexp: "(?P<known>\\d+) {{{V.known.Value}}}", Send: "{{{ .V.known.Value }}} {{CurrentState}}", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "",
		},
		{
			description: "State timeout not below the global timeout",
			machine: Machine{
				Parameters: Parameters{DefaultTimeout: time.Second, GlobalTimeout: 2 * time.Second},
				States: []*State{
					&State{
						Name:    DefaultStartState,
						Timeout: 2 * time.Second,
						Cases: []*Case{
							&Case{Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "timeout (2s) must be less than the global timeout (2s)",
		},
		{
			description: "Static set_timeout not below the global timeout",
			machine: Machine{
				Parameters: Parameters{DefaultTimeout: time.Second, GlobalTimeout: 2 * time.Second},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "slow", SetTimeout: 3 * time.Second},
							&Case{Regexp: "done", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "set_timeout (3s) must be less than the global timeout (2s)",
		},
		{
			description: "Goto bad/unknown state",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "three", Send: "four", Goto: "UnknownState"},
						},
					},
				},
			},
			wantErrStr: "must be defined in the machine's States",
		},
		{
			description: "State with duplicate Regex in case",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "A Case with Regexp 'one' is defined more than once",
		},
		{
			description: "State with CaseMode Sequence and <2 regex cases",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name:     DefaultStartState,
						CaseMode: CaseModeSequence,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
						},
					},
				},
			},
			wantErrStr: "at least two Cases must have a 'Regexp' directive",
		},
		{
			description: "State with CaseMode Sequence and 2 regex cases",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name:     DefaultStartState,
						CaseMode: CaseModeSequence,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "one", Send: "three"},
						},
					},
				},
			},
		},
		{
			description: "State with negative MaxAttempts",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						MaxAttempts: -1,
						Cases: []*Case{
							&Case{Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "MaxAttempts must be >= 0",
		},
		{
			description: "State with duplicate Signal cases",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalEOF, Goto: "End"},
							&Case{Signal: SignalEOF, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "A Case with Signal 'EOF' and SignalReason '' is defined more than once",
		},
		{
			description: "State with duplicate Signal and SignalReason cases",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalError, SignalReason: "a reason", Goto: "End"},
							&Case{Signal: SignalError, SignalReason: "a reason", Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "A Case with Signal 'Error' and SignalReason 'a reason' is defined more than once",
		},
		{
			description: "State with duplicate Signal but different reason cases",
			machine: Machine{
				Parameters: Parameters{},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two"},
							&Case{Regexp: "three", Send: "four", Goto: "End"},
							&Case{Signal: SignalTimeout, Goto: "End"},
							&Case{Signal: SignalError, SignalReason: "a reason", Goto: "End"},
							&Case{Signal: SignalError, Goto: "End"},
						},
					},
				},
			},
			wantErrStr: "",
		},
	}
	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			err := test.machine.Build()
			switch {
			case test.wantErrStr == "" && err != nil:
				t.Fatalf("Build() unexpected error: %v", err)
			case test.wantErrStr == "" && err == nil:
				return
			case err == nil:
				t.Fatalf("Build() returned no error, want: %v", test.wantErrStr)
			case !strings.Contains(err.Error(), test.wantErrStr):
				t.Fatalf("Build() = %v, want %v", err, test.wantErrStr)
			}
		})
	}
}

func TestBuildMachine(t *testing.T) {
	tests := []struct {
		description string
		machineIn   *Machine
		machineOut  *Machine
		wantErrStr  string
	}{
		{
			description: "Very basic machine, build ok",
			machineIn: &Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "one",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "",
						},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
					},
					&State{
						Name:        "AnotherState",
						MaxAttempts: 5,
						Cases: []*Case{
							&Case{MatchVar: "foo", Regexp: "blah", Goto: "End"},
							&Case{Regexp: "one", Send: "two", Goto: "End"},
							&Case{Signal: SignalError, SignalReason: "a reason", Goto: "End"},
						},
					},
				},
			},
			machineOut: &Machine{
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "one",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "",
						},
					},
					DefaultTimeout: DefaultStateTimeout,
					GlobalTimeout:  DefaultGlobalTimeout,
					StartState:     DefaultStartState,
				},
				Runtime: &Runtime{
					V: Variables{
						"bar": &Variable{Name: "bar"},
						"foo": &Variable{Name: "foo", Value: "one"},
					},
				},
				History: &History{},
				States: []*State{
					&State{
						Name:    DefaultStartState,
						Cases:   defaultCases(),
						Timeout: DefaultStateTimeout,
					},
					&State{
						Name:        "AnotherState",
						Timeout:     DefaultStateTimeout,
						MaxAttempts: 5,
						Cases: []*Case{
							&Case{Signal: SignalError, SignalReason: "a reason", Goto: "End"},
							defaultGlobalTimeoutCase(),
							defaultErrorCase(),
							defaultMaxAttemptsCase(),
							defaultCancelCase(),
							defaultEOFCase(),
							defaultTimeoutCase(),
							&Case{MatchVar: "foo", Regexp: "blah", Signal: signalVariable, Goto: "End"},
							&Case{Regexp: "one", Signal: signalDataAvailable, Send: "two", Goto: "End"},
						},
					},
					&State{
						Name:    EndState,
						Timeout: DefaultStateTimeout,
						Cases: []*Case{
							&Case{Signal: signalNoSignal, Goto: EndState},
						},
					},
				},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			err := test.machineIn.Build()
			diff := cmp.Diff(test.machineOut, test.machineIn, cmpopts.IgnoreUnexported(Machine{}, Runtime{}, State{}, Case{}, History{}))
			switch {
			case test.wantErrStr == "" && err != nil:
				t.Fatalf("Build() unexpected error: %v", err)
			case test.wantErrStr != "" && !strings.Contains(err.Error(), test.wantErrStr):
				t.Fatalf("Build() = %v, want %v", err, test.wantErrStr)
			case diff != "":
				t.Fatalf("Build() unexpected machine build state, diff=(-want,+got)\n%s", diff)
			}
		})
	}
}

func TestRunMachine(t *testing.T) {
	tests := []struct {
		description   string
		localMachine  *Machine
		remoteMachine *Machine
		wantMachine   *Machine
		wantErrStr    string
		wantEvents    []EventType
	}{
		{
			description: "Very basic machine, run ok",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "hello",
						Cases: []*Case{
							&Case{Regexp: "world", SetResult: ResultSuccess, SetResultMessage: "Great Success", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "hello", Send: "world", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Great Success",
				History: &History{
					Buffer: "world",
				},
				Runtime: &Runtime{
					V: Variables{},
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "SetVariable within state rebuilds templates for subsequent cases",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
					Variables: Variables{
						"foo": &Variable{Name: "foo", Value: "initial"},
					},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "set", SetVariable: map[string]string{"foo": "updated"}, Send: "ready_for_match\n"},
							&Case{Regexp: "match_{{{V.foo.Value}}}", SetResult: ResultSuccess, SetResultMessage: "Rebuilt Regex Matched", Goto: EndState},
							&Case{Signal: SignalError, Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "set\n",
						Cases: []*Case{
							&Case{Regexp: "ready_for_match", Send: "match_updated\n", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Rebuilt Regex Matched",
				History: &History{
					Buffer: "set\nmatch_updated\n",
				},
				Runtime: &Runtime{
					V: Variables{
						"foo": &Variable{Name: "foo", Value: "updated"},
					},
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Global timeout expiry test",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 200 * time.Millisecond,
					GlobalTimeout:  500 * time.Millisecond,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "hello",
						Cases: []*Case{
							&Case{Regexp: "world", SetResult: ResultSuccess, SetResultMessage: "Great Success", Goto: DefaultStartState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "hello", Send: "world", Goto: DefaultStartState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultTimeout,
				ResultMessage: "In state 'Start': Global Timeout expired after 500ms",
				Runtime: &Runtime{
					V: Variables{},
				},
				History: &History{},
			},
		}, {
			description: "Machine with several linear states and variables.",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "one",
						},
						"bar": &Variable{
							Name: "bar",
						},
						"one": &Variable{
							Name:   "one",
							Value:  "ONE",
							Secret: true,
						},
					},
				},
				Runtime: &Runtime{
					V: Variables{},
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Goto: "first"},
						},
					},
					&State{
						Name:        "first",
						SendInitial: "one",
						Cases: []*Case{
							&Case{Regexp: "{{V.one.Value}}", Send: "two", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "(?P<foo>TWO)", Send: "three", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{MatchVar: "foo", Regexp: "ONE", Goto: "End"},
							&Case{MatchVar: "foo", Regexp: "TWO", Goto: "four"},
						},
					},
					&State{
						Name: "four",
						Cases: []*Case{
							&Case{Regexp: "TH(?P<bar>REE)", SetResult: ResultSuccess, SetResultMessage: `Very Nice {{V.foo.Value}} GOUPPER`, Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name:     DefaultStartState,
						CaseMode: CaseModeSequence,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "ONE"},
							&Case{Regexp: "two", Send: "TWO"},
							&Case{Regexp: "three", Send: "THREE", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Very Nice TWO GOUPPER",
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "TWO",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "REE",
						},
						"one": &Variable{
							Name:  "one",
							Value: "ONE",
						},
					},
				},
				History: &History{
					Buffer: "<secret_redacted>TWOTHREE",
				},
				Runtime: &Runtime{
					V: Variables{
						"bar": &Variable{Name: "bar", Value: "REE"},
						"foo": &Variable{Name: "foo", Value: "TWO"},
						"one": &Variable{Name: "one", Value: "ONE"},
					},
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			// Literal undeclared capture groups are rejected by Build; a group introduced by a
			// variable's value in a regexp template can only be detected at run time.
			description: "Machine with undeclared regex submatches",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
					Variables: Variables{
						"pattern": &Variable{Name: "pattern", Value: "(?P<invalid>world)"},
					},
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "hello",
						Cases: []*Case{
							&Case{Regexp: "{{{V.pattern.Value}}}", SetResult: ResultSuccess, SetResultMessage: "Great Success", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "hello", Send: "world", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultFailure,
				ResultMessage: "Error in state 'Start': Failed to build regex for case 5: Regexp subexpression 'invalid' must be a declared variable",
				Runtime: &Runtime{
					V: Variables{"pattern": &Variable{Name: "pattern", Value: "(?P<invalid>world)"}},
				},
				History: &History{
					Buffer: "",
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Multiple states matching one large received block.",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
					Variables: Variables{
						"foo": &Variable{
							Name: "foo",
						},
						"bar": &Variable{
							Name: "bar",
						},
					},
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "one",
						Cases: []*Case{
							&Case{Regexp: "(ONE)", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "(?P<foo>TWO)(and)", Send: "three", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "TH(?P<bar>REE)", SetResult: ResultSuccess, SetResultMessage: "Very Nice", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "ONEandabitandTWOandMORE", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "three", Send: "THREE", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Very Nice",
				Parameters: Parameters{
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "TWO",
						},
						"bar": &Variable{
							Name:  "bar",
							Value: "REE",
						},
					},
				},
				History: &History{
					Buffer: "ONEandabitandTWOandMORETHREE",
				},
				Runtime: &Runtime{
					V: Variables{
						"bar": &Variable{Name: "bar", Value: "REE"},
						"foo": &Variable{Name: "foo", Value: "TWO"},
					},
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Machine with maxAttempts triggered.",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "one",
						Cases: []*Case{
							&Case{Regexp: "ONE", Send: "two", Goto: "two"},
						},
					},
					&State{
						Name:        "two",
						MaxAttempts: 3,
						Cases: []*Case{
							&Case{Regexp: "1.5", Send: "one.five"},
							&Case{Signal: SignalMaxAttempts, Send: "TWO"},
							&Case{Regexp: "LAST", Send: "three", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "THREE", SetResult: ResultSuccess, SetResultMessage: "Very Nice", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "ONE", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "one.five", Send: "1.5"},
							&Case{Regexp: "two", Send: "1.5"},
							&Case{Regexp: "TWO", Send: "LAST", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "three", Send: "THREE", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Very Nice",
				Runtime: &Runtime{
					V: Variables{},
				},
				History: &History{
					Buffer: "ONE1.51.51.51.5LASTTHREE",
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Confirm CaseModeSequence operations",
			localMachine: &Machine{
				Name: "local",
				Parameters: Parameters{
					DefaultTimeout: 200 * time.Millisecond,
					GlobalTimeout:  3 * time.Second,
					Variables: Variables{
						"foo": &Variable{
							Name:  "foo",
							Value: "one",
						},
					},
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						CaseMode:    CaseModeSequence,
						Timeout:     200 * time.Millisecond,
						SendInitial: "one",
						Cases: []*Case{
							&Case{MatchVar: "foo", Regexp: "none", Goto: EndState},
							&Case{MatchVar: "foo", Regexp: "one", Send: "one.five"},
							&Case{Regexp: "two", Send: "three", LogMessage: "Send three"},
							&Case{Regexp: "four", Send: "five", SetResult: ResultSuccess, SetResultMessage: "Great Success", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote",
				Parameters: Parameters{
					DefaultTimeout: 1 * time.Second,
					GlobalTimeout:  3 * time.Second,
				},
				States: []*State{
					&State{
						Name:     DefaultStartState,
						CaseMode: CaseModeSequence,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "two", LogMessage: "Send two"},
							&Case{Regexp: "one.five"},
							&Case{Regexp: "three", Send: "four", LogMessage: "Send four"},
							&Case{Regexp: "five", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Great Success",
				Runtime: &Runtime{
					V: Variables{
						"foo": &Variable{Name: "foo", Value: "one"},
					},
				},
				History: &History{
					Buffer: "twofour",
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Machine with a state timeout case.",
			localMachine: &Machine{
				Name: "local1",
				Parameters: Parameters{
					DefaultTimeout: 1 * time.Second,
					GlobalTimeout:  4 * time.Second,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "one",
						Cases: []*Case{
							&Case{Regexp: "ONE", Send: "NOTTWO", Goto: "1.5"},
						},
					},
					&State{
						Name:    "1.5",
						Timeout: 1 * time.Second,
						Cases: []*Case{
							&Case{Regexp: "TWO", Send: "three", Goto: EndState},
							&Case{Signal: SignalTimeout, Send: "two", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "TWO", Send: "three", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "THREE", SetResult: ResultSuccess, SetResultMessage: "Very Nice", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote1",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "ONE", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "two", Send: "TWO", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "three", Send: "THREE", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Very Nice",
				Runtime: &Runtime{
					V: Variables{},
				},
				History: &History{
					Buffer: "ONETWOTHREE",
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Machine with an error case matching.",
			localMachine: &Machine{
				Name: "local1",
				Parameters: Parameters{
					DefaultTimeout: 1 * time.Second,
					GlobalTimeout:  4 * time.Second,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "one",
						Cases: []*Case{
							&Case{Regexp: "ONE", Send: "TWO", Goto: "1.5"},
						},
					},
					&State{
						Name:        "1.5",
						Timeout:     1 * time.Second,
						SendInitial: "{{#unterminated}}",
						Cases: []*Case{
							&Case{Regexp: "TWO", Send: "THREE", Goto: EndState},
							&Case{Signal: SignalError, SignalReason: "Failed to build 'send_initial' template", Send: "two", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "TWO", Send: "three", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "THREE", SetResult: ResultSuccess, SetResultMessage: "Very Nice", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote1",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "ONE", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "two", Send: "TWO", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "three", Send: "THREE", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultSuccess,
				ResultMessage: "Very Nice",
				Runtime: &Runtime{
					V: Variables{},
				},
				History: &History{
					Buffer: "ONETWOTHREE",
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		}, {
			description: "Machine with an error case not matching.",
			localMachine: &Machine{
				Name: "local1",
				Parameters: Parameters{
					DefaultTimeout: 1 * time.Second,
					GlobalTimeout:  4 * time.Second,
				},
				States: []*State{
					&State{
						Name:        DefaultStartState,
						SendInitial: "one",
						Cases: []*Case{
							&Case{Regexp: "ONE", Send: "TWO", Goto: "1.5"},
						},
					},
					&State{
						Name:        "1.5",
						Timeout:     1 * time.Second,
						SendInitial: "{{#unterminated}}",
						Cases: []*Case{
							&Case{Regexp: "TWO", Send: "THREE", Goto: EndState},
							&Case{Signal: SignalError, SignalReason: "errortwo", Send: "two", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "TWO", Send: "three", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "THREE", SetResult: ResultSuccess, SetResultMessage: "Very Nice", Goto: EndState},
						},
					},
				},
			},
			remoteMachine: &Machine{
				Name: "remote1",
				Parameters: Parameters{
					DefaultTimeout: 5 * time.Second,
					GlobalTimeout:  10 * time.Second,
				},
				States: []*State{
					&State{
						Name: DefaultStartState,
						Cases: []*Case{
							&Case{Regexp: "one", Send: "ONE", Goto: "two"},
						},
					},
					&State{
						Name: "two",
						Cases: []*Case{
							&Case{Regexp: "two", Send: "TWO", Goto: "three"},
						},
					},
					&State{
						Name: "three",
						Cases: []*Case{
							&Case{Regexp: "three", Send: "THREE", Goto: EndState},
						},
					},
				},
			},
			wantMachine: &Machine{
				Result:        ResultFailure,
				ResultMessage: "Error in state '1.5': Failed to build 'send_initial' template for state 1.5: line 1: Section unterminated has no closing tag",
				Runtime: &Runtime{
					V: Variables{},
				},
				History: &History{
					Buffer: "ONE",
				},
			},
			wantEvents: []EventType{EventTypeMachineStart, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeStateChange, EventTypeCaseMatch, EventTypeMachineEnd},
		},
	}

	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			ctx := context.Background()
			if err := test.localMachine.Build(); err != nil {
				t.Fatalf("localMachine.Build() unexpected error: %v", err)
			}
			if err := test.remoteMachine.Build(); err != nil {
				t.Fatalf("remoteMachine.Build() unexpected error: %v", err)
			}
			rOutPipe, wOutPipe := io.Pipe()
			rInPipe, wInPipe := io.Pipe()
			gotEvents := []EventType{}

			eg, ctx := errgroup.WithContext(ctx)

			eg.Go(func() error {
				rBuf := &Buffer{In: rOutPipe, Out: wInPipe, ChunkInterval: 50 * time.Millisecond}
				rBuf.Start(ctx)
				rBuf.Next()
				err := test.remoteMachine.Start(ctx, rBuf)
				wInPipe.Close()
				rOutPipe.Close()
				if err != nil {
					return fmt.Errorf("remoteMachine.Start() unexpected error: %w", err)
				}
				return nil
			})

			eg.Go(func() error {
				lBuf := &Buffer{In: rInPipe, Out: wOutPipe, ChunkInterval: 50 * time.Millisecond}
				lBuf.Start(ctx)
				lBuf.Next()
				eCh := test.localMachine.History.GetEventListener()
				eg.Go(func() error {
					for e := range eCh {
						gotEvents = append(gotEvents, e.Type())
					}
					return nil
				})
				err := test.localMachine.Start(ctx, lBuf)
				wOutPipe.Close()
				rInPipe.Close()
				if err != nil {
					return fmt.Errorf("localMachine.Start() unexpected error: %w", err)
				}
				return nil
			})

			if err := eg.Wait(); err != nil {
				t.Fatalf("machine unexpected error: %v", err)
			}

			if got, want := test.localMachine.Result, test.wantMachine.Result; got != want {
				t.Errorf("localMachine.Result = %s, want %s", got.String(), want.String())
			}
			if got, want := test.localMachine.ResultMessage, test.wantMachine.ResultMessage; got != want {
				t.Errorf("localMachine.ResultMessage = %v, want %v", got, want)
			}

			if got, want := test.localMachine.Runtime.V.toMap(), test.wantMachine.Runtime.V.toMap(); !cmp.Equal(got, want) {
				t.Errorf("localMachine.Runtime.Variables = %v, want %v", got, want)
			}

			if got, want := test.localMachine.History.Buffer, test.wantMachine.History.Buffer; want != "" && got != want {
				t.Errorf("localMachine.History.Buffer = %v, want %v", got, want)
			}

			if len(test.wantEvents) > 0 && !slices.Equal(gotEvents, test.wantEvents) {
				t.Errorf("localMachine.History.Events = %v, want %v", gotEvents, test.wantEvents)
			}
		})
	}
}

func TestMachineSingleStart(t *testing.T) {
	ctx := context.Background()
	m := &Machine{
		Name: "test-single-start",
		States: []*State{
			{
				Name: DefaultStartState,
				Cases: []*Case{
					{Regexp: "hello", Goto: EndState},
				},
			},
		},
	}
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}

	r, w := io.Pipe()
	buf := &Buffer{In: r, Out: w}
	buf.Start(ctx)
	defer r.Close()
	defer w.Close()

	// First start should succeed (or at least not fail with "already started" error).
	// We run it in a goroutine because it might block waiting for input.
	go func() {
		_ = m.Start(ctx, buf)
	}()

	// Give it a moment to start and set the flag.
	time.Sleep(50 * time.Millisecond)

	// Second start should fail immediately.
	err := m.Start(ctx, buf)
	if err == nil {
		t.Error("Expected second Start() to fail, but it succeeded")
	} else if !strings.Contains(err.Error(), "already been started") {
		t.Errorf("Expected error to contain 'already been started', got: %v", err)
	}
}

func TestCustomRedactionString(t *testing.T) {
	// Save original and restore at the end.
	origRedaction := RedactionString
	RedactionString = "[REDACTED]"
	defer func() { RedactionString = origRedaction }()

	ctx := context.Background()
	m := &Machine{
		Name: "test-custom-redaction",
		Parameters: Parameters{
			Variables: Variables{
				"secret_var": &Variable{
					Name:   "secret_var",
					Value:  "PASSWORD",
					Secret: true,
				},
			},
		},
		States: []*State{
			{
				Name: DefaultStartState,
				Cases: []*Case{
					{Regexp: "hello", Goto: EndState},
				},
			},
		},
	}
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}

	r, w := io.Pipe()
	buf := &Buffer{In: r, Out: w}
	buf.Start(ctx)
	buf.Next()
	defer r.Close()
	defer w.Close()

	// Run the machine. We need to feed it "PASSWORD hello" to match and exit.
	go func() {
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte("PASSWORD hello"))
	}()

	if err := m.Start(ctx, buf); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	// Verify that the history buffer has the customized redaction string.
	wantBuffer := "[REDACTED] hello"
	if m.History.Buffer != wantBuffer {
		t.Errorf("History.Buffer = %q, want %q", m.History.Buffer, wantBuffer)
	}
}

// TestStateTimeout verifies that a State's Timeout restarts only when a Case matches, and not on
// every received signal such as unmatched incoming data.
func TestStateTimeout(t *testing.T) {
	tests := []struct {
		description string
		// input is repeatedly sent to the machine every 50ms, if set.
		input         string
		cases         []*Case
		wantResultMsg string
	}{
		{
			description:   "No input, state timeout expires",
			cases:         []*Case{{Regexp: "never_matches", Goto: EndState}},
			wantResultMsg: "Timeout in state 'Start': state timeout expired (300ms)",
		}, {
			description:   "Unmatched input does not restart state timeout",
			input:         "noise\n",
			cases:         []*Case{{Regexp: "never_matches", Goto: EndState}},
			wantResultMsg: "Timeout in state 'Start': state timeout expired (300ms)",
		}, {
			description: "Matched input without Goto restarts state timeout",
			input:       "noise\n",
			cases: []*Case{
				{Regexp: "noise"},
				{Regexp: "never_matches", Goto: EndState},
			},
			wantResultMsg: "In state 'Start': Global Timeout expired after 1s",
		},
	}

	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			m := &Machine{
				Name: "test-state-timeout",
				Parameters: Parameters{
					DefaultTimeout: 300 * time.Millisecond,
					GlobalTimeout:  1 * time.Second,
				},
				States: []*State{
					{
						Name:    DefaultStartState,
						Timeout: 300 * time.Millisecond,
						Cases:   test.cases,
					},
				},
			}
			if err := m.Build(); err != nil {
				t.Fatalf("m.Build() failed: %v", err)
			}

			rInPipe, wInPipe := io.Pipe()
			defer rInPipe.Close() // Unblocks any pending write from the input goroutine.
			if test.input != "" {
				go func() {
					ticker := time.NewTicker(50 * time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-ticker.C:
							if _, err := wInPipe.Write([]byte(test.input)); err != nil {
								return
							}
						}
					}
				}()
			}

			buf := &Buffer{In: rInPipe, Out: io.Discard, ChunkInterval: 50 * time.Millisecond}
			buf.Start(ctx)
			buf.Next()

			if err := m.Start(ctx, buf); err != nil {
				t.Fatalf("m.Start() failed: %v", err)
			}

			if got, want := m.Result, ResultTimeout; got != want {
				t.Errorf("m.Result = %s, want %s", got, want)
			}
			if got, want := m.ResultMessage, test.wantResultMsg; got != want {
				t.Errorf("m.ResultMessage = %q, want %q", got, want)
			}
		})
	}
}

// TestStateDefaultTimeout verifies that States without their own Timeout use the machine's
// DefaultTimeout.
func TestStateDefaultTimeout(t *testing.T) {
	tests := []struct {
		description    string
		defaultTimeout time.Duration
		stateTimeout   time.Duration
		wantTimeout    time.Duration
	}{
		{
			description: "No timeouts set, uses DefaultStateTimeout",
			wantTimeout: DefaultStateTimeout,
		}, {
			description:    "DefaultTimeout set, uses DefaultTimeout",
			defaultTimeout: 30 * time.Second,
			wantTimeout:    30 * time.Second,
		}, {
			description:    "State Timeout set, overrides DefaultTimeout",
			defaultTimeout: 30 * time.Second,
			stateTimeout:   5 * time.Second,
			wantTimeout:    5 * time.Second,
		},
	}

	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			m := &Machine{
				Name: "test-state-default-timeout",
				Parameters: Parameters{
					DefaultTimeout: test.defaultTimeout,
					GlobalTimeout:  time.Minute,
				},
				States: []*State{
					{
						Name:    DefaultStartState,
						Timeout: test.stateTimeout,
						Cases:   []*Case{{Goto: EndState}},
					},
				},
			}
			if err := m.Build(); err != nil {
				t.Fatalf("m.Build() failed: %v", err)
			}
			if got, want := m.getState(DefaultStartState).Timeout, test.wantTimeout; got != want {
				t.Errorf("State(%s).Timeout = %v, want %v", DefaultStartState, got, want)
			}
			// The implicit End state must also use the default.
			if got, want := m.getState(EndState).Timeout, m.Parameters.DefaultTimeout; got != want {
				t.Errorf("State(%s).Timeout = %v, want %v", EndState, got, want)
			}
		})
	}
}

// TestRuntimeSecretsRedactedInHistory verifies that secrets are redacted from the history using
// their runtime values: both a value supplied after Build (as chasm-cli does from -vars or a
// password prompt) and a value harvested by a named capture group. Previously only the declared
// initial values were redacted.
func TestRuntimeSecretsRedactedInHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m := &Machine{
		Name: "runtime-secrets",
		Parameters: Parameters{
			Variables: Variables{
				"password": {Name: "password", Secret: true},
				"token":    {Name: "token", Secret: true},
			},
		},
		States: []*State{{
			Name: DefaultStartState,
			Cases: []*Case{
				{Regexp: `token=(?P<token>\w+)`},
				{Regexp: "done", Goto: EndState},
			},
		}},
	}
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	m.Runtime.V["password"].Value = "hunter2" // Supplied at run time.

	r, w := io.Pipe()
	buf := &Buffer{In: r, Out: io.Discard, ChunkInterval: 10 * time.Millisecond}
	buf.Start(ctx)
	buf.Next()
	defer r.Close()
	go func() {
		w.Write([]byte("login hunter2 token=s3cr3t\n"))
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte("echo s3cr3t done\n"))
	}()

	if err := m.Start(ctx, buf); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	for _, secret := range []string{"hunter2", "s3cr3t"} {
		if strings.Contains(m.History.Buffer, secret) {
			t.Errorf("History.Buffer = %q, contains secret %q", m.History.Buffer, secret)
		}
		for _, e := range m.History.Events() {
			if cm, ok := e.(*EventCaseMatch); ok && strings.Contains(cm.Buffer, secret) {
				t.Errorf("case match event buffer = %q, contains secret %q", cm.Buffer, secret)
			}
		}
	}
}

// TestCancelRaisesSignalCancel verifies that cancelling the Start context raises S_CANCEL: the
// implicit handler ends the machine with R_CANCELLED, and an explicit S_CANCEL case is honoured.
func TestCancelRaisesSignalCancel(t *testing.T) {
	tests := []struct {
		description string
		cases       []*Case
		wantResult  Result
		wantMsg     string
	}{
		{
			description: "Implicit handler",
			cases:       []*Case{{Regexp: "never_matches", Goto: EndState}},
			wantResult:  ResultCancelled,
			wantMsg:     "Cancel signal received",
		}, {
			description: "Explicit S_CANCEL case",
			cases: []*Case{
				{Signal: SignalCancel, SetResult: ResultFailure, SetResultMessage: "cancelled: {{{SignalReason}}}", Goto: EndState},
				{Regexp: "never_matches", Goto: EndState},
			},
			wantResult: ResultFailure,
			wantMsg:    "cancelled: context canceled",
		},
	}
	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			m := &Machine{
				Name:   "cancel",
				States: []*State{{Name: DefaultStartState, Cases: test.cases}},
			}
			if err := m.Build(); err != nil {
				t.Fatalf("Build() failed: %v", err)
			}
			r, w := io.Pipe()
			defer r.Close()
			defer w.Close()
			bufCtx, bufCancel := context.WithCancel(context.Background())
			defer bufCancel()
			buf := &Buffer{In: r, Out: io.Discard}
			buf.Start(bufCtx)
			buf.Next()

			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error)
			go func() { done <- m.Start(ctx, buf) }()
			time.Sleep(50 * time.Millisecond)
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Start() failed: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("machine did not terminate after cancellation")
			}
			if m.Result != test.wantResult || m.ResultMessage != test.wantMsg {
				t.Errorf("result = %s %q, want %s %q", m.Result, m.ResultMessage, test.wantResult, test.wantMsg)
			}
		})
	}
}

// TestSecretValuesWhileRunning verifies that SecretValues reports secrets set while the machine
// runs (by set_variable and by a capture group), and is safe to call concurrently with the
// machine (run with -race).
func TestSecretValuesWhileRunning(t *testing.T) {
	m := &Machine{
		Name: "secrets",
		Parameters: Parameters{Variables: Variables{
			"token": &Variable{Name: "token", Secret: true},
			"key":   &Variable{Name: "key", Secret: true, Value: "initial-key"},
			"plain": &Variable{Name: "plain"},
		}},
		States: []*State{{
			Name: DefaultStartState,
			Cases: []*Case{
				{Regexp: `token=(?P<token>\w+)`, SetVariable: map[string]string{"key": "derived-key", "plain": "x"}},
				{Regexp: "done", SetResult: ResultSuccess, Goto: EndState},
			},
		}},
	}
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	r, w := io.Pipe()
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	buf := &Buffer{In: r, Out: io.Discard, ChunkInterval: 10 * time.Millisecond}
	buf.Start(ctx)
	buf.Next()

	stop := make(chan struct{})
	polled := make(chan struct{})
	go func() {
		defer close(polled)
		for {
			select {
			case <-stop:
				return
			default:
				m.SecretValues()
			}
		}
	}()
	go func() {
		w.Write([]byte("token=abc123\n"))
		time.Sleep(100 * time.Millisecond)
		w.Write([]byte("done\n"))
	}()
	if err := m.Start(ctx, buf); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	close(stop)
	<-polled

	got := m.SecretValues()
	slices.Sort(got)
	if want := []string{"abc123", "derived-key", "initial-key"}; !slices.Equal(got, want) {
		t.Errorf("SecretValues() = %q, want %q", got, want)
	}
}

// brokenStreamReader returns some data once, then a non-EOF error for ever, like an SSH session
// that the device closes when it reloads.
type brokenStreamReader struct {
	mu   sync.Mutex
	sent bool
}

func (r *brokenStreamReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.sent {
		r.sent = true
		return copy(p, "going down for reboot\n"), nil
	}
	return 0, errors.New("read tcp: connection reset by peer")
}

// TestEndAfterFullSignalChannel verifies that a machine whose stream has failed terminates when
// it transitions to End with the signal channel full. With a sticky stream error, each regexp
// case raises S_ERROR on every DataAvailable, so ten of them fill the channel before the S_ERROR
// case moves to End. End's NoSignal used to be dropped, and End then raised another S_ERROR for
// every signal it received, keeping the channel full (and the global timeout out) for ever.
func TestEndAfterFullSignalChannel(t *testing.T) {
	var cases []*Case
	for i := range 10 {
		cases = append(cases, &Case{Regexp: fmt.Sprintf("never_matches_%d", i)})
	}
	cases = append(cases, &Case{Signal: SignalError, SetResult: ResultSuccess, SetResultMessage: "session dropped", Goto: EndState})
	m := &Machine{
		Name: "end-after-full-signal-channel",
		Parameters: Parameters{
			DefaultTimeout: 300 * time.Millisecond,
			GlobalTimeout:  1500 * time.Millisecond,
		},
		States: []*State{{Name: DefaultStartState, Cases: cases}},
	}
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	buf := &Buffer{In: &brokenStreamReader{}, Out: io.Discard, ChunkInterval: 50 * time.Millisecond}
	buf.Start(ctx)
	buf.Next()

	done := make(chan error, 1)
	go func() { done <- m.Start(ctx, buf) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start() failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("machine did not terminate (state %s)", m.Runtime.CurrentState)
	}
	if m.Result != ResultSuccess || m.ResultMessage != "session dropped" {
		t.Errorf("result = %s %q, want %s %q", m.Result, m.ResultMessage, ResultSuccess, "session dropped")
	}
}
