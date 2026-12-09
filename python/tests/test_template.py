# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Tests for chasm.template."""

import pytest

from chasm.template import Template
from chasm.template import TemplateError
from chasm.template import TemplateVariable
from chasm.template import go_html_escape
from chasm.template import make_context
from chasm.template import variable_ref


def _ctx(**values):
    variables = [TemplateVariable(k, v, False) for k, v in values.items()]
    return make_context(variables, current_state="Start", state_attempts=2)


def test_go_html_escape():
    # The output of Go's template.HTMLEscapeString for the same input.
    assert go_html_escape("<b>&\"'\0") == "&lt;b&gt;&amp;&#34;&#39;\ufffd"


def test_double_braces_escape_like_go():
    t = Template("{{ V.cmd.Value }}")
    assert t.render(_ctx(cmd="a<b>&\"c'")) == "a&lt;b&gt;&amp;&#34;c&#39;"


@pytest.mark.parametrize("src", ["{{{V.cmd.Value}}}", "{{& V.cmd.Value }}"])
def test_triple_braces_and_ampersand_do_not_escape(src):
    assert Template(src).render(_ctx(cmd='<b>&"')) == '<b>&"'


def test_runtime_fields():
    t = Template(
        "{{CurrentState}}/{{StateAttempts}}/{{V.x.Name}}/{{V.x.Secret}}"
    )
    assert t.render(_ctx(x="1")) == "Start/2/x/false"


def test_sections():
    t = Template(
        "{{#V.x.Value}}set{{/V.x.Value}}{{^V.y.Value}}empty{{/V.y.Value}}"
    )
    assert t.render(_ctx(x="1", y="")) == "setempty"


def test_missing_value_is_an_error():
    with pytest.raises(TemplateError, match="nope"):
        Template("{{V.nope.Value}}").render(_ctx())


def test_partials_are_rejected():
    with pytest.raises(TemplateError, match="partial"):
        Template("{{> /etc/passwd}}")


def test_malformed_template_is_rejected():
    with pytest.raises(TemplateError):
        Template("{{/a}}")


def test_variables():
    t = Template(
        "{{{ V.a.Value }}} {{V.b.Value}}"
        " {{#V.c.Value}}{{V.d.Value}}{{/V.c.Value}}"
        " {{^V.e.Value}}x{{/V.e.Value}} {{CurrentState}} {{! V.f.Value }}"
    )
    assert t.variables == {"a", "b", "c", "d", "e"}


@pytest.mark.parametrize(
    ("tag", "want"),
    [
        ("V.user.Value", "user"),
        (" V.user ", "user"),
        (".V.user.Secret", "user"),
        ("V.", None),
        ("CurrentState", None),
        ("Vx.user", None),
    ],
)
def test_variable_ref(tag, want):
    assert variable_ref(tag) == want
