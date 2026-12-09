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
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cbroglie/mustache"
)

var signalPriority = map[Signal]int{
	SignalGlobalTimeout: 1,
	SignalError:         2,
	SignalMaxAttempts:   3,
	SignalCancel:        4,
	SignalEOF:           5,
	SignalTimeout:       6,
	signalNoSignal:      7,
	signalDataAvailable: 8,
	signalVariable:      9,
}

// RedactionString is the string used to replace secret variables in logs and history.
// It can be customized by the caller.
var RedactionString = "<secret_redacted>"

func getSignalPriority(s Signal) int {
	if p, ok := signalPriority[s]; ok {
		return p
	}
	return 100
}

// Machine is the top-level definition of a CHASM FSM engine instance.
type Machine struct {
	// Name is a name for the machine. Not used directly but may be referenced
	// by a service implementing state machines.
	Name string
	// Description is a human readable description of the machine.
	Description string
	// Version is an arbitrary version identifier.
	Version string

	// States are the States that make up the Machine.
	States []*State

	// Parameters contain initial parameters of the instance of the machine.
	Parameters Parameters

	// The history of this machine instance.
	History *History

	// The result of the machine.
	Result        Result
	ResultMessage string

	// Runtime contains the runtime attributes of the machine, made available to templated strings.
	Runtime *Runtime

	// Clock is the source of time for timestamps, timeouts and sleeps. If nil, the real clock is
	// used. The Buffer the machine runs against should use the same Clock.
	Clock Clock

	// Indicates the state machine has been validated.
	validated bool
	// Set (to 1) by the first call to Start(). Accessed atomically, as the guard exists to reject a
	// second Start(), which may be made concurrently from another goroutine. A plain int32 (rather
	// than atomic.Bool) keeps Machine copyable, as it is passed by value (e.g. FromProto/ToProto).
	started int32

	// Read and write chans.
	writer chan []byte
	buffer *Buffer

	// Done chan, closed when the machine terminates.
	done        chan struct{}
	globalTimer Timer

	// Signal channel for internal engine communication.
	signal chan signal

	currentState *State
	writerDone   chan struct{}

	// readerStop stops the goroutine that receives data from the Buffer, and readerDone is closed
	// once it has exited. Start stops it before finalising the History, so the History buffer is
	// not appended to while (or after) it is redacted.
	readerStop chan struct{}
	readerDone chan struct{}
}

// Build builds the machine definition and performs validation.
func (m *Machine) Build() error {
	if m.validated {
		return nil
	}
	if err := m.Parameters.validate(m); err != nil {
		return err
	}
	stateNames := make(map[string]bool)
	for _, s := range m.States {
		if stateNames[s.Name] {
			return fmt.Errorf("State '%s' is defined more than once", s.Name)
		}
		stateNames[s.Name] = true
	}
	m.Runtime = &Runtime{
		V: make(Variables),
	}
	for k, v := range m.Parameters.Variables {
		m.Runtime.V[k] = &Variable{Name: k, Value: v.Value, Secret: v.Secret}
	}

	for _, s := range m.States {
		if err := s.Build(m); err != nil {
			return err
		}
		if err := s.validateTimeouts(m.Parameters.GlobalTimeout); err != nil {
			return err
		}
	}
	if m.History == nil {
		m.History = &History{}
	}
	m.validated = true
	return nil
}

// Start starts the machine execution against the provided buffer, and returns once the machine
// has terminated. Cancelling ctx cancels the machine: it raises S_CANCEL, which (unless handled by
// a case) ends the machine with R_CANCELLED.
func (m *Machine) Start(ctx context.Context, buffer *Buffer) error {
	if !m.validated {
		return fmt.Errorf("Machine [%s] is not validated", m.Name)
	}
	if !atomic.CompareAndSwapInt32(&m.started, 0, 1) {
		return fmt.Errorf("Machine [%s] has already been started", m.Name)
	}

	m.buffer = buffer
	m.writer = make(chan []byte)
	m.writerDone = make(chan struct{})
	m.readerStop = make(chan struct{})
	m.readerDone = make(chan struct{})
	m.signal = make(chan signal, 10)
	m.done = make(chan struct{})

	m.History.StartTime = m.clock().Now()
	m.History.events = make([]Event, 0, 50)
	m.History.done = m.done

	m.History.addEvent(&EventMachineStart{
		BaseEvent: BaseEvent{
			Timestamp:  m.History.StartTime,
			LogMessage: fmt.Sprintf("Machine [%s] started", m.Name),
		},
	})

	m.setupBuffers()

	// Cancelling the context cancels the machine: it raises S_CANCEL, which (unless handled by a
	// case) ends the machine with R_CANCELLED.
	go func() {
		select {
		case <-ctx.Done():
			m.injectSignal(SignalCancel, "%s", ctx.Err().Error())
		case <-m.done:
		}
	}()

	m.run()

	close(m.writer)
	<-m.writerDone
	close(m.readerStop)
	<-m.readerDone

	m.History.EndTime = m.clock().Now()
	m.History.Result = m.Result
	m.History.ResultMessage = m.ResultMessage
	m.History.Buffer = m.redact(m.History.Buffer)
	m.History.addEvent(&EventMachineEnd{
		BaseEvent: BaseEvent{
			Timestamp:  m.History.EndTime,
			LogMessage: fmt.Sprintf("Machine [%s] terminated", m.Name),
		},
		Result: m.Result,
		Reason: m.ResultMessage,
	})

	close(m.done)

	return nil
}

