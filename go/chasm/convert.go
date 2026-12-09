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
	"sort"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// FromProto converts a CHASM State machine proto to a Go struct.
func FromProto(m *pb.Machine) Machine {
	p := m.GetParameters()
	paramVariables := make(map[string]*Variable)
	for _, v := range p.GetVariable() {
		variable := Variable{
			Name:   v.GetName(),
			Value:  v.GetValue(),
			Secret: v.GetSecret(),
		}
		paramVariables[v.GetName()] = &variable
	}

	parameters := Parameters{
		StartState:     p.GetStartState(),
		DefaultTimeout: time.Duration(p.GetDefaultTimeoutMs()) * time.Millisecond,
		GlobalTimeout:  time.Duration(p.GetGlobalTimeoutMs()) * time.Millisecond,
		Variables:      paramVariables,
	}

	protoStates := m.GetState()
	var states []*State
	for _, s := range protoStates {
		protoCases := s.GetCase()
		var cases []*Case
		for _, c := range protoCases {
			variables := make(map[string]string)
			for _, v := range c.GetSetVariable() {
				variables[v.GetName()] = v.GetValue()
			}

			var signal Signal
			switch c.GetSignal() {
			case pb.Signal_S_UNKNOWN:
				signal = SignalUnknown
			case pb.Signal_S_EOF:
				signal = SignalEOF
			case pb.Signal_S_CANCEL:
				signal = SignalCancel
			case pb.Signal_S_TIMEOUT:
				signal = SignalTimeout
			case pb.Signal_S_ERROR:
				signal = SignalError
			case pb.Signal_S_GLOBAL_TIMEOUT:
				signal = SignalGlobalTimeout
			case pb.Signal_S_MAX_ATTEMPTS:
				signal = SignalMaxAttempts
			}

			var result Result
			switch c.GetResult() {
			case pb.Result_R_UNKNOWN:
				result = ResultUnknown
			case pb.Result_R_SUCCESS:
				result = ResultSuccess
			case pb.Result_R_FAILURE:
				result = ResultFailure
			case pb.Result_R_TIMEOUT:
				result = ResultTimeout
			case pb.Result_R_LOOPING:
				result = ResultLooping
			case pb.Result_R_CANCELLED:
				result = ResultCancelled
			}

			cs := &Case{
				Label:            c.GetLabel(),
				Regexp:           c.GetRegexp(),
				MatchVar:         c.GetMatchVar(),
				Signal:           signal,
				SignalReason:     c.GetSignalReason(),
				PreSleep:         time.Duration(c.GetPreSleepMs()) * time.Millisecond,
				Send:             c.GetSend(),
				PostSleep:        time.Duration(c.GetPostSleepMs()) * time.Millisecond,
				Flush:            c.GetFlush(),
				SetResult:        result,
				SetResultMessage: c.GetResultMessage(),
				LogMessage:       c.GetLogMessage(),
				SetVariable:      variables,
				SetTimeout:       time.Duration(c.GetSetTimeoutMs()) * time.Millisecond,
				Goto:             c.GetGoto(),
			}

			cases = append(cases, cs)
		}

		var caseMode CaseMode
		switch s.GetMode() {
		case pb.State_C_ANY:
			caseMode = CaseModeAny
		case pb.State_C_SEQUENCE:
			caseMode = CaseModeSequence
		}

		state := &State{
			Name:        s.GetName(),
			PreSleep:    time.Duration(s.GetPreSleepMs()) * time.Millisecond,
			SendInitial: s.GetSendFirst(),
			Cases:       cases,
			CaseMode:    caseMode,
			Timeout:     time.Duration(s.GetTimeoutMs()) * time.Millisecond,
			MaxAttempts: s.GetMaxAttempts(),
		}

		states = append(states, state)
	}

	machine := Machine{
		Name:        m.GetName(),
		Description: m.GetDescription(),
		Version:     m.GetVersion(),
		States:      states,
		Parameters:  parameters,
	}

	if rt := m.GetRuntime(); rt != nil {
		machine.Runtime = runtimeFromProto(rt)
	}

	return machine
}

// ToProto converts a CHASM State machine Go struct to a proto.
func ToProto(m Machine) *pb.Machine {
	machine := &pb.Machine{}
	if m.Name != "" {
		machine.SetName(m.Name)
	}
	if m.Description != "" {
		machine.SetDescription(m.Description)
	}
	if m.Version != "" {
		machine.SetVersion(m.Version)
	}

	parameters := &pb.Parameters{}
	if ss := m.Parameters.StartState; ss != "" {
		parameters.SetStartState(ss)
	}
	if dt := m.Parameters.DefaultTimeout; dt > 0 {
		parameters.SetDefaultTimeoutMs(dt.Milliseconds())
	}
	if gt := m.Parameters.GlobalTimeout; gt > 0 {
		parameters.SetGlobalTimeoutMs(gt.Milliseconds())
	}
	var variables []*pb.Variable
	for k, v := range m.Parameters.Variables {
		variables = append(variables, pb.Variable_builder{Name: proto.String(k), Value: proto.String(v.Value), Secret: proto.Bool(v.Secret)}.Build())
	}
	if len(variables) > 0 {
		parameters.SetVariable(variables)
	}
	machine.SetParameters(parameters)

	var states []*pb.State
	for _, s := range m.States {
		state := stateToProto(s)
		states = append(states, state)
	}
	if len(states) > 0 {
		machine.SetState(states)
	}

	if m.Runtime != nil {
		machine.SetRuntime(runtimeToProto(m.Runtime))
	}

	return machine
}

