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

package conformance

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	cpb "github.com/google/chasm/go/proto/chasm/conformance/v1"
)

// casesDir is the location of the language-neutral conformance cases, relative to this package.
const casesDir = "../../spec/conformance/cases"

// knownFailuresFile lists the cases the Go engine does not yet pass.
const knownFailuresFile = "known_failures.txtpb"

func loadKnownFailures(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(knownFailuresFile)
	if err != nil {
		t.Fatalf("reading %s: %v", knownFailuresFile, err)
	}
	kf := &cpb.KnownFailures{}
	if err := prototext.Unmarshal(data, kf); err != nil {
		t.Fatalf("parsing %s: %v", knownFailuresFile, err)
	}
	known := make(map[string]string)
	for _, f := range kf.GetFailure() {
		known[f.GetCase()] = f.GetReason()
	}
	return known
}

func loadCases(t *testing.T) []*cpb.Case {
	t.Helper()
	var cases []*cpb.Case
	err := filepath.WalkDir(casesDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".textproto") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		c := &cpb.Case{}
		if err := prototext.Unmarshal(data, c); err != nil {
			t.Errorf("parsing %s: %v", path, err)
			return nil
		}
		rel, _ := filepath.Rel(casesDir, path)
		if want := strings.TrimSuffix(filepath.ToSlash(rel), ".textproto"); c.GetName() != want {
			t.Errorf("%s: case name %q does not match its path (want %q)", path, c.GetName(), want)
		}
		cases = append(cases, c)
		return nil
	})
	if err != nil {
		t.Fatalf("loading cases from %s: %v", casesDir, err)
	}
	if len(cases) == 0 {
		t.Fatalf("no cases found in %s", casesDir)
	}
	return cases
}

func TestConformance(t *testing.T) {
	if _, err := os.Stat(casesDir); errors.Is(err, os.ErrNotExist) {
		t.Skipf("conformance cases directory %s not present (expected when built outside the full repo)", casesDir)
	}
	known := loadKnownFailures(t)
	cases := loadCases(t)
	seen := make(map[string]bool)
	for _, c := range cases {
		seen[c.GetName()] = true
		t.Run(c.GetName(), func(t *testing.T) {
			t.Parallel()
			failures := RunCase(context.Background(), c, Options{})
			reason, isKnown := known[c.GetName()]
			switch {
			case isKnown && len(failures) == 0:
				t.Errorf("passed, but is listed in %s (%s); remove it from the list", knownFailuresFile, reason)
			case isKnown:
				t.Skipf("known failure: %s\n%s", reason, strings.Join(failures, "\n"))
			default:
				for _, f := range failures {
					t.Error(f)
				}
			}
		})
	}
	for name := range known {
		if !seen[name] {
			t.Errorf("%s lists %q, which is not a case", knownFailuresFile, name)
		}
	}
}
