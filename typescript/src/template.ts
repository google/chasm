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
 * Zero-dependency Mustache template renderer implementing Chasm spec section 5.
 *
 * Semantics match the Go and Python reference engines:
 * - `{{x}}` escapes HTML as Go's `text/template.HTMLEscapeString` does.
 * - `{{{x}}}` and `{{&x}}` insert the value verbatim without HTML escaping.
 * - `{{#x}}...{{/x}}` supports truthy sections, arrays, objects, and lambdas.
 * - `{{^x}}...{{/x}}` supports inverted sections.
 * - `{{! ... }}` comments are stripped.
 * - Partials (`{{>name}}`) are rejected so templates never read external files.
 */

export class TemplateError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'TemplateError';
  }
}

type Token =
  | {type: 'text'; value: string}
  | {type: 'var'; name: string; escaped: boolean}
  | {type: 'section'; name: string; inverted: boolean; rawBody: string; children: Token[]};

/** Escapes text identically to Go's `text/template.HTMLEscapeString`. */
export function goHtmlEscape(text: string): string {
  return text.replace(/[&'<>"\0]/g, (ch) => {
    switch (ch) {
      case '&':
        return '&amp;';
      case "'":
        return '&#39;';
      case '<':
        return '&lt;';
      case '>':
        return '&gt;';
      case '"':
        return '&#34;';
      case '\0':
        return '\ufffd';
      default:
        return ch;
    }
  });
}

interface RawTag {
  kind: 'text' | 'var' | 'unescaped' | 'open' | 'inverted' | 'close' | 'comment';
  value: string;
  start: number;
  end: number;
}

function tokenize(source: string): RawTag[] {
  const tags: RawTag[] = [];
  let pos = 0;

  while (pos < source.length) {
    const openIdx = source.indexOf('{{', pos);
    if (openIdx === -1) {
      tags.push({type: 'text', kind: 'text', value: source.slice(pos), start: pos, end: source.length} as RawTag);
      break;
    }
    if (openIdx > pos) {
      tags.push({kind: 'text', value: source.slice(pos, openIdx), start: pos, end: openIdx});
    }

    // Triple-mustache: {{{ tag }}}
    if (source.startsWith('{{{', openIdx)) {
      const closeIdx = source.indexOf('}}}', openIdx + 3);
      if (closeIdx === -1) {
        throw new TemplateError(`Unclosed triple-mustache tag at offset ${openIdx}`);
      }
      const name = source.slice(openIdx + 3, closeIdx).trim();
      tags.push({kind: 'unescaped', value: name, start: openIdx, end: closeIdx + 3});
      pos = closeIdx + 3;
      continue;
    }

    const closeIdx = source.indexOf('}}', openIdx + 2);
    if (closeIdx === -1) {
      throw new TemplateError(`Unclosed mustache tag at offset ${openIdx}`);
    }

    const inner = source.slice(openIdx + 2, closeIdx);
    const trimmed = inner.trim();
    if (!trimmed) {
      throw new TemplateError(`Empty mustache tag at offset ${openIdx}`);
    }

    const sigil = trimmed[0];
    if (sigil === '>') {
      throw new TemplateError(`Partials are not supported: {{${inner}}}`);
    } else if (sigil === '!') {
      tags.push({kind: 'comment', value: trimmed.slice(1), start: openIdx, end: closeIdx + 2});
    } else if (sigil === '&') {
      tags.push({kind: 'unescaped', value: trimmed.slice(1).trim(), start: openIdx, end: closeIdx + 2});
    } else if (sigil === '#') {
      tags.push({kind: 'open', value: trimmed.slice(1).trim(), start: openIdx, end: closeIdx + 2});
    } else if (sigil === '^') {
      tags.push({kind: 'inverted', value: trimmed.slice(1).trim(), start: openIdx, end: closeIdx + 2});
    } else if (sigil === '/') {
      tags.push({kind: 'close', value: trimmed.slice(1).trim(), start: openIdx, end: closeIdx + 2});
    } else {
      tags.push({kind: 'var', value: trimmed, start: openIdx, end: closeIdx + 2});
    }

    pos = closeIdx + 2;
  }

  return tags;
}

function parseTokens(source: string): Token[] {
  const rawTags = tokenize(source);
  const root: Token[] = [];
  const stack: Array<{
    name: string;
    inverted: boolean;
    bodyStart: number;
    children: Token[];
  }> = [];

  const currentList = (): Token[] =>
    stack.length > 0 ? stack[stack.length - 1].children : root;

  for (const tag of rawTags) {
    switch (tag.kind) {
      case 'text':
        currentList().push({type: 'text', value: tag.value});
        break;
      case 'comment':
        break;
      case 'var':
        currentList().push({type: 'var', name: tag.value, escaped: true});
        break;
      case 'unescaped':
        currentList().push({type: 'var', name: tag.value, escaped: false});
        break;
      case 'open':
      case 'inverted':
        stack.push({
          name: tag.value,
          inverted: tag.kind === 'inverted',
          bodyStart: tag.end,
          children: [],
        });
        break;
      case 'close': {
        const frame = stack.pop();
        if (!frame) {
          throw new TemplateError(`Unexpected closing tag {{/${tag.value}}}`);
        }
        if (frame.name !== tag.value) {
          throw new TemplateError(
            `Mismatched closing tag {{/${tag.value}}}, expected {{/${frame.name}}}`,
          );
        }
        const rawBody = source.slice(frame.bodyStart, tag.start);
        currentList().push({
          type: 'section',
          name: frame.name,
          inverted: frame.inverted,
          rawBody,
          children: frame.children,
        });
        break;
      }
    }
  }

  if (stack.length > 0) {
    const unclosed = stack[stack.length - 1];
    throw new TemplateError(`Unclosed section {{#${unclosed.name}}}`);
  }

  return root;
}

