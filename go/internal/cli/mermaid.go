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

package cli

import (
	"fmt"
	"strings"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// generateMermaid returns a Mermaid stateDiagram-v2 of the machine's states and transitions.
// Cases that end the machine without a goto (setting a result) are drawn as transitions to [*].
func generateMermaid(m *pb.Machine) string {
	var b strings.Builder
	b.WriteString("stateDiagram-v2\n")
	if m.GetName() != "" {
		fmt.Fprintf(&b, "    %%%% Machine: %s\n", m.GetName())
	}

	startState := m.GetParameters().GetStartState()
	if startState == "" && len(m.GetState()) > 0 {
		startState = m.GetState()[0].GetName()
	}
	if startState != "" {
		fmt.Fprintf(&b, "    [*] --> %s\n", sanitizeMermaidID(startState))
	}

	for _, s := range m.GetState() {
		from := sanitizeMermaidID(s.GetName())
		if from == "" {
			continue
		}
		for _, c := range s.GetCase() {
			label := buildCaseLabel(c)
			switch {
			case c.GetGoto() != "":
				to := sanitizeMermaidID(c.GetGoto())
				if label != "" {
					fmt.Fprintf(&b, "    %s --> %s: %s\n", from, to, sanitizeMermaidLabel(label))
				} else {
					fmt.Fprintf(&b, "    %s --> %s\n", from, to)
				}
			case c.GetResult() != pb.Result_R_UNKNOWN:
				full := appendResultLabel(label, c.GetResult().String())
				fmt.Fprintf(&b, "    %s --> [*]: %s\n", from, sanitizeMermaidLabel(full))
			}
		}
	}
	return b.String()
}

func sanitizeMermaidID(s string) string {
	return strings.NewReplacer(" ", "_", "-", "_", ".", "_", "/", "_").Replace(s)
}

func sanitizeMermaidLabel(s string) string {
	return strings.NewReplacer(":", " -", "\n", " ", `"`, "'", "[", "(", "]", ")").Replace(s)
}

func buildCaseLabel(c *pb.Case) string {
	switch {
	case c.GetLabel() != "":
		return c.GetLabel()
	case c.GetRegexp() != "":
		return "/" + truncate(c.GetRegexp(), 30) + "/"
	case c.GetSignal() != pb.Signal_S_UNKNOWN:
		return c.GetSignal().String()
	}
	return ""
}

func appendResultLabel(label, result string) string {
	if label == "" {
		return result
	}
	return label + " (" + result + ")"
}

// truncate shortens s to at most maxRunes runes, ending in "..." if shortened.
func truncate(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-3]) + "..."
}
