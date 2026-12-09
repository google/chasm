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

package chasm_test

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/chasm/go/chasm"
	"github.com/google/chasm/go/chasm/chasmtest"
)

// These tests run machines against a virtual clock, so timing semantics are asserted exactly (to
// the virtual millisecond) and without real-time sleeps.

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// realTimeout bounds real-time waits for the engine to react. It is only reached on failure.
const realTimeout = 5 * time.Second

// harness runs a machine against a scripted device and a FakeClock.
type harness struct {
	t      *testing.T
	ctx    context.Context
	clk    *chasmtest.FakeClock
	m      *chasm.Machine
	device io.Writer // Writes are data sent by the device to the machine.
	done   chan struct{}
	events chan chasm.Event

	mu      sync.Mutex
	written strings.Builder // Data written by the machine to the device.
}

func startMachine(t *testing.T, m *chasm.Machine) *harness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*realTimeout)
	t.Cleanup(cancel)

	clk := chasmtest.NewFakeClock(epoch)
	m.Clock = clk
	if err := m.Build(); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}

	devR, devW := io.Pipe()
	outR, outW := io.Pipe()
	t.Cleanup(func() { devR.Close(); outR.Close() })

	h := &harness{
		t: t, ctx: ctx, clk: clk, m: m, device: devW,
		done:   make(chan struct{}),
		events: make(chan chasm.Event, 100),
	}

	// Capture data written by the machine.
	go func() {
		b := make([]byte, 256)
		for {
			n, err := outR.Read(b)
			h.mu.Lock()
			h.written.Write(b[:n])
			h.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()

	// Drain history events (delivery to listeners is synchronous).
	listener := m.History.GetEventListener()
	go func() {
		for e := range listener {
			h.events <- e
		}
	}()

	// BufferSize == ChunkSize makes the buffer commit received data immediately, rather than on a
	// ChunkInterval tick, so data delivery does not depend on advancing the clock.
	buf := &chasm.Buffer{In: devR, Out: outW, Clock: clk, ChunkSize: 64, BufferSize: 64}
	buf.Start(ctx)
	buf.Next()

	go func() {
		defer close(h.done)
		if err := m.Start(ctx, buf); err != nil {
			t.Errorf("Start() failed: %v", err)
		}
	}()
	return h
}

// at returns the virtual time d after the epoch.
func at(d time.Duration) time.Time { return epoch.Add(d) }

// send writes data from the device to the machine.
func (h *harness) send(data string) {
	h.t.Helper()
	if _, err := io.WriteString(h.device, data); err != nil {
		h.t.Fatalf("device write failed: %v", err)
	}
}

// waitForDeadline waits until the engine has armed a timer due at t.
func (h *harness) waitForDeadline(t time.Time) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(h.ctx, realTimeout)
	defer cancel()
	if err := h.clk.WaitForDeadline(ctx, t); err != nil {
		h.t.Fatalf("no timer armed for %v: %v", t.Sub(epoch), err)
	}
}

// waitForCaseMatch waits for the next case match event.
func (h *harness) waitForCaseMatch() {
	h.t.Helper()
	deadline := time.After(realTimeout)
	for {
		select {
		case e := <-h.events:
			if e.Type() == chasm.EventTypeCaseMatch {
				return
			}
		case <-deadline:
			h.t.Fatal("timed out waiting for a case match")
		}
	}
}

// assertRunning checks that the machine has not terminated. As the engine reacts to the clock
// asynchronously, this allows it a short real-time window in which to (wrongly) terminate.
func (h *harness) assertRunning() {
	h.t.Helper()
	select {
	case <-h.done:
		h.t.Fatalf("machine terminated early at %v: %s (%s)", h.clk.Now().Sub(epoch), h.m.Result, h.m.ResultMessage)
	case <-time.After(50 * time.Millisecond):
	}
}

// waitDone waits for the machine to terminate and checks its result, message and virtual end
// time.
func (h *harness) waitDone(wantResult chasm.Result, wantMsg string, wantEnd time.Time) {
	h.t.Helper()
	select {
	case <-h.done:
	case <-time.After(realTimeout):
		h.t.Fatalf("machine did not terminate (virtual time %v)", h.clk.Now().Sub(epoch))
	}
	if h.m.Result != wantResult {
		h.t.Errorf("Result = %s, want %s", h.m.Result, wantResult)
	}
	if h.m.ResultMessage != wantMsg {
		h.t.Errorf("ResultMessage = %q, want %q", h.m.ResultMessage, wantMsg)
	}
	if got := h.m.History.EndTime; !got.Equal(wantEnd) {
		h.t.Errorf("History.EndTime = %v, want %v", got.Sub(epoch), wantEnd.Sub(epoch))
	}
}

func (h *harness) writtenData() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.written.String()
}

func oneState(timeout time.Duration, cases ...*chasm.Case) []*chasm.State {
	return []*chasm.State{{Name: "Start", Timeout: timeout, Cases: cases}}
}

func TestFakeClockStateTimeoutFiresAtDeadline(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "state-timeout",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: time.Second},
		States:     oneState(300*time.Millisecond, &chasm.Case{Regexp: "never_matches", Goto: chasm.EndState}),
	})
	h.waitForDeadline(at(300 * time.Millisecond))

	h.clk.Advance(299 * time.Millisecond)
	h.assertRunning()
	h.clk.Advance(time.Millisecond)
	h.waitDone(chasm.ResultTimeout, "Timeout in state 'Start': state timeout expired (300ms)", at(300*time.Millisecond))
}

