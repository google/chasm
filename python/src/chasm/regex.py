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

r"""Regular expressions with RE2 (Go regexp) semantics.

Machine definitions are written for RE2, the syntax of the Go engine. If the
optional `google-re2` package is installed (for example `pip install
"./python[re2]"`), it is used: it has RE2's exact semantics and matches in
linear time.

Otherwise Python's `re` is used, and patterns are translated where the two
differ:

* `(?<name>...)` becomes `(?P<name>...)`.
* `$` (without the m flag) and `\z` match only at the end of the text, as in
  RE2, rather than also before a final newline.
* POSIX classes such as `[[:alpha:]]`, `\Q...\E` literals and `\x{...}`
  escapes are expanded.
* `\d`, `\w`, `\s` and `\b` are ASCII-only, as in RE2.

RE2 features that `re` lacks (Unicode classes such as `\pL`, the U flag, and
flags set part-way through a pattern) are rejected with an error suggesting
the re2 extra.

Note that `re` backtracks, so a pathological pattern can take a long time on
hostile input. Use the re2 extra where that matters.
"""

from collections.abc import Mapping
import functools
import re
from typing import Any

try:
    import re2 as _re2  # type: ignore[import-not-found]
except ImportError:  # pragma: no cover - depends on the environment.
    _re2 = None

# The regular expression engine in use: "re2" or "re".
BACKEND = "re2" if _re2 is not None else "re"


class RegexError(ValueError):
    """A pattern is not a valid regular expression."""


@functools.lru_cache(maxsize=1024)
def compile(pattern: str) -> Any:  # noqa: A001 - mirrors re.compile.
    """Compiles an RE2 pattern.

    Args:
      pattern: The pattern, in RE2 syntax.

    Returns:
      A compiled pattern with the `re.Pattern` interface used by the engine:
      `search()`, `groupindex`, and match objects with `start()`, `end()` and
      `group()`.

    Raises:
      RegexError: The pattern is invalid, or uses a feature the backend
        lacks.
    """
    if _re2 is not None:
        try:
            return _Re2Pattern(_re2.compile(pattern))
        except Exception as e:  # re2 raises its own error type.
            raise RegexError(f"invalid regexp {pattern!r}: {e}") from e
    translated = translate(pattern)
    try:
        return re.compile(translated, re.ASCII)
    except re.error as e:
        raise RegexError(f"invalid regexp {pattern!r}: {e}") from e


# POSIX character classes, as RE2 defines them (ASCII only).
_POSIX_CLASSES = {
    "alnum": "0-9A-Za-z",
    "alpha": "A-Za-z",
    "ascii": "\\x00-\\x7f",
    "blank": "\\t ",
    "cntrl": "\\x00-\\x1f\\x7f",
    "digit": "0-9",
    "graph": "!-~",
    "lower": "a-z",
    "print": " -~",
    "punct": "!-/:-@\\[-`{-~",
    "space": "\\t\\n\\v\\f\\r ",
    "upper": "A-Z",
    "word": "0-9A-Za-z_",
    "xdigit": "0-9A-Fa-f",
}

# Inline flag groups, for example (?i), (?im) or (?s:...).
_FLAGS_RE = re.compile(r"\(\?([A-Za-z-]+)[:)]")

_NEEDS_RE2 = "install the re2 extra (google-re2) to use RE2's full syntax"


