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

import * as assert from 'node:assert/strict';
import {describe, it} from 'node:test';

import {
  extractTemplateVariableRefs,
  goHtmlEscape,
  renderTemplate,
  TemplateError,
} from '../src/template.js';

describe('template', () => {
  it('HTML-escapes double-brace tags like Go template.HTMLEscape', () => {
    assert.equal(
      renderTemplate('{{ val }}', {val: `<a href="x">'&`}),
      '&lt;a href=&#34;x&#34;&gt;&#39;&amp;',
    );
    assert.equal(goHtmlEscape('a\0b'), 'a\ufffdb');
  });

  it('inserts triple-brace and ampersand tags verbatim', () => {
    const ctx = {V: {cmd: {Value: 'show run | include <b>&"'}}};
    assert.equal(
      renderTemplate('{{{ V.cmd.Value }}}', ctx),
      'show run | include <b>&"',
    );
    assert.equal(
      renderTemplate('{{& V.cmd.Value }}', ctx),
      'show run | include <b>&"',
    );
  });

  it('supports sections, inverted sections, and comments', () => {
    assert.equal(
      renderTemplate('{{#ok}}yes{{/ok}}{{^ok}}no{{/ok}}{{!ignored}}', {
        ok: true,
      }),
      'yes',
    );
    assert.equal(
      renderTemplate('{{#ok}}yes{{/ok}}{{^ok}}no{{/ok}}', {ok: false}),
      'no',
    );
  });

  it('supports lambda functions (factory and direct)', () => {
    const ctx = {
      V: {host: {Value: 'router1'}},
      F: {
        Upper: () => (text: string, render: (t: string) => string) =>
          render(text).toUpperCase(),
        Lower: () => (text: string, render: (t: string) => string) =>
          render(text).toLowerCase(),
      },
    };
    assert.equal(
      renderTemplate('{{#F.Upper}}{{{V.host.Value}}}{{/F.Upper}}', ctx),
      'ROUTER1',
    );
    assert.equal(
      renderTemplate('{{#F.Lower}}HELLO{{/F.Lower}}', ctx),
      'hello',
    );
  });

  it('rejects partials', () => {
    assert.throws(() => renderTemplate('{{>partial}}', {}), TemplateError);
    assert.throws(
      () => extractTemplateVariableRefs('{{>partial}}'),
      TemplateError,
    );
  });

  it('extracts variable references from all tag forms', () => {
    const refs = extractTemplateVariableRefs(
      '{{ V.a.Value }} {{{ V.b.Value }}} {{& V.c.Value }} {{#V.d.Value}}ok{{/V.d.Value}} {{ CurrentState }}',
    );
    assert.deepEqual(refs.sort(), ['a', 'b', 'c', 'd']);
  });
});
