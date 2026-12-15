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

/**
 * Lightweight Protocol Buffer text format (textproto) parser for the Chasm
 * conformance suite (`spec/conformance/cases/*.textproto` and
 * `known_failures.txtpb`).
 *
 * Avoids external runtime dependencies while supporting the textproto syntax
 * used by `chasm.conformance.v1.Case` and `chasm.conformance.v1.KnownFailures`:
 * comments, nested messages (`field { ... }` and `field: { ... }`), repeated
 * fields, quoted strings (including adjacent concatenation and escape
 * sequences), integers, booleans, and enum identifiers.
 */

export type TextProtoValue =
  | string
  | number
  | boolean
  | TextProtoMessage
  | TextProtoValue[];

export interface TextProtoMessage {
  [key: string]: TextProtoValue;
}

/**
 * Schema hints specifying which fields are repeated in a given message type,
 * so single occurrences are still represented as arrays.
 */
export interface MessageSchema {
  repeated?: Set<string>;
  nested?: Record<string, MessageSchema>;
}

const VARIABLE_SCHEMA: MessageSchema = {};

const CASE_MSG_SCHEMA: MessageSchema = {
  repeated: new Set(['set_variable']),
  nested: {set_variable: VARIABLE_SCHEMA},
};

const STATE_SCHEMA: MessageSchema = {
  repeated: new Set(['case']),
  nested: {case: CASE_MSG_SCHEMA},
};

const PARAMETERS_SCHEMA: MessageSchema = {
  repeated: new Set(['variable']),
  nested: {variable: VARIABLE_SCHEMA},
};

const MACHINE_SCHEMA: MessageSchema = {
  repeated: new Set(['state']),
  nested: {
    parameters: PARAMETERS_SCHEMA,
    state: STATE_SCHEMA,
  },
};

const RUN_EXPECTATION_SCHEMA: MessageSchema = {
  repeated: new Set(['state_path', 'final_variable', 'history_excludes']),
  nested: {
    final_variable: VARIABLE_SCHEMA,
  },
};

const EXPECTATION_SCHEMA: MessageSchema = {
  nested: {
    rejected: {},
    run: RUN_EXPECTATION_SCHEMA,
  },
};

export const CONFORMANCE_CASE_SCHEMA: MessageSchema = {
  repeated: new Set(['spec_ref', 'tag', 'input', 'step']),
  nested: {
    machine: MACHINE_SCHEMA,
    input: VARIABLE_SCHEMA,
    env: {},
    step: {},
    expect: EXPECTATION_SCHEMA,
  },
};

export const KNOWN_FAILURES_SCHEMA: MessageSchema = {
  repeated: new Set(['failure']),
  nested: {
    failure: {},
  },
};

class Parser {
  private pos = 0;

  constructor(private readonly src: string) {}

  parseMessage(schema: MessageSchema, stopAtCloseBrace = false): TextProtoMessage {
    const obj: TextProtoMessage = {};
    if (schema.repeated) {
      for (const field of schema.repeated) {
        obj[field] = [];
      }
    }

    while (true) {
      this.skipWsAndComments();
      if (this.pos >= this.src.length) {
        if (stopAtCloseBrace) {
          throw new Error(`Unexpected EOF, expected '}'`);
        }
        break;
      }
      if (stopAtCloseBrace && this.src[this.pos] === '}') {
        this.pos++;
        break;
      }

      const name = this.readIdent();
      this.skipWsAndComments();

      let val: TextProtoValue;
      const nestedSchema = schema.nested?.[name] ?? {};

      if (this.src[this.pos] === '{') {
        this.pos++;
        val = this.parseMessage(nestedSchema, true);
      } else if (this.src[this.pos] === ':') {
        this.pos++;
        this.skipWsAndComments();
        if (this.src[this.pos] === '{') {
          this.pos++;
          val = this.parseMessage(nestedSchema, true);
        } else if (this.src[this.pos] === '[') {
          val = this.parseList(nestedSchema);
        } else {
          val = this.readScalar();
        }
      } else {
        throw new Error(
          `Expected ':' or '{' after field "${name}" at offset ${this.pos}`,
        );
      }

      // Optional trailing separator (',' or ';')
      this.skipWsAndComments();
      if (this.src[this.pos] === ',' || this.src[this.pos] === ';') {
        this.pos++;
      }

      if (schema.repeated?.has(name)) {
        const arr = obj[name] as TextProtoValue[];
        if (Array.isArray(val)) {
          arr.push(...val);
        } else {
          arr.push(val);
        }
      } else {
        obj[name] = val;
      }
    }

    return obj;
  }