// Wait blocks until the machine execution terminates.
func (m *Machine) Wait() {
	<-m.done
}

// Writer returns the channel to write data sent from the machine.
func (m *Machine) Writer() chan []byte {
	return m.writer
}

func (m *Machine) setupBuffers() {
	// This goroutine reads from 'writer' and writes to the Buffer.
	go func() {
		defer close(m.writerDone)
		for {
			data, ok := <-m.writer
			if !ok {
				return
			}
			n, err := m.buffer.Write(data)
			if err != nil {
				logger.Errorf("Write failed (wrote %d bytes): %v", n, err)
				m.injectSignal(SignalError, "%s", err.Error())
				return
			}
		}
	}()

	// This goroutine awaits new data from the Buffer and then sends a signal.
	go func() {
		defer close(m.readerDone)
		for {
			select {
			case <-m.readerStop:
				return
			case data, ok := <-m.buffer.Available:
				if !ok {
					return
				}
				dataStr := string(data)
				m.History.mu.Lock()
				m.Runtime.mu.Lock()
				m.History.Buffer += dataStr
				m.Runtime.BufferState += dataStr
				m.Runtime.mu.Unlock()
				m.History.mu.Unlock()
				select {
				case m.signal <- signal{signal: signalDataAvailable}:
				case <-m.readerStop:
					return
				case <-m.done:
					return
				}
			case <-m.done:
				return // Machine has terminated.
			}
		}
	}()
}

// clock returns the machine's Clock, or the real clock if none is configured.
func (m *Machine) clock() Clock {
	return clockOrReal(m.Clock)
}

func (m *Machine) run() {
	m.globalTimer = m.clock().NewTimer(m.Parameters.GlobalTimeout)
	defer m.globalTimer.Stop()
	go func() {
		select {
		case <-m.globalTimer.C():
			m.injectSignal(SignalGlobalTimeout, "Global Timeout expired after %s", m.Parameters.GlobalTimeout.String())
		case <-m.done:
		}
	}()

	var nextState = m.Parameters.StartState
	var err error
	done := false
	for !done {
		m.currentState = m.getState(nextState)
		m.Runtime.mu.Lock()
		m.Runtime.CurrentState = nextState
		m.Runtime.mu.Unlock()
		nextState, err = m.currentState.processState()

		if err != nil {
			logger.Errorf("[%s/%s] processState failed: %v", m.Name, m.currentState.Name, err)
			done = true
		}
		select {
		case <-m.done:
			done = true
		default:
		}
		if m.currentState.Name == EndState || nextState == "" {
			logger.Infof("[%s] No more states to run. Terminating", m.Name)
			done = true
		}
	}
}

func (m *Machine) getState(name string) *State {
	for _, state := range m.States {
		if state.Name == name {
			return state
		}
	}
	return nil
}

func (m *Machine) injectSignal(s Signal, format string, v ...interface{}) {
	select {
	case m.signal <- signal{signal: s, reason: fmt.Sprintf(format, v...)}:
	default:
		logger.Errorf("[%s] Failed to inject signal %s: channel full", m.Name, s)
	}
}

func (m *Machine) runTemplate(t *mustache.Template) (string, error) {
	m.Runtime.mu.Lock()
	defer m.Runtime.mu.Unlock()
	return t.Render(m.Runtime)
}

func (m *Machine) runSanitizedTemplate(t *mustache.Template) (string, error) {
	m.Runtime.mu.Lock()
	defer m.Runtime.mu.Unlock()

	sanitizedV := make(Variables)
	for k, v := range m.Runtime.V {
		if v.Secret {
			sanitizedV[k] = &Variable{Name: v.Name, Value: RedactionString, Secret: true}
		} else {
			sanitizedV[k] = v
		}
	}

	sanitizedRuntime := &Runtime{
		BufferState:  m.Runtime.BufferState,
		BufferBefore: m.Runtime.BufferBefore,
		CurrentState: m.Runtime.CurrentState,
		SignalReason: m.Runtime.SignalReason,
		V:            sanitizedV,
	}

	return t.Render(sanitizedRuntime)
}

// Parameters are runtime parameters for the machine.
type Parameters struct {
	// StartState is the initial state to begin the machine.
	StartState string

	// DefaultTimeout is the default timeout for all States.
	DefaultTimeout time.Duration
	// GlobalTimeout is the maximum lifetime of the machine.
	GlobalTimeout time.Duration

	// ReadBufferSize is the size of the read buffer.
	ReadBufferSize int

	// Variables are the initial variables used by the machine.
	Variables Variables
}