function lookup(stack: unknown[], name: string): unknown {
  if (name === '.') {
    return stack[stack.length - 1];
  }
  const cleanName = name.startsWith('.') ? name.slice(1) : name;
  const parts = cleanName.split('.');

  for (let i = stack.length - 1; i >= 0; i--) {
    let cur: unknown = stack[i];
    if (cur === null || cur === undefined || typeof cur !== 'object') {
      continue;
    }
    let found = true;
    for (const part of parts) {
      if (
        cur !== null &&
        cur !== undefined &&
        typeof cur === 'object' &&
        Object.prototype.hasOwnProperty.call(cur, part)
      ) {
        cur = (cur as Record<string, unknown>)[part];
      } else {
        found = false;
        break;
      }
    }
    if (found) {
      return cur;
    }
  }
  return undefined;
}

function isFalsy(val: unknown): boolean {
  if (val === undefined || val === null || val === false || val === '') {
    return true;
  }
  if (Array.isArray(val) && val.length === 0) {
    return true;
  }
  return false;
}

function renderTokens(tokens: Token[], stack: unknown[]): string {
  let out = '';
  for (const token of tokens) {
    if (token.type === 'text') {
      out += token.value;
    } else if (token.type === 'var') {
      let val = lookup(stack, token.name);
      if (typeof val === 'function') {
        val = (val as () => unknown)();
      }
      if (val !== undefined && val !== null) {
        const str = typeof val === 'boolean' ? (val ? 'true' : 'false') : String(val);
        out += token.escaped ? goHtmlEscape(str) : str;
      }
    } else if (token.type === 'section') {
      const val = lookup(stack, token.name);
      if (token.inverted) {
        if (isFalsy(val)) {
          out += renderTokens(token.children, stack);
        }
      } else if (typeof val === 'function') {
        // Support both standard Mustache lambdas `(text, render) => string` and
        // factory-style lambdas `() => (text, render) => string` (as used by F.Upper / F.Lower).
        const renderSub = (sub: string) => renderTokens(parseTokens(sub), stack);
        const fn = val as (...args: unknown[]) => unknown;
        let res: unknown;
        if (fn.length === 0) {
          const inner = fn();
          res = typeof inner === 'function' ? inner(token.rawBody, renderSub) : inner;
        } else {
          res = fn(token.rawBody, renderSub);
        }
        if (res !== undefined && res !== null) {
          out += String(res);
        }
      } else if (Array.isArray(val)) {
        for (const item of val) {
          out += renderTokens(token.children, [...stack, item]);
        }
      } else if (!isFalsy(val)) {
        if (typeof val === 'object') {
          out += renderTokens(token.children, [...stack, val]);
        } else {
          out += renderTokens(token.children, stack);
        }
      }
    }
  }
  return out;
}

/**
 * Renders a Mustache template string against the provided context object.
 */
export function renderTemplate(template: string, context: unknown): string {
  if (!template.includes('{{')) {
    return template;
  }
  const tokens = parseTokens(template);
  return renderTokens(tokens, [context]);
}

/**
 * Returns the variable name if a Mustache tag references `V.<name>[.<field>]`,
 * or `null` otherwise.
 */
export function variableRefFromTag(tagName: string): string | null {
  const clean = tagName.trim().replace(/^\./, '');
  if (!clean.startsWith('V.')) {
    return null;
  }
  const rest = clean.slice(2);
  const name = rest.split('.', 1)[0];
  return name || null;
}

/**
 * Parses a template and returns all variable names referenced via `V.<name>`.
 * Throws `TemplateError` if the template syntax is invalid or uses partials.
 */
export function extractTemplateVariableRefs(template: string): string[] {
  if (!template.includes('{{')) {
    return [];
  }
  const tokens = parseTokens(template);
  const vars = new Set<string>();

  const walk = (list: Token[]) => {
    for (const token of list) {
      if (token.type === 'var') {
        const ref = variableRefFromTag(token.name);
        if (ref) vars.add(ref);
      } else if (token.type === 'section') {
        const ref = variableRefFromTag(token.name);
        if (ref) vars.add(ref);
        walk(token.children);
      }
    }
  };

  walk(tokens);
  return Array.from(vars);
}
