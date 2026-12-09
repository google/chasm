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
	"io"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// redacted replaces secret values in rendered output.
const redacted = "<secret_redacted>"

// dumpOptions selects the views rendered by renderDump.
type dumpOptions struct {
	Events  bool
	Buffer  bool
	Result  bool
	Vars    bool
	Raw     bool
	Mermaid bool
}

// parseDumpOptions parses a list of (possibly comma-separated) view names. An empty list selects
// the default views: result, vars and events.
func parseDumpOptions(outputs []string) (dumpOptions, error) {
	if len(outputs) == 0 {
		return dumpOptions{Result: true, Vars: true, Events: true}, nil
	}
	opts := dumpOptions{}
	for _, o := range outputs {
		for _, part := range strings.Split(o, ",") {
			switch strings.TrimSpace(strings.ToLower(part)) {
			case "events", "event":
				opts.Events = true
			case "buffer", "buf":
				opts.Buffer = true
			case "result", "res":
				opts.Result = true
			case "vars", "var", "variables":
				opts.Vars = true
			case "raw", "proto":
				opts.Raw = true
			case "mermaid", "graph", "diagram":
				opts.Mermaid = true
			case "all":
				opts.Events, opts.Buffer, opts.Result, opts.Vars, opts.Mermaid = true, true, true, true, true
			case "":
			default:
				return opts, fmt.Errorf("unknown output view %q (expected events, buffer, result, vars, mermaid, raw or all)", part)
			}
		}
	}
	return opts, nil
}

// renderDump writes the selected views of msg (a *pb.History or *pb.Machine) to w. The raw view,
// if selected, is written first, followed by any other selected views.
func renderDump(w io.Writer, msg proto.Message, opts dumpOptions) error {
	if opts.Raw {
		data, err := prototext.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(msg)
		if err != nil {
			return err
		}
		fmt.Fprintln(w, string(data))
	}
	switch m := msg.(type) {
	case *pb.History:
		renderHistory(w, m, opts, 0, 1)
	case *pb.Machine:
		renderMachine(w, m, opts)
	default:
		return fmt.Errorf("cannot render %T", msg)
	}
	return nil
}

// renderHistories writes the selected views for each history of a run in turn.
func renderHistories(w io.Writer, histories []*pb.History, opts dumpOptions) error {
	if opts.Raw {
		for _, h := range histories {
			data, err := prototext.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(h)
			if err != nil {
				return err
			}
			fmt.Fprintln(w, string(data))
		}
	}
	for i, h := range histories {
		renderHistory(w, h, opts, i, len(histories))
	}
	return nil
}

func renderHistory(w io.Writer, h *pb.History, opts dumpOptions, idx, total int) {
	machineName := h.GetMachine().GetName()
	if machineName == "" {
		machineName = fmt.Sprintf("Machine #%d", idx+1)
	}
	if total > 1 {
		fmt.Fprintf(w, "\n========================================\n")
		fmt.Fprintf(w, "  MACHINE: %s\n", machineName)
		fmt.Fprintf(w, "========================================\n")
	}

	if opts.Result {
		result := pb.Result_R_UNKNOWN
		resultMsg := ""
		for _, e := range h.GetEvent() {
			if me := e.GetMachineEnd(); me != nil {
				result = me.GetResult()
				resultMsg = me.GetResultMessage()
			}
		}
		fmt.Fprintf(w, "Result: %s\n", result)
		if resultMsg != "" {
			fmt.Fprintf(w, "Result Message: %s\n", resultMsg)
		}
		if h.GetStartTimeMs() > 0 && h.GetEndTimeMs() > 0 {
			start, end := time.UnixMilli(h.GetStartTimeMs()), time.UnixMilli(h.GetEndTimeMs())
			fmt.Fprintf(w, "Duration: %s (Start: %s, End: %s)\n",
				end.Sub(start), start.Format("15:04:05.000"), end.Format("15:04:05.000"))
		}
	}
	if opts.Vars {
		renderVariables(w, h.GetMachine())
	}
	if opts.Events {
		fmt.Fprintln(w, "=== Events:")
		for _, e := range h.GetEvent() {
			formatEvent(w, e)
		}
	}
	if opts.Buffer {
		fmt.Fprintln(w, "=== BEGIN BUFFER ===")
		fmt.Fprint(w, h.GetBuffer())
		if !strings.HasSuffix(h.GetBuffer(), "\n") {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, "=== END BUFFER ===")
	}
	if opts.Mermaid && h.GetMachine() != nil {
		fmt.Fprintln(w, "=== Mermaid Diagram:")
		fmt.Fprintln(w, generateMermaid(h.GetMachine()))
	}
}