func (p *Parameters) validate(m *Machine) error {
	if p.GlobalTimeout == 0 {
		p.GlobalTimeout = DefaultGlobalTimeout
	}
	if p.DefaultTimeout == 0 {
		p.DefaultTimeout = DefaultStateTimeout
	}
	if p.StartState == "" {
		p.StartState = DefaultStartState
	}

	if p.GlobalTimeout <= p.DefaultTimeout {
		return fmt.Errorf("GlobalTimeout must be greater than DefaultTimeout")
	}

	var hasStart, hasEnd bool
	for _, state := range m.States {
		switch state.Name {
		case p.StartState:
			hasStart = true
		case EndState:
			hasEnd = true
		}
	}
	if !hasStart {
		return fmt.Errorf("StartState '%s' must be defined in the machine's States", p.StartState)
	}
	if !hasEnd {
		m.States = append(m.States, defaultEndState())
	}

	for name, v := range p.Variables {
		if v.Name != "" && name != v.Name {
			return fmt.Errorf("Variable '%s' Name field mismatches map key", name)
		}
	}

	return nil
}

// Variable defines a single variable memory slot.
type Variable struct {
	Name   string
	Value  string
	Secret bool
}

// Variables represents variables mapped by their name keys.
type Variables map[string]*Variable

func (v Variables) toMap() map[string]string {
	ret := make(map[string]string)
	for k, val := range v {
		ret[k] = val.Value
	}
	return ret
}

func (v Variables) String() string {
	ret := make([]string, 0, len(v))
	for k, val := range v {
		var isSecret string
		value := val.Value
		if val.Secret {
			isSecret = "(secret)"
			value = RedactionString
		}
		ret = append(ret, fmt.Sprintf("%s%s: %s", k, isSecret, value))
	}
	return strings.Join(ret, ", ")
}

// SecretValues returns the current non-empty values of the machine's secret variables: both the
// declared values and the run-time values (which may be supplied or harvested while the machine
// runs). Callers that show device output, such as a CLI streaming the buffer, can use it to
// redact secrets. It is safe to call while the machine is running.
func (m *Machine) SecretValues() []string {
	seen := make(map[string]bool)
	var out []string
	add := func(vars Variables) {
		for _, v := range vars {
			if v.Secret && v.Value != "" && !seen[v.Value] {
				seen[v.Value] = true
				out = append(out, v.Value)
			}
		}
	}
	add(m.Parameters.Variables)
	if m.Runtime != nil {
		m.Runtime.mu.Lock()
		add(m.Runtime.V)
		m.Runtime.mu.Unlock()
	}
	return out
}

// redact replaces the values of secret variables in s with RedactionString. It uses both the
// declared initial values and the current runtime values, as secrets are commonly supplied or
// harvested at run time, and a harvested value may replace an initial value already seen.
func (m *Machine) redact(s string) string {
	s = m.Parameters.Variables.Redact(s)
	if m.Runtime != nil {
		s = m.Runtime.V.Redact(s)
	}
	return s
}

// Redact sanitizes the input string of any secret variables.
func (v Variables) Redact(s string) string {
	for _, val := range v {
		if val.Secret && val.Value != "" {
			s = strings.ReplaceAll(s, val.Value, RedactionString)
		}
	}
	return s
}

// Runtime provides current runtime information for the machine.
type Runtime struct {
	// BufferState contains all buffer data received whilst in the current state.
	BufferState string
	// BufferBefore is the contents of the buffer up to the most recent case match.
	BufferBefore string
	// CurrentState is the current state of the machine.
	CurrentState string
	// SignalReason is the reason for the latest signal.
	SignalReason string
	// V are the variables used by the machine.
	V Variables

	// Result is the active execution result.
	Result Result
	// ResultMessage is the active outcome description.
	ResultMessage string
	// StateAttempts is the number of consecutive case matches in the current state.
	StateAttempts int32

	mu sync.Mutex
}

// State is a single state in the machine.
type State struct {
	Name        string
	PreSleep    time.Duration
	SendInitial string
	Cases       []*Case
	cases       []caseImpl
	CaseMode    CaseMode
	// Timeout - if a case does not match within this time, jump to the timeout case (one is always
	// implicitly defined). The timer restarts each time a case matches; unmatched input does not
	// restart it.
	Timeout     time.Duration
	MaxAttempts int32

	caseSequenceIndex int
	machine           *Machine
	currentTimeout    time.Duration
	stateTimer        Timer
	attemptCount      int32
}

// Build builds the state definition and performs basic validation.
func (s *State) Build(m *Machine) error {
	s.machine = m

	if s.Timeout == 0 {
		s.Timeout = m.Parameters.DefaultTimeout
	}
	if s.MaxAttempts < 0 {
		return fmt.Errorf("State [%s]: MaxAttempts must be >= 0", s.Name)
	}

	if s.Name != EndState {
		s.appendDefaultCasesConfig()
	}

	sort.SliceStable(s.Cases, func(i, j int) bool {
		casei, casej := s.Cases[i], s.Cases[j]
		pi, pj := getSignalPriority(casei.Signal), getSignalPriority(casej.Signal)
		if pi < 100 && pj < 100 {
			if casei.SignalReason != "" && casej.SignalReason == "" {
				return true
			}
			if casej.SignalReason != "" && casei.SignalReason == "" {
				return false
			}
		}
		if pi != pj {
			return pi < pj
		}
		return false
	})

	for _, c := range s.Cases {
		if err := c.Build(s); err != nil {
			return err
		}
	}

	if err := s.validate(m); err != nil {
		return err
	}

	for _, c := range s.Cases {
		s.cases = append(s.cases, c.impl())
	}

	var hasGoto bool
	for _, c := range s.cases {
		if c.c().Goto != "" {
			hasGoto = true
			break
		}
	}
	if s.Name != EndState && !hasGoto && s.CaseMode != CaseModeSequence {
		return fmt.Errorf("State [%s]: At least one case must have a 'goto' transition", s.Name)
	}

	return nil
}

