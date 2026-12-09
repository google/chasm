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

// Package chasmtest provides helpers for testing Chasm machines, such as a virtual clock.
package chasmtest

import (
	"context"
	"sync"
	"time"

	"github.com/google/chasm/go/chasm"
)

// FakeClock is a virtual chasm.Clock whose time only moves when Advance is called. It makes
// timing behaviour (state and global timeouts, sleeps, buffer chunk aggregation) deterministic
// and instant in tests.
//
// Timers and tickers fire during Advance, strictly in deadline order (ties in creation order).
// Channel deliveries are non-blocking with a buffer of one, as for package time. AfterFunc
// callbacks are called synchronously from Advance, in order.
//
// Engine goroutines react to fired timers asynchronously. Tests should synchronise on observable
// effects (for example history events, or WaitForWaiters) rather than assuming the engine has
// reacted as soon as Advance returns.
type FakeClock struct {
	mu      sync.Mutex
	now     time.Time
	seq     int
	waiters []*fakeWaiter
	// changed is closed and replaced whenever the set of active waiters changes.
	changed chan struct{}
	// gen counts changes: timers armed, stopped or fired.
	gen uint64
}

var _ chasm.Clock = (*FakeClock)(nil)

// NewFakeClock returns a FakeClock set to start.
func NewFakeClock(start time.Time) *FakeClock {
	return &FakeClock{now: start, changed: make(chan struct{})}
}

// fakeWaiter is a timer or ticker registered with a FakeClock.
type fakeWaiter struct {
	clock    *FakeClock
	seq      int
	deadline time.Time
	period   time.Duration // > 0 for tickers.
	ch       chan time.Time
	fn       func()
	active   bool
}

// Now implements chasm.Clock.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// NewTimer implements chasm.Clock. A timer with d <= 0 fires immediately.
func (c *FakeClock) NewTimer(d time.Duration) chasm.Timer {
	w := &fakeWaiter{clock: c, ch: make(chan time.Time, 1)}
	c.arm(w, d)
	return w
}

// AfterFunc implements chasm.Clock. If d <= 0, f is called immediately in a new goroutine.
func (c *FakeClock) AfterFunc(d time.Duration, f func()) chasm.Timer {
	w := &fakeWaiter{clock: c, fn: f}
	c.arm(w, d)
	return w
}

// NewTicker implements chasm.Clock. It panics if d <= 0, as time.NewTicker does.
func (c *FakeClock) NewTicker(d time.Duration) chasm.Ticker {
	if d <= 0 {
		panic("chasmtest: non-positive interval for NewTicker")
	}
	w := &fakeWaiter{clock: c, ch: make(chan time.Time, 1), period: d}
	c.arm(w, d)
	return fakeTicker{w}
}

// fakeTicker adapts a fakeWaiter to chasm.Ticker, whose Stop returns nothing.
type fakeTicker struct{ w *fakeWaiter }

func (t fakeTicker) C() <-chan time.Time { return t.w.ch }
func (t fakeTicker) Stop()               { t.w.Stop() }

// arm (re)schedules w to fire after d, firing immediately if d <= 0.
func (c *FakeClock) arm(w *fakeWaiter, d time.Duration) (wasActive bool) {
	c.mu.Lock()
	wasActive = w.active
	c.seq++
	w.seq = c.seq
	w.deadline = c.now.Add(d)
	if d <= 0 && w.period == 0 {
		w.active = false
		now := c.now
		c.remove(w)
		c.notifyLocked()
		c.mu.Unlock()
		w.fireImmediately(now)
		return wasActive
	}
	w.active = true
	if !wasActive {
		c.waiters = append(c.waiters, w)
	}
	c.notifyLocked()
	c.mu.Unlock()
	return wasActive
}

// fireImmediately delivers an immediate expiry. Callbacks run in a new goroutine, as the caller
// (e.g. Reset) may hold locks that the callback needs.
func (w *fakeWaiter) fireImmediately(now time.Time) {
	if w.fn != nil {
		go w.fn()
		return
	}
	select {
	case w.ch <- now:
	default:
	}
}

