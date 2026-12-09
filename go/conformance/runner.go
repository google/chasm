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

// Package conformance runs the language-neutral Chasm conformance cases
// (spec/conformance) against the Go engine.
package conformance

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/prototext"

	"github.com/google/chasm/go/chasm"
	"github.com/google/chasm/go/chasm/chasmtest"
	cpb "github.com/google/chasm/go/proto/chasm/conformance/v1"
	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// Options configure a conformance run.
type Options struct {
	// Settle is how long the engine must show no activity (writes, history events or clock
	// changes) for it to be considered settled after a step. Defaults to 25ms.
	Settle time.Duration
	// Timeout bounds real-time waits for the engine (settling, expected writes, termination).
	// Defaults to 10s.
	Timeout time.Duration
}

func (o Options) withDefaults() Options {
	if o.Settle == 0 {
		o.Settle = 25 * time.Millisecond
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	return o
}

// epoch is the virtual time at which every case starts.
var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Default environment: data is committed to the buffer as soon as it is received (a chunk size
// equal to the buffer size disables aggregation delay).
const (
	defaultBufferSize    = 4096
	defaultChunkInterval = 100 * time.Millisecond
)

// RunCase runs a conformance case against the Go engine. It returns a description of each way in
// which the engine's behaviour differed from the expectation; none means the case passed.
func RunCase(ctx context.Context, c *cpb.Case, opts Options) []string {
	opts = opts.withDefaults()
	r := &run{c: c, opts: opts}
	return r.execute(ctx)
}

type run struct {
	c    *cpb.Case
	opts Options

	clk    *chasmtest.FakeClock
	m      *chasm.Machine
	device *io.PipeWriter
	done   chan struct{}
	cancel context.CancelFunc

	mu       sync.Mutex
	written  strings.Builder
	consumed int // Bytes of written already matched by expect_written steps.
	events   []chasm.Event

	failures []string
}

func (r *run) fail(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func (r *run) execute(ctx context.Context) []string {
	m := chasm.FromProto(r.c.GetMachine())
	r.m = &m
	r.clk = chasmtest.NewFakeClock(epoch)
	r.m.Clock = r.clk

	err := r.m.Build()
	switch {
	case r.c.GetExpect().HasRejected():
		if err == nil {
			r.fail("machine was accepted, want it rejected by validation (%s)", r.c.GetExpect().GetRejected().GetReason())
		}
		return r.failures
	case err != nil:
		r.fail("machine was rejected by validation: %v", err)
		return r.failures
	case !r.c.GetExpect().HasRun():
		r.fail("case has no expectation")
		return r.failures
	}

	for _, in := range r.c.GetInput() {
		v, ok := r.m.Runtime.V[in.GetName()]
		if !ok {
			r.fail("input variable %q is not declared by the machine", in.GetName())
			return r.failures
		}
		v.Value = in.GetValue()
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	runCtx, runCancel := context.WithCancel(ctx)
	r.cancel = runCancel

	devR, devW := io.Pipe()
	outR, outW := io.Pipe()
	r.device = devW
	defer devR.Close()
	defer outR.Close()

	go func() {
		b := make([]byte, 1024)
		for {
			n, err := outR.Read(b)
			r.mu.Lock()
			r.written.Write(b[:n])
			r.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	listener := r.m.History.GetEventListener()
	go func() {
		for e := range listener {
			r.mu.Lock()
			r.events = append(r.events, e)
			r.mu.Unlock()
		}
	}()

	env := r.c.GetEnv()
	buf := &chasm.Buffer{
		In:            devR,
		Out:           outW,
		Clock:         r.clk,
		BufferSize:    defaultBufferSize,
		ChunkSize:     defaultBufferSize,
		ChunkInterval: defaultChunkInterval,
	}
	if v := env.GetBufferSize(); v > 0 {
		buf.BufferSize = int(v)
	}
	if v := env.GetChunkSize(); v > 0 {
		buf.ChunkSize = int(v)
	}
	if v := env.GetChunkIntervalMs(); v > 0 {
		buf.ChunkInterval = time.Duration(v) * time.Millisecond
	}
	buf.Start(ctx)
	buf.Next()

	r.done = make(chan struct{})
	go func() {
		defer close(r.done)
		if err := r.m.Start(runCtx, buf); err != nil {
			r.fail("Start() failed: %v", err)
		}
	}()

	r.settle()
	for i, s := range r.c.GetStep() {
		if !r.step(i, s) {
			break
		}
	}
	r.checkRun(r.c.GetExpect().GetRun())
	return r.failures
}

// step performs one scripted step, reporting false if the case cannot continue.
func (r *run) step(i int, s *cpb.Step) bool {
	switch {
	case s.HasDeviceSend():
		data := s.GetDeviceSend()
		// The pipe write blocks until the buffer reads the data, which it only does when the machine
		// requests more, so write asynchronously.
		go io.WriteString(r.device, data)
	case s.HasExpectWritten():
		return r.expectWritten(i, s.GetExpectWritten())
	case s.HasAdvanceMs():
		r.advance(time.Duration(s.GetAdvanceMs()) * time.Millisecond)
	case s.HasDeviceClose():
		r.device.Close()
	case s.HasCancel():
		r.cancel()
	default:
		r.fail("step %d: unsupported or empty step", i)
		return false
	}
	r.settle()
	return true
}

// advance moves the virtual clock forward by d, one due timer at a time, letting the engine settle
// after each so that timers it re-arms in response are scheduled relative to the correct time.
func (r *run) advance(d time.Duration) {
	target := r.clk.Now().Add(d)
	for {
		next, ok := r.clk.NextDeadline()
		if !ok || next.After(target) {
			break
		}
		if wait := next.Sub(r.clk.Now()); wait > 0 {
			r.clk.Advance(wait)
		} else {
			r.clk.Advance(0)
		}
		r.settle()
		select {
		case <-r.done:
			return
		default:
		}
	}
	if rest := target.Sub(r.clk.Now()); rest > 0 {
		r.clk.Advance(rest)
	}
}

// activity returns a snapshot of the engine's observable activity.
func (r *run) activity() (int, int, uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events), r.written.Len(), r.clk.Generation()
}

// settle waits until the engine has terminated, or has shown no observable activity for the
// settle period.
func (r *run) settle() {
	deadline := time.Now().Add(r.opts.Timeout)
	const poll = 2 * time.Millisecond
	e0, w0, g0 := r.activity()
	quietSince := time.Now()
	for time.Now().Before(deadline) {
		select {
		case <-r.done:
			// Let the final events drain to the listener.
			time.Sleep(poll)
			return
		case <-time.After(poll):
		}
		e, w, g := r.activity()
		if e != e0 || w != w0 || g != g0 {
			e0, w0, g0 = e, w, g
			quietSince = time.Now()
			continue
		}
		if time.Since(quietSince) >= r.opts.Settle {
			return
		}
	}
}

func (r *run) expectWritten(i int, want string) bool {
	deadline := time.Now().Add(r.opts.Timeout)
	terminated := false
	for {
		r.mu.Lock()
		got := r.written.String()[r.consumed:]
		r.mu.Unlock()
		if len(got) >= len(want) {
			if got[:len(want)] != want {
				r.fail("step %d: machine wrote %q, want %q", i, got, want)
				return false
			}
			r.mu.Lock()
			r.consumed += len(want)
			r.mu.Unlock()
			return true
		}
		if terminated || time.Now().After(deadline) {
			r.fail("step %d: machine wrote %q, want %q", i, got, want)
			return false
		}
		select {
		case <-r.done:
			// Allow data already written to be captured, then check a final time.
			terminated = true
			time.Sleep(r.opts.Settle)
		case <-time.After(time.Millisecond):
		}
	}
}

func (r *run) checkRun(want *cpb.Run) {
	select {
	case <-r.done:
	case <-time.After(r.opts.Timeout):
		r.fail("machine did not terminate after the last step (in state %q at virtual time %v); add steps (e.g. advance_ms or device_close)",
			r.currentState(), r.clk.Now().Sub(epoch))
		r.cancel()
		<-r.done
		return
	}
	// Wait for the final events to be delivered.
	deadline := time.Now().Add(r.opts.Timeout)
	for !r.hasEvent(chasm.EventTypeMachineEnd) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	if got, want := resultToProto(r.m.Result), want.GetResult(); got != want {
		r.fail("result = %s, want %s (message %q)", got, want, r.m.ResultMessage)
	}
	switch {
	case want.HasResultMessage():
		if got := r.m.ResultMessage; got != want.GetResultMessage() {
			r.fail("result message = %q, want %q", got, want.GetResultMessage())
		}
	case want.HasResultMessageRegex():
		re, err := regexp.Compile("^(?:" + want.GetResultMessageRegex() + ")$")
		if err != nil {
			r.fail("invalid result_message_regex: %v", err)
		} else if !re.MatchString(r.m.ResultMessage) {
			r.fail("result message = %q, want match for %q", r.m.ResultMessage, want.GetResultMessageRegex())
		}
	}
	if wantPath := want.GetStatePath(); len(wantPath) > 0 {
		if got := r.statePath(); !slices.Equal(got, wantPath) {
			r.fail("state path = %q, want %q", got, wantPath)
		}
	}
	for _, fv := range want.GetFinalVariable() {
		v, ok := r.m.Runtime.V[fv.GetName()]
		switch {
		case !ok:
			r.fail("final variable %q is not declared", fv.GetName())
		case v.Value != fv.GetValue():
			r.fail("final variable %s = %q, want %q", fv.GetName(), v.Value, fv.GetValue())
		}
	}
	if excludes := want.GetHistoryExcludes(); len(excludes) > 0 {
		hist := r.m.HistoryProto()
		text := prototext.Format(hist)
		for _, ex := range excludes {
			if strings.Contains(text, ex) {
				r.fail("history contains %q, which must not appear", ex)
			}
		}
	}
}

func (r *run) hasEvent(t chasm.EventType) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.events {
		if e.Type() == t {
			return true
		}
	}
	return false
}

// statePath returns the states entered, in order, omitting End.
func (r *run) statePath() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var path []string
	for _, e := range r.events {
		if sc, ok := e.(*chasm.EventStateChange); ok && sc.StateName != chasm.EndState {
			path = append(path, sc.StateName)
		}
	}
	return path
}

func (r *run) currentState() string {
	p := r.statePath()
	if len(p) == 0 {
		return ""
	}
	return p[len(p)-1]
}

func resultToProto(res chasm.Result) pb.Result {
	switch res {
	case chasm.ResultSuccess:
		return pb.Result_R_SUCCESS
	case chasm.ResultFailure:
		return pb.Result_R_FAILURE
	case chasm.ResultTimeout:
		return pb.Result_R_TIMEOUT
	case chasm.ResultLooping:
		return pb.Result_R_LOOPING
	case chasm.ResultCancelled:
		return pb.Result_R_CANCELLED
	default:
		return pb.Result_R_UNKNOWN
	}
}