// validateTimeouts checks that the state's timeout, and any static set_timeout_ms in its cases,
// are strictly less than the global timeout (spec section 8.2.1).
func (s *State) validateTimeouts(global time.Duration) error {
	if s.Timeout >= global {
		return fmt.Errorf("State [%s]: timeout (%s) must be less than the global timeout (%s)", s.Name, s.Timeout, global)
	}
	for _, c := range s.Cases {
		if c.SetTimeout >= global {
			return fmt.Errorf("State [%s]: Case [%s]: set_timeout (%s) must be less than the global timeout (%s)", s.Name, c.Label, c.SetTimeout, global)
		}
	}
	return nil
}

func (s *State) validate(m *Machine) error {
	if err := checkTemplateVariables("send_first", s.SendInitial, m.Parameters.Variables); err != nil {
		return fmt.Errorf("State [%s]: %w", s.Name, err)
	}

	regexpMap := make(map[string]bool)
	regexpCount := 0
	signalMap := make(map[Signal]map[string]bool)

	for _, c := range s.Cases {
		if c.Regexp != "" {
			regexpCount++
			if _, ok := regexpMap[c.Regexp]; ok && s.CaseMode != CaseModeSequence {
				return fmt.Errorf("A Case with Regexp '%s' is defined more than once", c.Regexp)
			}
			regexpMap[c.Regexp] = true
		}
		if c.Signal != SignalUnknown {
			sm, ok := signalMap[c.Signal]
			if c.Signal != signalDataAvailable && c.Signal != signalVariable && sm[c.SignalReason] {
				return fmt.Errorf("A Case with Signal '%s' and SignalReason '%s' is defined more than once", c.Signal, c.SignalReason)
			}
			if !ok {
				signalMap[c.Signal] = make(map[string]bool)
			}
			signalMap[c.Signal][c.SignalReason] = true
		} else if c.SignalReason != "" {
			return fmt.Errorf("A Case with SignalReason '%s' is defined without a Signal", c.SignalReason)
		}
	}

	if s.CaseMode == CaseModeSequence && regexpCount < 2 {
		return fmt.Errorf("For CaseModeSequence, at least two Cases must have a 'Regexp' directive")
	}

	return nil
}

func (s *State) appendDefaultCasesConfig() {
	var hasGlobalTimeout, hasError, hasCancel, hasEOF, hasTimeout, hasMaxAttempts bool
	for _, c := range s.Cases {
		switch c.Signal {
		case SignalGlobalTimeout:
			hasGlobalTimeout = true
		case SignalError:
			if c.SignalReason == "" {
				hasError = true
			}
		case SignalCancel:
			hasCancel = true
		case SignalEOF:
			hasEOF = true
		case SignalTimeout:
			hasTimeout = true
		case SignalMaxAttempts:
			hasMaxAttempts = true
		}
	}

	if !hasGlobalTimeout {
		s.Cases = append(s.Cases, defaultGlobalTimeoutCase())
	}
	if !hasError {
		s.Cases = append(s.Cases, defaultErrorCase())
	}
	if !hasCancel {
		s.Cases = append(s.Cases, defaultCancelCase())
	}
	if !hasEOF {
		s.Cases = append(s.Cases, defaultEOFCase())
	}
	if !hasTimeout {
		s.Cases = append(s.Cases, defaultTimeoutCase())
	}
	if !hasMaxAttempts && s.MaxAttempts > 0 {
		s.Cases = append(s.Cases, defaultMaxAttemptsCase())
	}
}

