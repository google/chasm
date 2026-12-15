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

/** Opaque handle returned by Clock.setTimeout, passed to Clock.clearTimeout. */
export type TimerHandle = unknown;

/**
 * Clock abstraction for time and timers, enabling deterministic virtual time
 * in unit and conformance tests.
 */
export interface Clock {
  now(): number;
  setTimeout(callback: () => void, ms: number): TimerHandle;
  clearTimeout(handle: TimerHandle): void;
}

/** Default Clock backed by the runtime's wall clock and global setTimeout. */
export class SystemClock implements Clock {
  now(): number {
    return Date.now();
  }

  setTimeout(callback: () => void, ms: number): TimerHandle {
    return globalThis.setTimeout(callback, ms);
  }

  clearTimeout(handle: TimerHandle): void {
    globalThis.clearTimeout(handle as ReturnType<typeof setTimeout>);
  }
}

interface ScheduledTimer {
  id: number;
  deadline: number;
  callback: () => void;
  cancelled: boolean;
}

/**
 * Deterministic virtual clock for tests. Timers fire in deadline order (and
 * registration order on ties) only when `advance` is called.
 */
export class FakeClock implements Clock {
  private currentTime: number;
  private nextId = 1;
  private timers: ScheduledTimer[] = [];

  constructor(initialTimeMs = 1_767_225_600_000) {
    this.currentTime = initialTimeMs;
  }

  now(): number {
    return this.currentTime;
  }

  setTimeout(callback: () => void, ms: number): TimerHandle {
    const id = this.nextId++;
    const delay = Math.max(0, ms);
    const timer: ScheduledTimer = {
      id,
      deadline: this.currentTime + delay,
      callback,
      cancelled: false,
    };
    this.timers.push(timer);
    return id;
  }

  clearTimeout(handle: TimerHandle): void {
    const id = handle as number;
    const timer = this.timers.find((t) => t.id === id);
    if (timer) {
      timer.cancelled = true;
    }
  }

  /**
   * Advances virtual time by `ms` milliseconds, firing due timers in deadline
   * order and flushing microtasks after each timer so async engine steps settle
   * deterministically.
   */
  async advance(ms: number): Promise<void> {
    const target = this.currentTime + ms;

    while (true) {
      await flushMicrotasks();

      // Prune cancelled timers and find the earliest due timer.
      this.timers = this.timers.filter((t) => !t.cancelled);
      let earliest: ScheduledTimer | null = null;
      for (const t of this.timers) {
        if (t.deadline <= target) {
          if (
            !earliest ||
            t.deadline < earliest.deadline ||
            (t.deadline === earliest.deadline && t.id < earliest.id)
          ) {
            earliest = t;
          }
        }
      }

      if (!earliest) {
        break;
      }

      this.currentTime = earliest.deadline;
      earliest.cancelled = true;
      earliest.callback();
    }

    this.currentTime = target;
    await flushMicrotasks();
  }
}

/** Yields enough microtask turns for Promise chains to settle. */
export async function flushMicrotasks(turns = 16): Promise<void> {
  for (let i = 0; i < turns; i++) {
    await Promise.resolve();
  }
}
