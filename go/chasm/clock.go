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

import "time"

// Clock is the source of time used by a Machine and a Buffer: timestamps, the state and global
// timeouts, pre and post sleeps, and buffer chunk aggregation.
//
// By default the real clock (package time) is used. Tests, and conformance runners, can supply a
// virtual clock (see package chasmtest) to make timing behaviour deterministic and instant. A
// Machine and the Buffer it runs against should use the same Clock.
type Clock interface {
	// Now returns the current time.
	Now() time.Time
	// NewTimer creates a Timer that sends the current time on its channel after at least
	// duration d.
	NewTimer(d time.Duration) Timer
	// AfterFunc waits for duration d to elapse and then calls f. The returned Timer can be used
	// to cancel or reset the call; its channel is nil.
	AfterFunc(d time.Duration, f func()) Timer
	// NewTicker returns a Ticker that sends the current time on its channel every period d.
	NewTicker(d time.Duration) Ticker
}

// Timer is a single event timer, as created by a Clock. It mirrors *time.Timer.
type Timer interface {
	// C returns the channel on which the time is delivered (nil for AfterFunc timers).
	C() <-chan time.Time
	// Stop prevents the Timer from firing. It reports whether the call stopped the timer.
	Stop() bool
	// Reset changes the timer to expire after duration d. It reports whether the timer had been
	// active.
	Reset(d time.Duration) bool
}

// Ticker delivers ticks at intervals, as created by a Clock. It mirrors *time.Ticker.
type Ticker interface {
	// C returns the channel on which the ticks are delivered.
	C() <-chan time.Time
	// Stop turns off the ticker.
	Stop()
}

// RealClock is the Clock backed by package time. It is used when no Clock is configured.
type RealClock struct{}

// Now implements Clock.
func (RealClock) Now() time.Time { return time.Now() }

// NewTimer implements Clock.
func (RealClock) NewTimer(d time.Duration) Timer { return realTimer{time.NewTimer(d)} }

// AfterFunc implements Clock.
func (RealClock) AfterFunc(d time.Duration, f func()) Timer { return realTimer{time.AfterFunc(d, f)} }

// NewTicker implements Clock.
func (RealClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time        { return r.t.C }
func (r realTimer) Stop() bool                 { return r.t.Stop() }
func (r realTimer) Reset(d time.Duration) bool { return r.t.Reset(d) }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

// clockOrReal returns c, or the real clock if c is nil.
func clockOrReal(c Clock) Clock {
	if c == nil {
		return RealClock{}
	}
	return c
}

// sleep waits for duration d on clock c, or until done is closed. It reports whether the full
// duration elapsed (false if done was closed first).
func sleep(c Clock, d time.Duration, done <-chan struct{}) bool {
	t := c.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C():
		return true
	case <-done:
		return false
	}
}