func (s *State) processState() (string, error) {
	s.machine.Runtime.mu.Lock()
	s.machine.Runtime.BufferState = ""
	s.attemptCount = 0
	s.machine.Runtime.StateAttempts = 0
	s.machine.Runtime.mu.Unlock()

	s.rebuildCases()
	sendInitialTplt, err := mustache.ParseString(s.SendInitial)
	if err != nil {
		s.machine.injectSignal(SignalError, "Failed to build 'send_initial' template for state %s: %v", s.Name, err)
	}

	if !sleep(s.machine.clock(), s.PreSleep, s.machine.done) {
		return "", nil
	}

	s.currentTimeout = s.Timeout
	s.stateTimer = s.machine.clock().AfterFunc(s.currentTimeout, func() {
		s.machine.injectSignal(SignalTimeout, "state timeout expired (%s)", s.currentTimeout.String())
	})
	defer s.stateTimer.Stop()

	var sendData string
	var sendDataLog string
	if len(s.SendInitial) > 0 && sendInitialTplt != nil {
		var err error
		sendData, err = s.machine.runTemplate(sendInitialTplt)
		if err != nil {
			s.machine.injectSignal(SignalError, "Failed to run 'send_initial' template for state %s: %v", s.Name, err)
		}
		sendDataLog, _ = s.machine.runSanitizedTemplate(sendInitialTplt)
		if sendData != "" {
			dataBytes := []byte(sendData)
			select {
			case s.machine.writer <- dataBytes:
			case <-s.machine.done:
				return "", nil
			}
		}
	}

	s.machine.History.addEvent(&EventStateChange{
		BaseEvent: BaseEvent{
			Timestamp: s.machine.clock().Now(),
		},
		StateName: s.Name,
		Sent:      sendDataLog,
	})

	s.caseSequenceIndex = 0

	// The state's own entry signals are queued here, not on the shared signal channel: a channel
	// left full by the previous state would drop them, and a state that waits only for its
	// NoSignal case (such as the default End state) would then never finish.
	var entry []signal
	if b, _ := s.machine.buffer.Peek(); len(b) > 0 {
		entry = append(entry, signal{signal: signalDataAvailable})
	}

	for _, c := range s.Cases {
		switch c.Signal {
		case signalNoSignal:
			entry = append(entry, signal{signal: signalNoSignal})
		case signalVariable:
			entry = append(entry, signal{signal: signalVariable})
		}
	}

	for {
		var rcvSignal signal
		var ok bool
		if len(entry) > 0 {
			rcvSignal, ok, entry = entry[0], true, entry[1:]
		} else {
			select {
			case <-s.machine.done:
				return "", nil
			case rcvSignal, ok = <-s.machine.signal:
			}
		}
		logger.Debugf("[%s] Signal received (%v): %s", s.machine.Name, ok, rcvSignal.String())
		if rcvSignal.signal == SignalUnknown {
			return "", fmt.Errorf("Unknown signal received: %s", rcvSignal.String())
		}
		s.machine.Runtime.SignalReason = rcvSignal.reason
		var c caseImpl
		var err error
		var processedData bool
		var matched bool
		sequenceIndex := -1
		for _, c = range s.cases {
			if c.features()[caseFeatureDataMatcher] {
				processedData = true
			}
			if s.CaseMode == CaseModeSequence && c.features()[caseFeatureSequenced] {
				sequenceIndex++
				if s.caseSequenceIndex != sequenceIndex {
					continue
				}
			}
			event := &EventCaseMatch{
				BaseEvent:        BaseEvent{Timestamp: s.machine.clock().Now()},
				Case:             c.c(),
				StateName:        s.Name,
				ChangedVariables: Variables{},
				SequenceCase:     s.caseSequenceIndex,
			}
			matched, err = c.match(rcvSignal, event)
			if err != nil {
				return "", err
			}
			if matched {
				// Matched case, restart the timeout timer (applying any SetTimeout from the case).
				// Only a case match restarts the timer, so unmatched signals such as incoming data
				// do not extend the State's timeout.
				s.stateTimer.Reset(s.currentTimeout)

				s.attemptCount++
				s.machine.Runtime.mu.Lock()
				s.machine.Runtime.StateAttempts = s.attemptCount
				s.machine.Runtime.mu.Unlock()

				if s.MaxAttempts > 0 && s.attemptCount >= s.MaxAttempts {
					s.machine.injectSignal(SignalMaxAttempts, "max attempts reached (%d)", s.MaxAttempts)
				}
				if s.CaseMode == CaseModeSequence && c.features()[caseFeatureSequenced] {
					s.caseSequenceIndex++
				}
				break
			} else if s.CaseMode == CaseModeSequence && c.features()[caseFeatureSequenced] && c.features()[caseFeatureSequenceAlwaysMatch] {
				s.caseSequenceIndex++
				break
			}
		}
		if processedData || (matched && c.c().Flush) {
			s.machine.buffer.Next()
		} else {
			// Raise the stream's error only for a signal that isn't already one: otherwise, in a
			// state with no case for it, each Error received raises another, the loop spins with
			// the channel full, and even the state and global timeouts are dropped.
			_, err := s.machine.buffer.Peek()
			switch {
			case rcvSignal.signal == SignalEOF || rcvSignal.signal == SignalError:
			case err == io.EOF:
				s.machine.injectSignal(SignalEOF, "%s", err.Error())
			case err != nil:
				s.machine.injectSignal(SignalError, "%s", err.Error())
			}
		}
		if matched && c.c().Goto != "" {
			logger.Debugf("[%s/%s/%s/%s] Goto: %s", s.machine.Name, s.Name, c.c().Signal, c.c().Regexp, c.c().Goto)
			return c.c().Goto, nil
		}
	}
}

func (s *State) rebuildCases() error {
	for i, c := range s.cases {
		if err := c.rebuild(); err != nil {
			s.machine.injectSignal(SignalError, "Failed to build regex for case %d: %v", i, err)
		}
	}
	return nil
}

func defaultEndState() *State {
	return &State{
		Name: EndState,
		Cases: []*Case{
			&Case{Goto: EndState},
		},
	}
}

type caseFeature int