def translate(pattern: str) -> str:
    """Translates an RE2 pattern to an equivalent Python `re` pattern.

    Args:
      pattern: The pattern, in RE2 syntax.

    Returns:
      The equivalent pattern for Python's `re` module.

    Raises:
      RegexError: The pattern uses an RE2 feature that `re` lacks.
    """
    multiline = any("m" in f.split("-")[0] for f in _FLAGS_RE.findall(pattern))
    out: list[str] = []
    i, n = 0, len(pattern)
    in_class = False
    while i < n:
        c = pattern[i]
        if c == "\\":
            i = _translate_escape(pattern, i, out, in_class)
            continue
        if in_class:
            if c == "]":
                in_class = False
                out.append(c)
            elif pattern.startswith("[:", i):
                end = pattern.find(":]", i + 2)
                name = pattern[i + 2 : end] if end >= 0 else ""
                if name.startswith("^"):
                    raise RegexError(
                        f"negated POSIX class [:{name}:] is not supported;"
                        f" {_NEEDS_RE2}"
                    )
                if name not in _POSIX_CLASSES:
                    raise RegexError(f"invalid POSIX class in {pattern!r}")
                out.append(_POSIX_CLASSES[name])
                i = end + 2
                continue
            else:
                out.append(c)
            i += 1
            continue
        if c == "[":
            in_class = True
            out.append(c)
            i += 1
            if i < n and pattern[i] == "^":
                out.append("^")
                i += 1
            if i < n and pattern[i] == "]":  # A leading ] is literal.
                out.append("\\]")
                i += 1
            continue
        if c == "$" and not multiline:
            out.append("\\Z")
        elif pattern.startswith("(?<", i) and pattern[i + 3 : i + 4] not in (
            "=",
            "!",
        ):
            out.append("(?P<")
            i += 3
            continue
        elif pattern.startswith("(?", i):
            m = _FLAGS_RE.match(pattern, i)
            if m:
                flags = m.group(1)
                if "U" in flags:
                    raise RegexError(
                        f"the U flag is not supported; {_NEEDS_RE2}"
                    )
                if m.group(0).endswith(")") and i != 0:
                    raise RegexError(
                        "flags must be set at the start of the pattern, or"
                        f" scoped as (?{flags}:...); {_NEEDS_RE2}"
                    )
            out.append(c)
        else:
            out.append(c)
        i += 1
    return "".join(out)


def _translate_escape(
    pattern: str, i: int, out: list[str], in_class: bool
) -> int:
    """Translates the escape at pattern[i], returning the next index."""
    if i + 1 >= len(pattern):
        raise RegexError(f"trailing backslash in {pattern!r}")
    c = pattern[i + 1]
    if c == "z" and not in_class:
        out.append("\\Z")
        return i + 2
    if c == "Q":
        end = pattern.find("\\E", i + 2)
        literal = pattern[i + 2 :] if end < 0 else pattern[i + 2 : end]
        out.append(re.escape(literal))
        return len(pattern) if end < 0 else end + 2
    if c == "x" and pattern.startswith("{", i + 2):
        end = pattern.find("}", i + 3)
        try:
            code = int(pattern[i + 3 : end], 16)
        except ValueError as e:
            raise RegexError(f"invalid escape in {pattern!r}") from e
        out.append(f"\\U{code:08x}")
        return end + 1
    if c in "pPC":
        raise RegexError(f"\\{c} is not supported; {_NEEDS_RE2}")
    out.append(pattern[i : i + 2])
    return i + 2


# Device output that is not valid UTF-8 is held with its invalid bytes as lone
# surrogates (U+DC80 to U+DCFF, Python's "surrogateescape"). RE2 only accepts
# valid UTF-8, so for RE2 they are mapped, one character to one character so
# match offsets are unchanged, to code points at the top of plane 16's private
# use area, which device output does not use.
_SURROGATES = range(0xDC80, 0xDD00)
_TO_PRIVATE = {s: 0x10FF80 + (s - 0xDC80) for s in _SURROGATES}
_FROM_PRIVATE = {p: s for s, p in _TO_PRIVATE.items()}


class _Re2Pattern:
    """An RE2 pattern that accepts text containing lone surrogates."""

    __slots__ = ("_pattern",)

    def __init__(self, pattern: Any):
        self._pattern = pattern

    @property
    def groupindex(self) -> Mapping[str, int]:
        return self._pattern.groupindex

    def search(self, text: str) -> Any:
        try:
            text.encode("utf-8")
        except UnicodeEncodeError:
            m = self._pattern.search(text.translate(_TO_PRIVATE))
            return None if m is None else _Re2Match(m)
        return self._pattern.search(text)


class _Re2Match:
    """A match against mapped text, mapping captured text back."""

    __slots__ = ("_m",)

    def __init__(self, m: Any):
        self._m = m

    def group(self, group: int | str = 0) -> str | None:
        value = self._m.group(group)
        return None if value is None else value.translate(_FROM_PRIVATE)

    def start(self, group: int | str = 0) -> int:
        return self._m.start(group)

    def end(self, group: int | str = 0) -> int:
        return self._m.end(group)
