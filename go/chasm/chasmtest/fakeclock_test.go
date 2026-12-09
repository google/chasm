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

package chasmtest

import (
	"context"
	"slices"
	"testing"
	"time"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// fired reports whether a value is waiting on ch, without blocking.
func fired(ch <-chan time.Time) (time.Time, bool) {
	select {
	case t := <-ch:
		return t, true
	default:
		return time.Time{}, false
	}
}

func TestTimerFiresExactlyAtDeadline(t *testing.T) {
	c := NewFakeClock(epoch)
	tm := c.NewTimer(300 * time.Millisecond)

	c.Advance(299 * time.Millisecond)
	if _, ok := fired(tm.C()); ok {
		t.Fatal("timer fired before its deadline")
	}
	c.Advance(time.Millisecond)
	got, ok := fired(tm.C())
	if !ok {
		t.Fatal("timer did not fire at its deadline")
	}
	if want := epoch.Add(300 * time.Millisecond); !got.Equal(want) {
		t.Errorf("timer delivered %v, want %v", got, want)
	}
	if got, want := c.Now(), epoch.Add(300*time.Millisecond); !got.Equal(want) {
		t.Errorf("Now() = %v, want %v", got, want)
	}
	if n := c.Waiters(); n != 0 {
		t.Errorf("Waiters() = %d after firing, want 0", n)
	}
}

func TestZeroDurationTimerFiresImmediately(t *testing.T) {
	c := NewFakeClock(epoch)
	if _, ok := fired(c.NewTimer(0).C()); !ok {
		t.Error("NewTimer(0) did not fire immediately")
	}
	if n := c.Waiters(); n != 0 {
		t.Errorf("Waiters() = %d, want 0", n)
	}
}

func TestStopAndReset(t *testing.T) {
	c := NewFakeClock(epoch)
	tm := c.NewTimer(100 * time.Millisecond)
	if !tm.Stop() {
		t.Error("Stop() on an active timer = false, want true")
	}
	if tm.Stop() {
		t.Error("Stop() on a stopped timer = true, want false")
	}
	c.Advance(time.Second)
	if _, ok := fired(tm.C()); ok {
		t.Fatal("stopped timer fired")
	}

	// Reset re-arms relative to the current time.
	if tm.Reset(100 * time.Millisecond) {
		t.Error("Reset() on a stopped timer = true, want false")
	}
	c.Advance(50 * time.Millisecond)
	if !tm.Reset(100 * time.Millisecond) {
		t.Error("Reset() on an active timer = false, want true")
	}
	c.Advance(99 * time.Millisecond)
	if _, ok := fired(tm.C()); ok {
		t.Fatal("reset timer fired before its new deadline")
	}
	c.Advance(time.Millisecond)
	if _, ok := fired(tm.C()); !ok {
		t.Fatal("reset timer did not fire at its new deadline")
	}
}

func TestFiringOrder(t *testing.T) {
	c := NewFakeClock(epoch)
	var order []string
	c.AfterFunc(30*time.Millisecond, func() { order = append(order, "c") })
	c.AfterFunc(10*time.Millisecond, func() { order = append(order, "a") })
	c.AfterFunc(20*time.Millisecond, func() { order = append(order, "b1") })
	c.AfterFunc(20*time.Millisecond, func() { order = append(order, "b2") }) // Tie: creation order.

	c.Advance(time.Second)
	if want := []string{"a", "b1", "b2", "c"}; !slices.Equal(order, want) {
		t.Errorf("firing order = %v, want %v", order, want)
	}
}

func TestAfterFuncObservesDueTime(t *testing.T) {
	c := NewFakeClock(epoch)
	var at time.Time
	c.AfterFunc(250*time.Millisecond, func() { at = c.Now() })
	c.Advance(time.Second)
	if want := epoch.Add(250 * time.Millisecond); !at.Equal(want) {
		t.Errorf("callback observed Now() = %v, want %v", at, want)
	}
}

func TestAfterFuncCanRearmItself(t *testing.T) {
	c := NewFakeClock(epoch)
	count := 0
	var tm interface{ Reset(time.Duration) bool }
	tm = c.AfterFunc(100*time.Millisecond, func() {
		count++
		if count < 3 {
			tm.Reset(100 * time.Millisecond)
		}
	})
	c.Advance(time.Second)
	if count != 3 {
		t.Errorf("callback ran %d times, want 3", count)
	}
}

func TestTicker(t *testing.T) {
	c := NewFakeClock(epoch)
	tk := c.NewTicker(100 * time.Millisecond)
	defer tk.Stop()

	c.Advance(100 * time.Millisecond)
	if got, ok := fired(tk.C()); !ok || !got.Equal(epoch.Add(100*time.Millisecond)) {
		t.Fatalf("first tick = %v, %v; want %v, true", got, ok, epoch.Add(100*time.Millisecond))
	}
	// A slow receiver misses ticks (buffer of one), as with package time.
	c.Advance(300 * time.Millisecond)
	if got, ok := fired(tk.C()); !ok || !got.Equal(epoch.Add(200*time.Millisecond)) {
		t.Fatalf("buffered tick = %v, %v; want %v, true", got, ok, epoch.Add(200*time.Millisecond))
	}
	if _, ok := fired(tk.C()); ok {
		t.Fatal("more than one tick buffered")
	}

	tk.Stop()
	c.Advance(time.Second)
	if _, ok := fired(tk.C()); ok {
		t.Fatal("stopped ticker ticked")
	}
}

func TestWaitForWaiters(t *testing.T) {
	c := NewFakeClock(epoch)
	done := make(chan error)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- c.WaitForWaiters(ctx, 2)
	}()

	c.NewTimer(time.Second)
	c.AfterFunc(time.Second, func() {})
	if err := <-done; err != nil {
		t.Fatalf("WaitForWaiters() = %v, want nil", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := c.WaitForWaiters(ctx, 3); err == nil {
		t.Error("WaitForWaiters(3) with 2 waiters = nil, want a context error")
	}
}

func TestNextDeadlineAndGeneration(t *testing.T) {
	c := NewFakeClock(epoch)
	if _, ok := c.NextDeadline(); ok {
		t.Error("NextDeadline() with no waiters reported a deadline")
	}
	g0 := c.Generation()
	tk := c.NewTicker(300 * time.Millisecond)
	tm := c.NewTimer(100 * time.Millisecond)
	if got, ok := c.NextDeadline(); !ok || !got.Equal(epoch.Add(100*time.Millisecond)) {
		t.Errorf("NextDeadline() = %v, %v; want %v, true", got, ok, epoch.Add(100*time.Millisecond))
	}
	g1 := c.Generation()
	if g1 == g0 {
		t.Error("Generation() unchanged after arming timers")
	}
	tm.Stop()
	if c.Generation() == g1 {
		t.Error("Generation() unchanged after stopping a timer")
	}
	g2 := c.Generation()
	c.Advance(300 * time.Millisecond) // The ticker fires (and remains armed).
	if c.Generation() == g2 {
		t.Error("Generation() unchanged after a ticker fired")
	}
	if got, ok := c.NextDeadline(); !ok || !got.Equal(epoch.Add(600*time.Millisecond)) {
		t.Errorf("NextDeadline() = %v, %v; want %v, true", got, ok, epoch.Add(600*time.Millisecond))
	}
	tk.Stop()
}