func runtimeFromProto(rt *pb.Runtime) *Runtime {
	runtime := &Runtime{
		CurrentState:  rt.GetCurrentState(),
		V:             make(Variables),
		Result:        resultFromProto(rt.GetResult()),
		ResultMessage: rt.GetResultMessage(),
		StateAttempts: rt.GetStateAttempts(),
	}
	for _, v := range rt.GetVariable() {
		runtime.V[v.GetName()] = &Variable{
			Name:   v.GetName(),
			Value:  v.GetValue(),
			Secret: v.GetSecret(),
		}
	}
	return runtime
}

func runtimeToProto(r *Runtime) *pb.Runtime {
	runtime := &pb.Runtime{}
	if r.CurrentState != "" {
		runtime.SetCurrentState(r.CurrentState)
	}
	for _, v := range r.V {
		vr := pb.Variable_builder{Name: proto.String(v.Name), Value: proto.String(v.Value)}.Build()
		if v.Secret {
			vr.SetSecret(true)
		}
		runtime.SetVariable(append(runtime.GetVariable(), vr))
	}
	if r.Result != ResultUnknown {
		runtime.SetResult(resultToProto(r.Result))
	}
	if r.ResultMessage != "" {
		runtime.SetResultMessage(r.ResultMessage)
	}
	runtime.SetStateAttempts(r.StateAttempts)
	return runtime
}

func stateToProto(s *State) *pb.State {
	state := &pb.State{}
	if n := s.Name; n != "" {
		state.SetName(n)
	}
	if si := s.SendInitial; si != "" {
		state.SetSendFirst(si)
	}
	if t := s.Timeout; t > 0 {
		state.SetTimeoutMs(t.Milliseconds())
	}
	if ps := s.PreSleep; ps > 0 {
		state.SetPreSleepMs(ps.Milliseconds())
	}
	if ma := s.MaxAttempts; ma > 0 {
		state.SetMaxAttempts(ma)
	}

	switch s.CaseMode {
	case CaseModeSequence:
		state.SetMode(pb.State_C_SEQUENCE)
	case CaseModeAny:
		state.SetMode(pb.State_C_ANY)
	}

	var cases []*pb.Case
	for _, c := range s.Cases {
		cs := caseToProto(c)
		cases = append(cases, cs)
	}
	if len(cases) > 0 {
		state.SetCase(cases)
	}
	return state
}

func caseToProto(c *Case) *pb.Case {
	cs := &pb.Case{}
	if l := c.Label; l != "" {
		cs.SetLabel(l)
	}
	if ps := c.PreSleep; ps > 0 {
		cs.SetPreSleepMs(ps.Milliseconds())
	}
	if ps := c.PostSleep; ps > 0 {
		cs.SetPostSleepMs(ps.Milliseconds())
	}
	if s := c.Send; s != "" {
		cs.SetSend(s)
	}
	if c.Flush {
		cs.SetFlush(c.Flush)
	}
	if srm := c.SetResultMessage; srm != "" {
		cs.SetResultMessage(srm)
	}
	if lm := c.LogMessage; lm != "" {
		cs.SetLogMessage(lm)
	}
	if st := c.SetTimeout; st > 0 {
		cs.SetSetTimeoutMs(st.Milliseconds())
	}
	if g := c.Goto; g != "" {
		cs.SetGoto(g)
	}

	switch c.Signal {
	case SignalEOF:
		cs.SetSignal(pb.Signal_S_EOF)
	case SignalCancel:
		cs.SetSignal(pb.Signal_S_CANCEL)
	case SignalTimeout:
		cs.SetSignal(pb.Signal_S_TIMEOUT)
	case SignalError:
		cs.SetSignal(pb.Signal_S_ERROR)
	case SignalGlobalTimeout:
		cs.SetSignal(pb.Signal_S_GLOBAL_TIMEOUT)
	case SignalMaxAttempts:
		cs.SetSignal(pb.Signal_S_MAX_ATTEMPTS)
	}

	if r := c.Regexp; r != "" {
		cs.SetRegexp(r)
	}

	if mv := c.MatchVar; mv != "" {
		cs.SetMatchVar(mv)
	}
	if sr := c.SignalReason; sr != "" {
		cs.SetSignalReason(sr)
	}

	if r := resultToProto(c.SetResult); r != pb.Result_R_UNKNOWN {
		cs.SetResult(r)
	}

	if len(c.SetVariable) > 0 {
		var setVariables []*pb.Variable
		for k, v := range c.SetVariable {
			setVariables = append(setVariables, pb.Variable_builder{Name: proto.String(k), Value: proto.String(v)}.Build())
		}
		cs.SetSetVariable(setVariables)
	}
	return cs
}