const (
	caseFeatureDataMatcher caseFeature = iota
	caseFeatureSequenced
	caseFeatureSequenceAlwaysMatch
)

type caseImpl interface {
	c() *Case
	match(signal, *EventCaseMatch) (bool, error)
	rebuild() error
	features() map[caseFeature]bool
}

// Case implements a case in a State to be matched.
type Case struct {
	Label        string
	Regexp       string
	re           *regexp.Regexp
	Signal       Signal
	SignalReason string
	MatchVar     string

	PreSleep         time.Duration
	Send             string
	PostSleep        time.Duration
	Flush            bool
	SetResult        Result
	SetResultMessage string
	LogMessage       string
	SetVariable      map[string]string
	SetTimeout       time.Duration
	Goto             string

	state             *State
	sendTplt          *mustache.Template
	resultMessageTplt *mustache.Template
	logMessageTplt    *mustache.Template
	setVariableTmplt  map[string]*mustache.Template
}

func (c *Case) Build(s *State) error {
	var err error
	c.state = s
	c.setVariableTmplt = make(map[string]*mustache.Template)
	if c.sendTplt, err = mustache.ParseString(c.Send); err != nil {
		return err
	}
	if c.resultMessageTplt, err = mustache.ParseString(c.SetResultMessage); err != nil {
		return err
	}
	if c.logMessageTplt, err = mustache.ParseString(c.LogMessage); err != nil {
		return err
	}
	for k, v := range c.SetVariable {
		if c.setVariableTmplt[k], err = mustache.ParseString(v); err != nil {
			return err
		}
	}
	if err := c.validate(s.machine); err != nil {
		return err
	}
	return nil
}

func (c *Case) validate(m *Machine) error {
	var matchCount int
	if c.Signal != SignalUnknown {
		matchCount++
	}
	if c.Regexp != "" {
		matchCount++
		c.Signal = signalDataAvailable
		if c.MatchVar != "" {
			c.Signal = signalVariable
		}
	}
	if matchCount > 1 {
		return fmt.Errorf("Case [%s]: Must have at most one match criteria (Regexp or Signal)", c.Label)
	}
	if matchCount == 0 {
		c.Signal = signalNoSignal
	}

	for name := range c.SetVariable {
		if _, ok := m.Parameters.Variables[name]; !ok {
			return fmt.Errorf("Variable '%s' must be defined in the machine's Parameters", name)
		}
	}

	if c.MatchVar != "" {
		if _, ok := m.Parameters.Variables[c.MatchVar]; !ok {
			return fmt.Errorf("Variable '%s' must be defined in the machine's Parameters", c.MatchVar)
		}
	}

	if c.Goto != "" {
		if m.getState(c.Goto) == nil {
			return fmt.Errorf("Goto: State '%s' must be defined in the machine's States", c.Goto)
		}
	}

	vars := m.Parameters.Variables
	for _, re := range []string{c.Regexp, c.SignalReason} {
		if err := checkCaptureGroups(re, vars); err != nil {
			return fmt.Errorf("Case [%s]: %w", c.Label, err)
		}
	}
	templates := []struct{ field, tmpl string }{
		{"send", c.Send},
		{"result_message", c.SetResultMessage},
		{"log_message", c.LogMessage},
		{"regexp", c.Regexp},
		{"signal_reason", c.SignalReason},
	}
	for name, v := range c.SetVariable {
		templates = append(templates, struct{ field, tmpl string }{"set_variable " + name, v})
	}
	for _, t := range templates {
		if err := checkTemplateVariables(t.field, t.tmpl, vars); err != nil {
			return fmt.Errorf("Case [%s]: %w", c.Label, err)
		}
	}

	return nil
}

func (c *Case) impl() caseImpl {
	switch {
	case c.Regexp != "" && c.MatchVar != "":
		return &caseMatchVariable{Case: c}
	case c.Regexp != "":
		return &caseMatchRegexp{Case: c}
	case c.Signal != signalNoSignal:
		return &caseMatchSignal{Case: c}
	default:
		return &caseMatchAlways{Case: c}
	}
}

func (c *Case) rebuildRegexp(r string) error {
	t, err := mustache.ParseString(r)
	if err != nil {
		return err
	}
	reStr, err := c.state.machine.runTemplate(t)
	if err != nil {
		return err
	}
	c.re, err = regexp.Compile(reStr)
	if err != nil {
		return err
	}
	// Validate regex subexpressions are valid variables.
	for _, name := range c.re.SubexpNames() {
		if _, ok := c.state.machine.Parameters.Variables[name]; name != "" && !ok {
			return fmt.Errorf("Regexp subexpression '%s' must be a declared variable", name)
		}
	}
	return nil
}

