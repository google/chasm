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

// Chasm Input Buffer Implementation

/**
 * Sliding window text buffer for accumulating and matching inbound stream chunks.
 */
export class Buffer {
  private data = '';

  /**
   * Appends new string data to the buffer.
   */
  append(chunk: string): void {
    this.data += chunk;
  }

  /**
   * Returns the current accumulated buffer content.
   */
  peek(): string {
    return this.data;
  }

  /**
   * Flushes (discards) the oldest n characters from the buffer.
   * If n is -1, the entire buffer is cleared.
   */
  flush(n: number): void {
    if (n === -1 || n >= this.data.length) {
      this.data = '';
    } else if (n > 0) {
      this.data = this.data.substring(n);
    }
  }

  /**
   * Clears the entire buffer.
   */
  clear(): void {
    this.flush(-1);
  }

  /**
   * Returns the current length of the buffer.
   */
  get length(): number {
    return this.data.length;
  }
}
