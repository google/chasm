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

"""Mustache templates (Mstring fields) with the Go engine's semantics.

Templates are rendered with pystache, configured to behave as the Go engine's
Mustache library does (spec section 5):

* A tag naming a missing value is an error, not an empty string.
* `{{x}}` escapes HTML exactly as Go's template.HTMLEscape does; `{{{x}}}` and
  `{{&x}}` insert the value verbatim.
* Booleans render as "true" and "false".
* Partials (`{{>name}}`) are not supported, so templates never read files.
"""

from collections.abc import Iterable
from collections.abc import Mapping
import dataclasses
import re
from typing import Any

import pystache
from pystache import parser as pystache_parser


class TemplateError(ValueError):
    """A template is malformed, or could not be rendered."""


# Go's template.HTMLEscape replacements.
_GO_HTML_ESCAPES = str.maketrans(
    {
        "&": "&amp;",
        "'": "&#39;",
        "<": "&lt;",
        ">": "&gt;",
        '"': "&#34;",
        "\0": "\ufffd",
    }
)


def go_html_escape(text: str) -> str:
    """Escapes text as Go's text/template.HTMLEscapeString does."""
    return text.translate(_GO_HTML_ESCAPES)


class _Renderer(pystache.Renderer):
    """A pystache Renderer that formats values as the Go engine does."""

    def str_coerce(self, val: Any) -> str:
        if isinstance(val, bool):
            return "true" if val else "false"
        return str(val)


# An empty partials mapping means a partial tag can never load a template
# file. Partials are also rejected when a template is parsed.
_RENDERER = _Renderer(missing_tags="strict", escape=go_html_escape, partials={})


@dataclasses.dataclass(frozen=True)
class TemplateVariable:
    """A variable as exposed to templates: {{ V.<name>.Value }}."""

    Name: str  # noqa: N815 - the field names are part of the template API.
    Value: str  # noqa: N815
    Secret: bool  # noqa: N815


class Template:
    """A parsed Mustache template, parsed once and rendered many times."""

    __slots__ = ("_parsed", "_source", "_variables")

    def __init__(self, source: str):
        """Parses a template.

        Args:
          source: The template text.

        Raises:
          TemplateError: The template is malformed or uses a partial.
        """
        self._source = source
        try:
            self._parsed = pystache.parse(source)
        except pystache_parser.ParsingError as e:
            raise TemplateError(str(e)) from e
        self._variables = frozenset(_variable_refs(self._parsed, source))

    @property
    def source(self) -> str:
        """The template text."""
        return self._source

    @property
    def variables(self) -> frozenset[str]:
        """The names of the variables the template references as V.<name>."""
        return self._variables

    def render(self, context: Mapping[str, Any]) -> str:
        """Renders the template.

        Args:
          context: The values the template may reference.

        Returns:
          The rendered text.

        Raises:
          TemplateError: The template references a missing value, or a lambda
            raised an error.
        """
        try:
            return _RENDERER.render(self._parsed, context)
        except Exception as e:
            # pystache raises KeyNotFoundError for missing values, and lambdas
            # may raise anything; all are template errors to the engine.
            raise TemplateError(f"{type(e).__name__}: {e}") from e

    def __repr__(self) -> str:
        return f"Template({self._source!r})"


def make_context(
    variables: Iterable[TemplateVariable],
    *,
    current_state: str = "",
    signal_reason: str = "",
    buffer_state: str = "",
    buffer_before: str = "",
    state_attempts: int = 0,
    functions: Mapping[str, Any] | None = None,
) -> dict[str, Any]:
    """Builds the template context of spec section 5.1."""
    return {
        "V": {v.Name: v for v in variables},
        "CurrentState": current_state,
        "SignalReason": signal_reason,
        "BufferState": buffer_state,
        "BufferBefore": buffer_before,
        "StateAttempts": state_attempts,
        # The specification reserves no functions.
        "F": dict(functions or {}),
    }


def variable_ref(tag_name: str) -> str | None:
    """Returns the variable named by a tag of the form V.<name>[.<field>].

    Args:
      tag_name: The name in a tag, for example "V.username.Value".

    Returns:
      The variable name, or None if the tag does not reference a variable.
    """
    name = tag_name.strip().removeprefix(".")
    if not name.startswith("V."):
        return None
    rest = name[2:]
    return rest.split(".", 1)[0] or None


# Fallback for _variable_refs if pystache's parse tree is not as expected.
_VARIABLE_TAG_RE = re.compile(r"\{\{[{&#^/]?\s*\.?V\.([A-Za-z_][A-Za-z0-9_]*)")


def _variable_refs(parsed: Any, source: str) -> set[str]:
    """Returns the variables referenced by a parsed template.

    This walks pystache's parse tree, which is not public API, so it checks
    the structure as it goes and falls back to scanning the template text if
    the structure is unexpected.

    Args:
      parsed: The parsed template.
      source: The template text.

    Returns:
      The referenced variable names.

    Raises:
      TemplateError: The template uses a partial.
    """
    names: set[str] = set()

    def walk(tree: Any) -> bool:
        nodes = getattr(tree, "_parse_tree", None)
        if not isinstance(nodes, list):
            return False
        for node in nodes:
            if isinstance(node, str):
                continue
            if type(node).__name__ == "_PartialNode":
                raise TemplateError(
                    f"partials are not supported: {{{{>{node.key}}}}}"
                )
            key = getattr(node, "key", None)
            if isinstance(key, str) and (var := variable_ref(key)):
                names.add(var)
            for child in ("parsed", "parsed_section"):
                if hasattr(node, child) and not walk(getattr(node, child)):
                    return False
        return True

    if not walk(parsed):
        if re.search(r"\{\{\s*>", source):
            raise TemplateError("partials are not supported")
        names = set(_VARIABLE_TAG_RE.findall(source))
    return names