// remove deletes w from the active waiters. c.mu must be held.
func (c *FakeClock) remove(w *fakeWaiter) {
	for i, x := range c.waiters {
		if x == w {
			c.waiters = append(c.waiters[:i], c.waiters[i+1:]...)
			return
		}
	}
}

// notifyLocked records a change and wakes WaitFor* callers. c.mu must be held.
func (c *FakeClock) notifyLocked() {
	c.gen++
	close(c.changed)
	c.changed = make(chan struct{})
}

// Advance moves the clock forward by d, firing every timer and ticker that falls due, in
// deadline order. The clock's time is set to each deadline as it fires, so callbacks observe the
// time at which they were due.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now.Add(d)
	c.mu.Unlock()
	for {
		c.mu.Lock()
		var next *fakeWaiter
		for _, w := range c.waiters {
			if w.deadline.After(target) {
				continue
			}
			if next == nil || w.deadline.Before(next.deadline) ||
				(w.deadline.Equal(next.deadline) && w.seq < next.seq) {
				next = w
			}
		}
		if next == nil {
			c.now = target
			c.mu.Unlock()
			return
		}
		if next.deadline.After(c.now) {
			c.now = next.deadline
		}
		now := c.now
		if next.period > 0 {
			next.deadline = next.deadline.Add(next.period)
			c.gen++
		} else {
			next.active = false
			c.remove(next)
			c.notifyLocked()
		}
		c.mu.Unlock()

		// Fire outside the lock, so callbacks may use the clock.
		if next.fn != nil {
			next.fn()
		} else {
			select {
			case next.ch <- now:
			default: // Drop, as package time does for a slow receiver.
			}
		}
	}
}

// NextDeadline returns the earliest deadline of the active timers and tickers, and false if there
// are none.
func (c *FakeClock) NextDeadline() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var next time.Time
	found := false
	for _, w := range c.waiters {
		if !found || w.deadline.Before(next) {
			next, found = w.deadline, true
		}
	}
	return next, found
}

// Generation returns a counter that changes whenever a timer or ticker is armed, stopped or fires.
// Comparing generations tells whether the engine has touched the clock in the meantime.
func (c *FakeClock) Generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// Waiters returns the number of active (armed, not yet fired or stopped) timers and tickers.
func (c *FakeClock) Waiters() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

// WaitForWaiters blocks until at least n timers and tickers are active, or ctx is done. This lets
// a test wait until the engine has armed its timers (e.g. on entering a state) before advancing
// the clock.
func (c *FakeClock) WaitForWaiters(ctx context.Context, n int) error {
	return c.waitFor(ctx, func() bool { return len(c.waiters) >= n })
}

// WaitForDeadline blocks until an active timer or ticker is due at exactly t, or ctx is done.
// This lets a test wait until the engine has (re)armed a specific timer, such as a state timeout
// restarted by a case match, before advancing the clock.
func (c *FakeClock) WaitForDeadline(ctx context.Context, t time.Time) error {
	return c.waitFor(ctx, func() bool {
		for _, w := range c.waiters {
			if w.deadline.Equal(t) {
				return true
			}
		}
		return false
	})
}

// waitFor blocks until cond (evaluated with c.mu held) is true, or ctx is done.
func (c *FakeClock) waitFor(ctx context.Context, cond func() bool) error {
	for {
		c.mu.Lock()
		if cond() {
			c.mu.Unlock()
			return nil
		}
		changed := c.changed
		c.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// C implements chasm.Timer.
func (w *fakeWaiter) C() <-chan time.Time { return w.ch }

// Stop implements chasm.Timer.
func (w *fakeWaiter) Stop() bool {
	c := w.clock
	c.mu.Lock()
	defer c.mu.Unlock()
	wasActive := w.active
	if wasActive {
		w.active = false
		c.remove(w)
		c.notifyLocked()
	}
	return wasActive
}

// Reset implements chasm.Timer.
func (w *fakeWaiter) Reset(d time.Duration) bool {
	return w.clock.arm(w, d)
}