func (c *Case) extractVariables(s string, event *EventCaseMatch) error {
	match := c.re.FindStringSubmatch(s)
	if len(match) == 0 {
		return nil
	}
	event.MatchedString = match[0]
	names := c.re.SubexpNames()
	for i, name := range names {
		if i == 0 || name == "" {
			continue
		}
		val := match[i]
		if c.state.machine.Parameters.Variables[name] == nil {
			c.state.machine.injectSignal(SignalError, "In case [%s]: Regex named group '%s' must be defined in the machine's Parameters", c.Regexp, name)
			return fmt.Errorf("[%s] Variable '%s' must be defined in the machine's Parameters", c.state.machine.Name, name)
		}
		c.state.machine.Runtime.V[name].Value = val
		if c.state.machine.Parameters.Variables[name].Secret {
			event.ChangedVariables[name] = &Variable{Name: name, Value: RedactionString}
		} else {
			event.ChangedVariables[name] = &Variable{Name: name, Value: val}
		}
	}
	return nil
}

func (c *Case) handleMatch(rcvSignal signal, event *EventCaseMatch) (bool, error) {
	logger.Debugf("[%s/%s/%s] Case matched: %s (%s)", c.state.machine.Name, c.state.Name, c.Label, c.Signal.String(), rcvSignal.String())

	if event.Buffer == "" {
		buf, _ := c.state.machine.buffer.Peek()
		event.Buffer = c.state.machine.redact(string(buf))
	}

	if c.Signal != signalDataAvailable {
		b, _ := c.state.machine.buffer.Peek()
		c.state.machine.Runtime.BufferBefore = string(b)
	}

	if !sleep(c.state.machine.clock(), c.PreSleep, c.state.machine.done) {
		return true, nil
	}

	if len(c.Send) > 0 {
		sendStr, err := c.state.machine.runTemplate(c.sendTplt)
		if err != nil {
			return false, err
		}
		var sendStrLog string
		if c.sendTplt != nil {
			sendStrLog, _ = c.state.machine.runSanitizedTemplate(c.sendTplt)
		}
		if sendStr != "" {
			event.Sent = sendStrLog
			sendBytes := []byte(sendStr)
			select {
			case c.state.machine.writer <- sendBytes:
			case <-c.state.machine.done:
				return true, nil
			}
		}
	}

	if !sleep(c.state.machine.clock(), c.PostSleep, c.state.machine.done) {
		return true, nil
	}

	if c.Flush {
		c.state.machine.buffer.Flush(-1)
	}

	if c.SetResult != ResultUnknown {
		c.state.machine.Result = c.SetResult
	}
	if c.SetResultMessage != "" {
		resultMsg, err := c.state.machine.runTemplate(c.resultMessageTplt)
		if err != nil {
			return false, err
		}
		c.state.machine.ResultMessage = resultMsg
	}
	if c.LogMessage != "" {
		logMsg, err := c.state.machine.runTemplate(c.logMessageTplt)
		if err != nil {
			return false, err
		}
		event.LogMessage = logMsg
		logger.Infof("[%s] %s", c.state.machine.Name, logMsg)
	}

	for name := range c.SetVariable {
		val, err := c.state.machine.runTemplate(c.setVariableTmplt[name])
		if err != nil {
			return false, err
		}
		c.state.machine.Runtime.mu.Lock()
		c.state.machine.Runtime.V[name].Value = val
		c.state.machine.Runtime.mu.Unlock()
		if c.state.machine.Parameters.Variables[name].Secret {
			event.ChangedVariables[name] = &Variable{Name: name, Value: RedactionString}
		} else {
			event.ChangedVariables[name] = &Variable{Name: name, Value: val}
		}
	}
	if len(c.SetVariable) > 0 {
		if err := c.state.rebuildCases(); err != nil {
			return false, err
		}
	}

	if c.SetTimeout != 0 {
		c.state.currentTimeout = c.SetTimeout
	}

	if c.Signal == SignalMaxAttempts {
		c.state.attemptCount = 0
		c.state.machine.Runtime.StateAttempts = 0
	}

	c.state.machine.History.addEvent(event)

	return true, nil
}

type caseMatchRegexp struct {
	*Case
}

func (c *caseMatchRegexp) c() *Case {
	return c.Case
}

func (c *caseMatchRegexp) features() map[caseFeature]bool {
	return map[caseFeature]bool{caseFeatureDataMatcher: true, caseFeatureSequenced: true}
}

func (c *caseMatchRegexp) rebuild() error {
	return c.rebuildRegexp(c.Regexp)
}

func (c *caseMatchRegexp) match(s signal, event *EventCaseMatch) (bool, error) {
	var buf []byte
	var err error

	defer func() {
		switch err {
		case nil:
		case io.EOF:
			c.state.machine.injectSignal(SignalEOF, "%s", err.Error())
		default:
			c.state.machine.injectSignal(SignalError, "%s", err.Error())
		}
	}()

	if s.signal != signalDataAvailable {
		return false, nil
	}
	buf, err = c.state.machine.buffer.Peek()
	match := c.re.FindIndex(buf)
	if match == nil {
		return false, nil
	}
	c.state.machine.Runtime.mu.Lock()
	c.state.machine.Runtime.BufferBefore = string(buf)
	c.state.machine.buffer.Flush(match[1])
	if len(buf) > match[1] {
		c.state.machine.injectSignal(signalDataAvailable, "")
	}
	if err := c.extractVariables(string(buf), event); err != nil {
		c.state.machine.Runtime.mu.Unlock()
		return false, err
	}
	// Redact after extracting variables, so a secret harvested by this match is redacted too.
	event.Buffer = c.state.machine.redact(string(buf))
	c.state.machine.Runtime.mu.Unlock()
	return c.Case.handleMatch(s, event)
}