func variablesToProto(vars Variables) []*pb.Variable {
	var variables []*pb.Variable
	for k, v := range vars {
		variables = append(variables, pb.Variable_builder{Name: proto.String(k), Value: proto.String(v.Value)}.Build())
	}
	sort.Slice(variables, func(i, j int) bool { return variables[i].GetName() < variables[j].GetName() })
	return variables
}

func resultToProto(r Result) pb.Result {
	switch r {
	case ResultSuccess:
		return pb.Result_R_SUCCESS
	case ResultFailure:
		return pb.Result_R_FAILURE
	case ResultTimeout:
		return pb.Result_R_TIMEOUT
	case ResultLooping:
		return pb.Result_R_LOOPING
	case ResultCancelled:
		return pb.Result_R_CANCELLED
	default:
		return pb.Result_R_UNKNOWN
	}
}

func resultFromProto(r pb.Result) Result {
	switch r {
	case pb.Result_R_SUCCESS:
		return ResultSuccess
	case pb.Result_R_FAILURE:
		return ResultFailure
	case pb.Result_R_TIMEOUT:
		return ResultTimeout
	case pb.Result_R_LOOPING:
		return ResultLooping
	case pb.Result_R_CANCELLED:
		return ResultCancelled
	default:
		return ResultUnknown
	}
}

// HistoryProto returns the machine's recorded history as a proto, with the machine (including its
// run-time state) attached. Secret variable values are redacted from the attached machine, as
// they are from the rest of the history, so the result is safe to store or display.
func (m *Machine) HistoryProto() *pb.History {
	h := HistoryToProto(m.History)
	mp := ToProto(*m)
	redactVariables(mp.GetParameters().GetVariable())
	redactVariables(mp.GetRuntime().GetVariable())
	h.SetMachine(mp)
	return h
}

// redactVariables replaces the values of secret variables with RedactionString.
func redactVariables(vars []*pb.Variable) {
	for _, v := range vars {
		if v.GetSecret() && v.GetValue() != "" {
			v.SetValue(RedactionString)
		}
	}
}

// HistoryToProto converts a CHASM History Go struct to a proto.
//
// The returned History does not include the machine. Callers wanting a complete record should set
// it with SetMachine(ToProto(m)), which also carries the machine's Runtime (final state and
// variable values).
func HistoryToProto(h *History) *pb.History {
	hpb := pb.History_builder{
		StartTimeMs: proto.Int64(h.StartTime.UnixMilli()),
		EndTimeMs:   proto.Int64(h.EndTime.UnixMilli()),
		Buffer:      proto.String(h.Buffer),
	}.Build()
	if h.StartTime.IsZero() {
		hpb.ClearStartTimeMs()
	}
	if h.EndTime.IsZero() {
		hpb.ClearEndTimeMs()
	}
	for _, ev := range h.Events() {
		epb := &pb.Event{}
		switch e := ev.(type) {
		case *EventMachineStart:
			epb.SetTimestampMs(e.Timestamp.UnixMilli())
			if e.LogMessage != "" {
				epb.SetLogMessage(e.LogMessage)
			}
			if e.Buffer != "" {
				epb.SetBuffer(e.Buffer)
			}
			epb.SetMachineStart(&pb.MachineStartEvent{})
		case *EventStateChange:
			epb.SetTimestampMs(e.Timestamp.UnixMilli())
			if e.LogMessage != "" {
				epb.SetLogMessage(e.LogMessage)
			}
			if e.Buffer != "" {
				epb.SetBuffer(e.Buffer)
			}
			epb.SetStateChange(pb.StateChangeEvent_builder{
				StateName: proto.String(e.StateName),
				Sent:      proto.String(e.Sent),
			}.Build())
		case *EventCaseMatch:
			epb.SetTimestampMs(e.Timestamp.UnixMilli())
			if e.LogMessage != "" {
				epb.SetLogMessage(e.LogMessage)
			}
			if e.Buffer != "" {
				epb.SetBuffer(e.Buffer)
			}
			epb.SetCaseMatch(pb.CaseMatchEvent_builder{
				StateName:       proto.String(e.StateName),
				CaseLabel:       proto.String(e.Case.Label),
				MatchedString:   proto.String(e.MatchedString),
				ChangedVariable: variablesToProto(e.ChangedVariables),
				SequenceNumber:  proto.Int32(int32(e.SequenceCase)),
				Sent:            proto.String(e.Sent),
			}.Build())
		case *EventMachineEnd:
			epb.SetTimestampMs(e.Timestamp.UnixMilli())
			if e.LogMessage != "" {
				epb.SetLogMessage(e.LogMessage)
			}
			if e.Buffer != "" {
				epb.SetBuffer(e.Buffer)
			}
			epb.SetMachineEnd(pb.MachineEndEvent_builder{
				Result:        resultToProto(e.Result).Enum(),
				ResultMessage: proto.String(e.Reason),
			}.Build())

		default:
			logger.Errorf("Unknown event type: %T", e)
		}
		hpb.SetEvent(append(hpb.GetEvent(), epb))
	}
	return hpb
}
