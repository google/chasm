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

"""Tests for chasm.regex."""

import pytest

from chasm import regex


@pytest.mark.parametrize(
    ("pattern", "text", "want"),
    [
        # Named groups in both RE2 forms.
        ("(?P<v>\\d+)", "ab 42", "42"),
        ("(?<v>\\d+)", "ab 42", "42"),
        # Lookbehind-like syntax is not a named group (and is rejected by RE2,
        # but must not be mangled into one by the translation).
        # $ and \z match only at the very end, as in RE2.
        ("foo$", "foo\n", None),
        ("foo$", "foo", "foo"),
        ("foo\\z", "foo\n", None),
        ("(?m)foo$", "foo\nbar", "foo"),
        # POSIX classes.
        ("[[:digit:]]+", "ab123", "123"),
        ("[^[:space:]]+", "  word ", "word"),
        # \Q...\E literals.
        ("\\Q1+1=2\\E", "is 1+1=2?", "1+1=2"),
        # \d is ASCII-only, as in RE2.
        ("\\d+", "\u0663\u0664", None),
        # Scoped flags work anywhere.
        ("a(?i:B)c", "aBc abc", "aBc"),
        ("(?i)abc", "ABC", "ABC"),
        # A leading ] in a class is literal.
        ("[]a]+", "x]a]", "]a]"),
    ],
)
def test_semantics(pattern, text, want):
    m = regex.compile(pattern).search(text)
    assert (m.group(0) if m else None) == want


def test_group_index():
    assert set(regex.compile("(?P<a>x)(?<b>y)").groupindex) == {"a", "b"}


@pytest.mark.parametrize("pattern", ["(", "a{2,1}", "[[:nope:]]"])
def test_invalid_patterns(pattern):
    with pytest.raises(regex.RegexError):
        regex.compile(pattern)


@pytest.mark.skipif(regex.BACKEND == "re2", reason="re2 supports these")
@pytest.mark.parametrize(
    "pattern", ["\\pL", "(?U)a+", "a(?i)b", "[[:^alpha:]]"]
)
def test_unsupported_without_re2(pattern):
    with pytest.raises(regex.RegexError, match="re2"):
        regex.compile(pattern)


@pytest.mark.skipif(regex.BACKEND == "re2", reason="translation is for re")
@pytest.mark.parametrize(
    ("pattern", "want"),
    [
        ("(?<n>a)", "(?P<n>a)"),
        ("(?<=a)b", "(?<=a)b"),
        ("(?<!a)b", "(?<!a)b"),
        ("a$", "a\\Z"),
        ("[$]", "[$]"),
        ("\\$", "\\$"),
        ("\\x{263a}", "\\U0000263a"),
    ],
)
def test_translate(pattern, want):
    assert regex.translate(pattern) == want


def test_lone_surrogates():
    """Invalid device bytes (held as lone surrogates) match on any backend."""
    m = regex.compile("<(?P<raw>[^>]*)>").search("x<\udcff\udcfe>y")
    assert m.group("raw") == "\udcff\udcfe"
    assert (m.start(), m.end()) == (1, 5)