type caseMatchSignal struct {
	*Case
}

func (c *caseMatchSignal) c() *Case {
	return c.Case
}

func (c *caseMatchSignal) features() map[caseFeature]bool {
	return map[caseFeature]bool{caseFeatureDataMatcher: false, caseFeatureSequenced: false}
}

func (c *caseMatchSignal) rebuild() error {
	return c.rebuildRegexp(c.SignalReason)
}

func (c *caseMatchSignal) match(s signal, event *EventCaseMatch) (bool, error) {
	if c.Case.Signal != s.signal || !c.re.MatchString(s.reason) {
		return false, nil
	}
	c.state.machine.Runtime.mu.Lock()
	err := c.extractVariables(s.reason, event)
	c.state.machine.Runtime.mu.Unlock()
	if err != nil {
		return false, err
	}
	return c.Case.handleMatch(s, event)
}

type caseMatchVariable struct {
	*Case
	matched bool
}

func (c *caseMatchVariable) c() *Case {
	return c.Case
}

func (c *caseMatchVariable) features() map[caseFeature]bool {
	return map[caseFeature]bool{
		caseFeatureDataMatcher:         false,
		caseFeatureSequenced:           true,
		caseFeatureSequenceAlwaysMatch: true,
	}
}

func (c *caseMatchVariable) rebuild() error {
	c.matched = false
	return c.rebuildRegexp(c.Regexp)
}

func (c *caseMatchVariable) match(s signal, event *EventCaseMatch) (bool, error) {
	if c.matched {
		return false, nil
	}
	if s.signal != signalNoSignal && s.signal != signalVariable && s.signal != signalDataAvailable {
		return false, nil
	}
	defer func() {
		if c.state.CaseMode == CaseModeSequence {
			c.state.machine.injectSignal(signalVariable, "")
		}
	}()
	varValue := c.state.machine.Runtime.V[c.MatchVar].Value
	match := c.re.FindStringIndex(varValue)
	if match == nil {
		return false, nil
	}
	c.state.machine.Runtime.mu.Lock()
	if err := c.extractVariables(varValue, event); err != nil {
		c.state.machine.Runtime.mu.Unlock()
		return false, err
	}
	c.state.machine.Runtime.mu.Unlock()
	c.matched = true
	return c.Case.handleMatch(s, event)
}

type caseMatchAlways struct {
	*Case
}

func (c *caseMatchAlways) c() *Case {
	return c.Case
}

func (c *caseMatchAlways) features() map[caseFeature]bool {
	return map[caseFeature]bool{caseFeatureDataMatcher: false, caseFeatureSequenced: true}
}

func (c *caseMatchAlways) rebuild() error {
	return nil
}

func (c *caseMatchAlways) match(s signal, event *EventCaseMatch) (bool, error) {
	if s.signal == signalNoSignal {
		return c.Case.handleMatch(s, event)
	}
	return false, nil
}

func defaultGlobalTimeoutCase() *Case {
	return &Case{
		Label:            "Signal_GlobalTimeout",
		Signal:           SignalGlobalTimeout,
		SetResult:        ResultTimeout,
		SetResultMessage: "In state '{{{CurrentState}}}': {{{SignalReason}}}",
		Goto:             EndState,
	}
}

func defaultErrorCase() *Case {
	return &Case{
		Label:            "Signal_Error",
		Signal:           SignalError,
		SetResult:        ResultFailure,
		SetResultMessage: "Error in state '{{{CurrentState}}}': {{{SignalReason}}}",
		Goto:             EndState,
	}
}

func defaultMaxAttemptsCase() *Case {
	return &Case{
		Label:            "Signal_MaxAttempts",
		Signal:           SignalMaxAttempts,
		SetResult:        ResultLooping,
		SetResultMessage: "In state '{{{CurrentState}}}': {{{SignalReason}}}",
		Goto:             EndState,
	}
}

func defaultCancelCase() *Case {
	return &Case{
		Label:            "Signal_Cancel",
		Signal:           SignalCancel,
		SetResult:        ResultCancelled,
		SetResultMessage: "Cancel signal received",
		Goto:             EndState,
	}
}

func defaultEOFCase() *Case {
	return &Case{
		Label:            "Signal_EOF",
		Signal:           SignalEOF,
		SetResult:        ResultFailure,
		SetResultMessage: "EOF received in state '{{{CurrentState}}}'",
		Goto:             EndState,
	}
}

func defaultTimeoutCase() *Case {
	return &Case{
		Label:            "Signal_Timeout",
		Signal:           SignalTimeout,
		SetResult:        ResultTimeout,
		SetResultMessage: "Timeout in state '{{{CurrentState}}}': {{{SignalReason}}}",
		Goto:             EndState,
	}
}

func defaultCases() []*Case {
	return []*Case{
		defaultGlobalTimeoutCase(),
		defaultErrorCase(),
		defaultCancelCase(),
		defaultEOFCase(),
		defaultTimeoutCase(),
	}
}
