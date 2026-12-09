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

package chasm

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/cbroglie/mustache"
)

// Static checks that variables referenced by a machine are declared (spec section 8.2.2).

// namedGroupRE matches named capture groups in a regexp, in both the (?P<name>...) and
// (?<name>...) forms.
var namedGroupRE = regexp.MustCompile(`\(\?P?<([A-Za-z_][A-Za-z0-9_]*)>`)

// checkCaptureGroups reports an error if the regexp (or regexp template) re has a named capture
// group that is not a declared variable. Group names are taken from the raw text, as templates
// are not rendered until run time.
func checkCaptureGroups(re string, vars Variables) error {
	for _, m := range namedGroupRE.FindAllStringSubmatch(re, -1) {
		if _, ok := vars[m[1]]; !ok {
			return fmt.Errorf("Regexp capture group '%s' must be a variable defined in the machine's Parameters", m[1])
		}
	}
	return nil
}

// checkTemplateVariables reports an error if the template tmpl references a variable (V.<name>)
// that is not declared. Templates that fail to parse are not checked here: the error is reported
// when they are used, as before.
func checkTemplateVariables(field, tmpl string, vars Variables) error {
	if !strings.Contains(tmpl, "{{") {
		return nil
	}
	t, err := mustache.ParseString(tmpl)
	if err != nil {
		return nil
	}
	var check func(tags []mustache.Tag) error
	check = func(tags []mustache.Tag) error {
		for _, tag := range tags {
			if name, ok := variableRef(tag.Name()); ok {
				if _, declared := vars[name]; !declared {
					return fmt.Errorf("%s template references variable '%s', which must be defined in the machine's Parameters", field, name)
				}
			}
			if tag.Type() == mustache.Section || tag.Type() == mustache.InvertedSection {
				if err := check(tag.Tags()); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return check(t.Tags())
}

// variableRef returns the variable name referenced by a template tag name of the form
// V.<name>[.<field>] (optionally with a leading "."), and false for other tag names.
func variableRef(tagName string) (string, bool) {
	name := strings.TrimPrefix(strings.TrimSpace(tagName), ".")
	rest, ok := strings.CutPrefix(name, "V.")
	if !ok || rest == "" {
		return "", false
	}
	v, _, _ := strings.Cut(rest, ".")
	return v, true
}