func renderMachine(w io.Writer, m *pb.Machine, opts dumpOptions) {
	fmt.Fprintf(w, "Machine: %s\n", m.GetName())
	if m.GetDescription() != "" {
		fmt.Fprintf(w, "Description: %s\n", m.GetDescription())
	}
	if opts.Vars {
		renderVariables(w, m)
	}
	if opts.Mermaid {
		fmt.Fprintln(w, "=== Mermaid Diagram:")
		fmt.Fprintln(w, generateMermaid(m))
	}
}

// renderVariables writes the machine's variables (the run-time values if present, otherwise the
// declared ones), sorted by name, with secret values redacted.
func renderVariables(w io.Writer, m *pb.Machine) {
	fmt.Fprintln(w, "=== Variables:")
	vars := m.GetRuntime().GetVariable()
	if len(vars) == 0 {
		vars = m.GetParameters().GetVariable()
	}
	if len(vars) == 0 {
		fmt.Fprintln(w, "  (none)")
		return
	}
	sorted := append([]*pb.Variable(nil), vars...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].GetName() < sorted[j].GetName() })
	for _, v := range sorted {
		val := v.GetValue()
		if v.GetSecret() {
			val = redacted
		}
		fmt.Fprintf(w, "  %s: %s\n", v.GetName(), val)
	}
}

// formatEvent writes a single event as one or more timestamped lines.
func formatEvent(w io.Writer, e *pb.Event) {
	ts := "--:--:--.---"
	if e.GetTimestampMs() > 0 {
		ts = time.UnixMilli(e.GetTimestampMs()).Format("15:04:05.000")
	}
	prefix := "[" + ts + "]"

	switch {
	case e.GetMachineStart() != nil:
		fmt.Fprintf(w, "%s Machine started\n", prefix)
	case e.GetStateChange() != nil:
		sc := e.GetStateChange()
		fmt.Fprintf(w, "%s Entered state %q\n", prefix, sc.GetStateName())
		if sent := sc.GetSent(); sent != "" {
			fmt.Fprintf(w, "%s Sent initial: %q\n", prefix, sent)
		}
	case e.GetCaseMatch() != nil:
		cm := e.GetCaseMatch()
		label := cm.GetCaseLabel()
		if label == "" {
			label = "(unlabelled)"
		}
		fmt.Fprintf(w, "%s Matched case %s on %q\n", prefix, label, cm.GetMatchedString())
		for _, v := range cm.GetChangedVariable() {
			val := v.GetValue()
			if v.GetSecret() {
				val = redacted
			}
			fmt.Fprintf(w, "%s Variable %q set to %q\n", prefix, v.GetName(), val)
		}
		if sent := cm.GetSent(); sent != "" {
			fmt.Fprintf(w, "%s Sent: %q\n", prefix, sent)
		}
	case e.GetMachineEnd() != nil:
		fmt.Fprintf(w, "%s Machine ended (Result: %s)\n", prefix, e.GetMachineEnd().GetResult())
	}
	if msg := e.GetLogMessage(); msg != "" {
		fmt.Fprintf(w, "%s Log: %s\n", prefix, msg)
	}
}
