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
	"strings"
	"sync"
	"time"
)

// History represents the state history for a machine.
type History struct {
	// StartTime is the start time of the machine.
	StartTime time.Time
	// EndTime is the end time of the machine.
	EndTime time.Time
	// Buffer is the complete data received into the buffer during machine run.
	Buffer string

	// Result is the final outcome status of the execution.
	Result Result
	// ResultMessage is the final diagnostic outcome description.
	ResultMessage string

	// Events are events within the machine.
	events         []Event
	eventListeners []chan Event

	mu   sync.Mutex
	done chan struct{}
}

// GetEventListener gets a new event listener. As events are created, they are sent down the
// returned chan. Consumer event reads may affect machine execution speed.
// The channel is closed after an EventTypeMachineEnd is sent.
func (h *History) GetEventListener() chan Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	listener := make(chan Event, 5)
	h.eventListeners = append(h.eventListeners, listener)
	return listener
}

// Events returns the events in the history.
func (h *History) Events() []Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.events
}

func (h *History) addEvent(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, e)
	for i, listener := range h.eventListeners {
		if listener == nil {
			continue
		}
		select {
		case listener <- e:
		case <-h.done:
		}
		if e.Type() == EventTypeMachineEnd {
			close(listener)
			h.eventListeners[i] = nil
		}
	}
}

// Event is the base event interface.
type Event interface {
	// Type returns the type of the event.
	Type() EventType

	// String returns a string describing the event.
	String() string
}

// BaseEvent contains common event fields.
type BaseEvent struct {
	// Timestamp is the time the event occurred.
	Timestamp time.Time

	// LogMessage contains the message logged by the machine.
	LogMessage string

	// Buffer is the contents of the buffer when the event occurred.
	Buffer string
}

// String implements Event.String.
func (e BaseEvent) String() string {
	return fmt.Sprintf("BaseEvent(%v): %s", e.Timestamp, e.LogMessage)
}

// Type implements Event.Type.
func (e BaseEvent) Type() EventType {
	return EventTypeUnknown
}

// EventMachineStart event is fired at the beginning of machine execution.
type EventMachineStart struct {
	// BaseEvent is the base event.
	BaseEvent
}

// Type implements Event.Type.
func (e EventMachineStart) Type() EventType {
	return EventTypeMachineStart
}

// String implements Event.String.
func (e EventMachineStart) String() string {
	return fmt.Sprintf("EVENT (%s): %s", e.Type(), e.BaseEvent.LogMessage)
}

// EventStateChange event is fired when a state changes.
type EventStateChange struct {
	// BaseEvent is the base event.
	BaseEvent
	// StateName is the name of the state.
	StateName string
	// Sent is any data sent from SendInitial.
	Sent string
}

// Type implements Event.Type.
func (e EventStateChange) Type() EventType {
	return EventTypeStateChange
}

// String implements Event.String.
func (e EventStateChange) String() string {
	ret := fmt.Sprintf("  EVENT (%s): Change state to: %s", e.Type(), e.StateName)
	if e.Sent != "" {
		ret += fmt.Sprintf("   Sent(%s)", strings.TrimSpace(e.Sent))
	}
	if e.LogMessage != "" {
		ret += fmt.Sprintf("   Log(%s)", e.LogMessage)
	}
	return ret
}

// EventCaseMatch event is fired when a case matches in a state.
type EventCaseMatch struct {
	// BaseEvent is the base event.
	BaseEvent
	// StateName is the name of the state.
	StateName string
	// Case is the case that was matched.
	Case *Case
	// MatchedString is the string that was matched.
	MatchedString string
	// ChangedVariables contains the variables that were changed.
	ChangedVariables Variables
	// SequenceCase is the sequence number of the case that was matched.
	SequenceCase int
	// Sent is any data sent.
	Sent string
}

// Type implements Event.Type.
func (e EventCaseMatch) Type() EventType {
	return EventTypeCaseMatch
}

// String implements Event.String.
func (e EventCaseMatch) String() string {
	lines := []string{fmt.Sprintf("   EVENT (%s):\n     State (%s)\n     [%s] %v", e.Type(), e.StateName, e.Case.Label, e.Case)}
	if e.MatchedString != "" {
		lines = append(lines, fmt.Sprintf("     MatchString(%s)", e.MatchedString))
	}
	if len(e.ChangedVariables) > 0 {
		lines = append(lines, fmt.Sprintf("     ChangedVariables(%s)", e.ChangedVariables))
	}
	if e.Case != nil && e.Case.state != nil && e.Case.state.CaseMode == CaseModeSequence {
		lines = append(lines, fmt.Sprintf("     Seq(%d)", e.SequenceCase))
	}
	if e.Sent != "" {
		lines = append(lines, fmt.Sprintf("     Sent(%s)", strings.TrimSpace(e.Sent)))
	}
	if e.LogMessage != "" {
		lines = append(lines, fmt.Sprintf("     Log(%s)", e.LogMessage))
	}
	return strings.Join(lines, "\n")
}

// EventMachineEnd event is fired at the end of machine execution.
type EventMachineEnd struct {
	// BaseEvent is the base event.
	BaseEvent
	// Result is the result of the machine execution.
	Result Result
	// Reason is the reason for the result.
	Reason string
}

// Type implements Event.Type.
func (e EventMachineEnd) Type() EventType {
	return EventTypeMachineEnd
}

// String implements Event.String.
func (e EventMachineEnd) String() string {
	return fmt.Sprintf("EVENT (%s): Result(%s) Reason(%s)", e.Type(), e.Result, e.Reason)
}
