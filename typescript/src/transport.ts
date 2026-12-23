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

// Chasm Transport Interface and Implementations

/** Chasm Transport Interface. */
export interface Transport {
  write(data: string): Promise<void>;
  onData(callback: (data: string) => void): void;
  onError(callback: (err: Error) => void): void;
  onClose(callback: () => void): void;
  close(): Promise<void>;
}

/** Scripted Mock Rule for simulating device responses. */
export interface MockRule {
  pattern: RegExp;
  response: string | string[];
  delayMs?: number | number[];
  /** If true, this rule is consumed after its first match. */
  once?: boolean;
}

/** Mock Transport for FSM engine unit testing and browser demos. */
export class MockTransport implements Transport {
  private dataCallback: ((data: string) => void) | null = null;
  private closeCallback: (() => void) | null = null;
  private errorCallback: ((err: Error) => void) | null = null;

  private writeBuffer = '';
  private rules: MockRule[] = [];

  // Callback for UI or tests to observe what the engine wrote
  onWrite?: (data: string) => void;

  constructor(rules: MockRule[] = []) {
    this.rules = [...rules];
  }

  async write(data: string): Promise<void> {
    this.writeBuffer += data;
    if (this.onWrite) {
      this.onWrite(data);
    }

    // Process scripted rules
    for (let idx = 0; idx < this.rules.length; idx++) {
      const rule = this.rules[idx];
      const match = rule.pattern.exec(this.writeBuffer);
      if (match) {
        if (rule.once) {
          this.rules.splice(idx, 1);
        }
        // Clear matched part from write buffer to avoid double triggering
        this.writeBuffer = this.writeBuffer.substring(
          match.index + match[0].length,
        );

        if (Array.isArray(rule.response)) {
          let currentDelay = 0;
          for (let i = 0; i < rule.response.length; i++) {
            const resp = rule.response[i];
            const d = Array.isArray(rule.delayMs)
              ? (rule.delayMs[i] ?? 10)
              : typeof rule.delayMs === 'number'
                ? rule.delayMs
                : 10;
            currentDelay += d;
            setTimeout(() => {
              this.simulateInbound(resp);
            }, currentDelay);
          }
        } else {
          const delay = typeof rule.delayMs === 'number' ? rule.delayMs : 10;
          setTimeout(() => {
            this.simulateInbound(rule.response as string);
          }, delay);
        }
        break;
      }
    }
  }

  onData(callback: (data: string) => void): void {
    this.dataCallback = callback;
  }

  onError(callback: (err: Error) => void): void {
    this.errorCallback = callback;
  }

  onClose(callback: () => void): void {
    this.closeCallback = callback;
  }

  async close(): Promise<void> {
    if (this.closeCallback) {
      this.closeCallback();
    }
  }

  /**
   * Simulates data arriving from the device (sent to the FSM engine).
   */
  simulateInbound(data: string): void {
    if (this.dataCallback) {
      this.dataCallback(data);
    }
  }

  /**
   * Simulates an error on the transport.
   */
  simulateError(msg: string): void {
    if (this.errorCallback) {
      this.errorCallback(new Error(msg));
    }
  }
}