func TestFakeClockUnmatchedInputDoesNotRestartStateTimeout(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "unmatched-input",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: time.Second},
		States:     oneState(300*time.Millisecond, &chasm.Case{Regexp: "never_matches", Goto: chasm.EndState}),
	})
	h.waitForDeadline(at(300 * time.Millisecond))

	for range 3 {
		h.send("noise\n")
		h.clk.Advance(100 * time.Millisecond)
	}
	h.waitDone(chasm.ResultTimeout, "Timeout in state 'Start': state timeout expired (300ms)", at(300*time.Millisecond))
}

func TestFakeClockMatchRestartsStateTimeout(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "match-restarts",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: time.Second},
		States: oneState(300*time.Millisecond,
			&chasm.Case{Regexp: "ping"}, // No goto: stays in the state.
			&chasm.Case{Regexp: "never_matches", Goto: chasm.EndState},
		),
	})
	h.waitForDeadline(at(300 * time.Millisecond))

	h.clk.Advance(100 * time.Millisecond)
	h.send("ping\n")
	h.waitForCaseMatch()
	h.waitForDeadline(at(400 * time.Millisecond)) // Restarted at 100ms.

	h.clk.Advance(299 * time.Millisecond)
	h.assertRunning()
	h.clk.Advance(time.Millisecond)
	h.waitDone(chasm.ResultTimeout, "Timeout in state 'Start': state timeout expired (300ms)", at(400*time.Millisecond))
}

func TestFakeClockSetTimeoutAppliesOnMatch(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "set-timeout",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: 10 * time.Second},
		States: oneState(300*time.Millisecond,
			&chasm.Case{Regexp: "slow", SetTimeout: 2 * time.Second},
			&chasm.Case{Regexp: "never_matches", Goto: chasm.EndState},
		),
	})
	h.waitForDeadline(at(300 * time.Millisecond))

	h.send("slow\n")
	h.waitForCaseMatch()
	h.waitForDeadline(at(2 * time.Second))

	h.clk.Advance(1999 * time.Millisecond)
	h.assertRunning()
	h.clk.Advance(time.Millisecond)
	h.waitDone(chasm.ResultTimeout, "Timeout in state 'Start': state timeout expired (2s)", at(2*time.Second))
}

func TestFakeClockGlobalTimeoutDespiteMatches(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "global-timeout",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: time.Second},
		States: oneState(500*time.Millisecond,
			&chasm.Case{Regexp: "tick"}, // Each match restarts the 500ms state timeout.
			&chasm.Case{Regexp: "never_matches", Goto: chasm.EndState},
		),
	})
	h.waitForDeadline(at(500 * time.Millisecond))

	for i := 1; i <= 2; i++ {
		h.clk.Advance(400 * time.Millisecond)
		h.send("tick\n")
		h.waitForCaseMatch()
		h.waitForDeadline(at(time.Duration(i)*400*time.Millisecond + 500*time.Millisecond))
	}
	// Virtual time is 800ms; the state timeout is due at 1300ms, the global timeout at 1s.
	h.clk.Advance(199 * time.Millisecond)
	h.assertRunning()
	h.clk.Advance(time.Millisecond)
	h.waitDone(chasm.ResultTimeout, "In state 'Start': Global Timeout expired after 1s", at(time.Second))
}

func TestFakeClockPreSleepDelaysSendFirstAndTimeout(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "pre-sleep",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: 10 * time.Second},
		States: []*chasm.State{{
			Name:        "Start",
			PreSleep:    500 * time.Millisecond,
			SendInitial: "hello\n",
			Timeout:     time.Second,
			Cases:       []*chasm.Case{{Regexp: "never_matches", Goto: chasm.EndState}},
		}},
	})
	h.waitForDeadline(at(500 * time.Millisecond)) // The pre-sleep.

	h.clk.Advance(499 * time.Millisecond)
	h.assertRunning()
	if got := h.writtenData(); got != "" {
		t.Fatalf("machine wrote %q during its pre-sleep, want nothing", got)
	}
	h.clk.Advance(time.Millisecond)

	// The state timeout starts after the pre-sleep, so is due at 1.5s.
	h.waitForDeadline(at(1500 * time.Millisecond))
	waitFor(t, func() bool { return h.writtenData() == "hello\n" }, "send_first after the pre-sleep")

	h.clk.Advance(time.Second)
	h.waitDone(chasm.ResultTimeout, "Timeout in state 'Start': state timeout expired (1s)", at(1500*time.Millisecond))
}

func TestFakeClockEOFDetectedWithoutTimeout(t *testing.T) {
	h := startMachine(t, &chasm.Machine{
		Name:       "eof",
		Parameters: chasm.Parameters{DefaultTimeout: 100 * time.Millisecond, GlobalTimeout: time.Second},
		// Only data (regexp) cases, so EOF must be noticed via the buffer.
		States: oneState(500*time.Millisecond, &chasm.Case{Regexp: "never_matches", Goto: chasm.EndState}),
	})
	h.waitForDeadline(at(500 * time.Millisecond))

	h.send("partial output\n")
	h.device.(io.Closer).Close()
	// No clock advance: EOF must end the machine at virtual time zero, not on a timeout.
	h.waitDone(chasm.ResultFailure, "EOF received in state 'Start'", epoch)
}

// waitFor polls cond until it is true, failing the test after realTimeout.
func waitFor(t *testing.T, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(realTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}
