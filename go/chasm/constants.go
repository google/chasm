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
	"time"
)

// Result is the termination result of a Machine.
type Result int

const (
	// ResultUnknown typically signifies that the machine end state is not yet known.
	ResultUnknown Result = iota
	// ResultSuccess indicates that the machine completed successfully. This is the
	// default if not otherwise set.
	ResultSuccess
	// ResultFailure indicates the machine completed with a failure state.
	ResultFailure
	// ResultTimeout indicates that the machine received a timeout, generally due to
	// matching a Case with a SIGNAL_TIMEOUT or the global timeout expired.
	ResultTimeout
	// ResultLooping indicates that the machine terminated due to a loop. Typically this
	// is due to a State matching a case with MaxAttempts.
	ResultLooping
	// ResultCancelled indicates that the machine was cancelled, usually via an external signal.
	ResultCancelled
)

// String returns the string representation of a Result.
func (r Result) String() string {
	switch r {
	case ResultSuccess:
		return "Success"
	case ResultFailure:
		return "Failure"
	case ResultTimeout:
		return "Timeout"
	case ResultLooping:
		return "Looping"
	case ResultCancelled:
		return "Cancelled"
	}
	return "Unknown"
}

// Signal generally indicates an event used as a Case matcher in a State.
type Signal int

// Signals are defined in a specific order.
const (
	// SignalUnknown should generally not be used.
	SignalUnknown Signal = iota // 0
	// SignalEOF indicates an EOF while reading incoming data.
	SignalEOF // 1
	// SignalCancel indicates a cancel event.
	SignalCancel // 2
	// SignalTimeout indicates a timeout event waiting on a Case to match.
	SignalTimeout // 3
	// SignalError indicates an error was triggered in the engine.
	SignalError // 4
	// SignalGlobalTimeout is a Global Timeout signal.
	SignalGlobalTimeout // 5
	// SignalMaxAttempts is triggered when state matches consecutive limit.
	SignalMaxAttempts // 6

	// Unexported, internal signals:
	signalNoSignal      // 7
	signalDataAvailable // 8
	signalVariable      // 9
)

// String returns the string representation of a Signal.
func (s Signal) String() string {
	switch s {
	case SignalEOF:
		return "EOF"
	case SignalCancel:
		return "Cancel"
	case SignalTimeout:
		return "Timeout"
	case SignalError:
		return "Error"
	case SignalGlobalTimeout:
		return "GlobalTimeout"
	case SignalMaxAttempts:
		return "MaxAttempts"
	case signalDataAvailable:
		return "DataAvailable"
	case signalVariable:
		return "MatchVariable"
	case signalNoSignal:
		return "NoSignal"
	}
	return "Unknown"
}

type signal struct {
	signal Signal
	reason string
}

func (s *signal) String() string {
	return fmt.Sprintf("Signal: %s, Reason: %s", s.signal, s.reason)
}

// CaseMode specifies the mode of Cases within a State.
type CaseMode int

const (
	// CaseModeAny checks against all cases when new input is received, and follows the
	// first match. Cases are checked in the defined order.
	CaseModeAny CaseMode = iota
	// CaseModeSequence waits for the first case to match successfully, performs its
	// actions, then moves to the next case and so on.
	CaseModeSequence
)

const (
	// DefaultStartState is the default start state of a machine.
	DefaultStartState = "Start"
	// EndState is the end state of a machine.
	EndState = "End"
	// DefaultGlobalTimeout is the default GlobalTimeout if not specified.
	DefaultGlobalTimeout = 5 * time.Minute
	// DefaultStateTimeout is the default DefaultTimeout if not specified.
	DefaultStateTimeout = 10 * time.Second
	// DefaultMaxAttempts is the default MaxAttempts if not specified in Parameters.
	// In the new specification this defaults to 0 (no limit/disabled).
	DefaultMaxAttempts = 0
)

// EventType is an event type recorded in the history.
type EventType int

// Event types logged.
const (
	EventTypeUnknown EventType = iota
	// EventTypeMachineStart is logged when a machine begins.
	EventTypeMachineStart
	// EventTypeStateChange is logged when a machine changes its state.
	EventTypeStateChange
	// EventTypeCaseMatch is logged when a machine matches a case.
	EventTypeCaseMatch
	// EventTypeMachineEnd is logged when a machine ends.
	EventTypeMachineEnd
)

// String returns the string representation of an EventType.
func (e EventType) String() string {
	switch e {
	case EventTypeMachineStart:
		return "EventTypeMachineStart"
	case EventTypeStateChange:
		return "EventTypeStateChange"
	case EventTypeCaseMatch:
		return "EventTypeCaseMatch"
	case EventTypeMachineEnd:
		return "EventTypeMachineEnd"
	}
	return "EventTypeUnknown"
}