/** Predefined Mock scripts for simulating device responses. */
export const MockScripts = {
  ciscoSuccess: [
    {pattern: /^(?:\r\n|\r|\n)$/, response: 'Username: ', delayMs: 100},
    {pattern: /admin(?:\r\n|\r|\n)$/, response: 'Password: ', delayMs: 100},
    {
      pattern: /cisco(?:\r\n|\r|\n)$/,
      response: '\r\nRouter# ',
      delayMs: 100,
    },
    {
      pattern: /terminal length 0(?:\r\n|\r|\n)$/,
      response: '\r\nRouter# ',
      delayMs: 100,
    },
    {
      pattern: /show version(?:\r\n|\r|\n)$/,
      response:
        'Cisco IOS Software, C2960 Software, Version 15.2(7)E8, RELEASE SOFTWARE (fc3)\r\nRouter# ',
      delayMs: 150,
    },
    {
      pattern: /show interface lo0(?:\r\n|\r|\n)$/,
      response:
        'Loopback0 is up, line protocol is up\r\n  Internet address is 10.0.0.1/32\r\nRouter# ',
      delayMs: 150,
    },
    {
      pattern: /ping \S+(?:\r\n|\r|\n)$/,
      response:
        'Sending 5, 100-byte ICMP Echos to 10.0.0.1, timeout is 2 seconds:\r\n!!!!!\r\nSuccess rate is 100 percent (5/5), round-trip min/avg/max = 1/1/1 ms\r\nRouter# ',
      delayMs: 200,
    },
    {
      pattern: /exit(?:\r\n|\r|\n)$/,
      response: '\r\nRouter con0 is now available\r\n\r\nPress RETURN to get started.\r\n',
      delayMs: 100,
    },
  ] as MockRule[],

  ciscoAuthFail: [
    {pattern: /^(?:\r\n|\r|\n)$/, response: 'Username: ', delayMs: 100},
    {pattern: /admin(?:\r\n|\r|\n)$/, response: 'Password: ', delayMs: 100},
    {
      pattern: /cisco(?:\r\n|\r|\n)$/,
      response: ['\r\nAuthentication failed\r\n', 'Username: '],
      delayMs: [150, 250],
    },
  ] as MockRule[],
};

/** Minimal SerialPort interface for Web Serial API typings. */
export interface SerialPort {
  open(options: {baudRate: number}): Promise<void>;
  close(): Promise<void>;
  readable: ReadableStream<Uint8Array> | null;
  writable: WritableStream<Uint8Array> | null;
}

/** WebSerial Transport implementation utilizing standard browser Serial API. */
export class WebSerialTransport implements Transport {
  private port: SerialPort | null = null;
  private reader: ReadableStreamDefaultReader<Uint8Array> | null = null;
  private writer: WritableStreamDefaultWriter<Uint8Array> | null = null;

  private dataCallback: ((data: string) => void) | null = null;
  private errorCallback: ((err: Error) => void) | null = null;
  private closeCallback: (() => void) | null = null;

  private keepReading = true;
  private textDecoder = new TextDecoder();
  private encoder = new TextEncoder();

  constructor(port: SerialPort) {
    this.port = port;
  }

  async open(baudRate: number): Promise<void> {
    if (!this.port) throw new Error('No serial port selected.');
    await this.port.open({baudRate});

    // Setup writer
    if (this.port.writable) {
      this.writer = this.port.writable.getWriter();
    }

    // Start read loop
    this.startReadLoop();
  }

  private async startReadLoop() {
    if (!this.port || !this.port.readable) return;

    const readable = this.port.readable;
    const reader = readable.getReader();
    this.reader = reader;

    try {
      while (this.keepReading) {
        const {value, done} = await reader.read();
        if (done) {
          break;
        }
        if (value) {
          const text = this.textDecoder.decode(value);
          if (this.dataCallback) {
            this.dataCallback(text);
          }
        }
      }
    } catch (err: unknown) {
      if (this.errorCallback) {
        this.errorCallback(err instanceof Error ? err : new Error(String(err)));
      }
    } finally {
      reader.releaseLock();
      if (this.closeCallback) {
        this.closeCallback();
      }
    }
  }

  async write(data: string): Promise<void> {
    if (!this.writer) throw new Error('Port is not writable.');
    const bytes = this.encoder.encode(data);
    await this.writer.write(bytes);
  }

  onData(callback: (data: string) => void): void {
    this.dataCallback = callback;
  }

  onError(callback: (err: Error) => void): void {
    this.errorCallback = callback;
  }

  onClose(callback: () => void): void {
    this.closeCallback = callback;
  }

  async close(): Promise<void> {
    this.keepReading = false;
    if (this.reader) {
      await this.reader.cancel();
    }
    if (this.writer) {
      this.writer.releaseLock();
    }
    if (this.port) {
      await this.port.close();
    }
  }
}