  private parseList(itemSchema: MessageSchema): TextProtoValue[] {
    this.pos++; // skip '['
    const items: TextProtoValue[] = [];
    while (true) {
      this.skipWsAndComments();
      if (this.pos >= this.src.length) {
        throw new Error(`Unexpected EOF inside list`);
      }
      if (this.src[this.pos] === ']') {
        this.pos++;
        break;
      }
      if (this.src[this.pos] === '{') {
        this.pos++;
        items.push(this.parseMessage(itemSchema, true));
      } else {
        items.push(this.readScalar());
      }
      this.skipWsAndComments();
      if (this.src[this.pos] === ',') {
        this.pos++;
      }
    }
    return items;
  }

  private skipWsAndComments() {
    while (this.pos < this.src.length) {
      const ch = this.src[this.pos];
      if (ch === ' ' || ch === '\t' || ch === '\r' || ch === '\n') {
        this.pos++;
      } else if (ch === '#') {
        while (this.pos < this.src.length && this.src[this.pos] !== '\n') {
          this.pos++;
        }
      } else {
        break;
      }
    }
  }

  private readIdent(): string {
    const start = this.pos;
    while (
      this.pos < this.src.length &&
      /[A-Za-z0-9_]/.test(this.src[this.pos])
    ) {
      this.pos++;
    }
    if (this.pos === start) {
      throw new Error(
        `Expected identifier at offset ${this.pos}, got "${this.src.slice(this.pos, this.pos + 16)}"`,
      );
    }
    return this.src.slice(start, this.pos);
  }

  private readScalar(): string | number | boolean {
    const ch = this.src[this.pos];
    if (ch === '"' || ch === "'") {
      let result = this.readString();
      // Textproto allows adjacent string literals to concatenate.
      while (true) {
        const saved = this.pos;
        this.skipWsAndComments();
        if (this.src[this.pos] === '"' || this.src[this.pos] === "'") {
          result += this.readString();
        } else {
          this.pos = saved;
          break;
        }
      }
      return result;
    }

    if (ch === '-' || (ch >= '0' && ch <= '9')) {
      const start = this.pos;
      if (this.src[this.pos] === '-') this.pos++;
      while (
        this.pos < this.src.length &&
        /[0-9a-fA-FxX._+-]/.test(this.src[this.pos])
      ) {
        this.pos++;
      }
      const raw = this.src.slice(start, this.pos);
      const num = Number(raw);
      if (Number.isNaN(num)) {
        throw new Error(`Invalid number "${raw}" at offset ${start}`);
      }
      return num;
    }

    const ident = this.readIdent();
    if (ident === 'true') return true;
    if (ident === 'false') return false;
    return ident;
  }

  private readString(): string {
    const quote = this.src[this.pos++];
    let out = '';
    while (this.pos < this.src.length) {
      const ch = this.src[this.pos++];
      if (ch === quote) {
        return out;
      }
      if (ch === '\\') {
        if (this.pos >= this.src.length) {
          throw new Error('Unterminated escape sequence in string');
        }
        const esc = this.src[this.pos++];
        switch (esc) {
          case 'n':
            out += '\n';
            break;
          case 'r':
            out += '\r';
            break;
          case 't':
            out += '\t';
            break;
          case '\\':
            out += '\\';
            break;
          case '"':
            out += '"';
            break;
          case "'":
            out += "'";
            break;
          case 'a':
            out += '\x07';
            break;
          case 'b':
            out += '\b';
            break;
          case 'f':
            out += '\f';
            break;
          case 'v':
            out += '\v';
            break;
          case 'x': {
            const hex = this.src.slice(this.pos, this.pos + 2);
            this.pos += 2;
            out += String.fromCharCode(parseInt(hex, 16));
            break;
          }
          case 'u': {
            const hex = this.src.slice(this.pos, this.pos + 4);
            this.pos += 4;
            out += String.fromCharCode(parseInt(hex, 16));
            break;
          }
          default:
            if (esc >= '0' && esc <= '7') {
              let oct = esc;
              for (
                let i = 0;
                i < 2 &&
                this.pos < this.src.length &&
                this.src[this.pos] >= '0' &&
                this.src[this.pos] <= '7';
                i++
              ) {
                oct += this.src[this.pos++];
              }
              out += String.fromCharCode(parseInt(oct, 8));
            } else {
              out += esc;
            }
        }
      } else {
        out += ch;
      }
    }
    throw new Error('Unterminated string literal');
  }
}

export function parseTextProto<T>(src: string, schema: MessageSchema): T {
  const parser = new Parser(src);
  return parser.parseMessage(schema, false) as unknown as T;
}
