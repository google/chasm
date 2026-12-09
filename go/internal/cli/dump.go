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
	"os"

	"github.com/spf13/cobra"

	"github.com/google/chasm/go/internal/protoload"
	pb "github.com/google/chasm/go/proto/chasm/v1"
)

func newDumpCmd(_ *globalOptions) *cobra.Command {
	var outputs []string
	var outFile string
	cmd := &cobra.Command{
		Use:   "dump [input_file|-]",
		Short: "Show a debugging dump of a machine, a run history or a saved run",
		Long: `Dump inspects a Chasm Machine, a run History, or a run saved by "chasm run --save", and
produces diagnostics.

Views (-o/--output, comma-separated or repeated):
  events   - Chronological event stream: state changes, case matches and log messages
  buffer   - Raw device buffer captured during the run
  result   - Final result and result message
  vars     - Variables and their values (secret values redacted)
  mermaid  - Mermaid state diagram of states and transitions
  raw      - The Protobuf text of the input (not redacted)
  all      - All views except raw

The default views are result, vars and events.`,
		Example: `  chasm dump machine.yaml -o mermaid
  chasm dump history.json -o events,vars
  chasm dump history.textproto -o buffer
  chasm run --spawn bash --save run.jsonl machine.yaml; chasm dump run.jsonl -o all`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputFile := "-"
			if len(args) > 0 {
				inputFile = args[0]
			}
			opts, err := parseDumpOptions(outputs)
			if err != nil {
				return err
			}
			var out io.Writer = cmd.OutOrStdout()
			if outFile != "" {
				f, err := os.Create(outFile)
				if err != nil {
					return fmt.Errorf("failed to create output file %q: %w", outFile, err)
				}
				defer f.Close()
				out = f
			}
			data, err := protoload.ReadInput(inputFile)
			if err != nil {
				return fmt.Errorf("failed to read %q: %w", inputFile, err)
			}
			// A saved run (one History per line) is tried first: the YAML fallback of the single
			// message loader would otherwise read it as one document and drop the other lines.
			if histories, err := parseRun(data); err == nil {
				return renderHistories(out, histories, opts)
			}
			msg, err := decodeAny(inputFile, data)
			if err != nil {
				return fmt.Errorf("failed to load %q: %w", inputFile, err)
			}

			if h, ok := msg.(*pb.History); ok {
				return renderHistories(out, []*pb.History{h}, opts)
			}
			return renderDump(out, msg, opts)
		},
	}
	cmd.Flags().StringSliceVarP(&outputs, "output", "o", nil, "Views to display (events, buffer, result, vars, mermaid, raw, all)")
	cmd.Flags().StringVar(&outFile, "out_file", "", "Write the dump to a file instead of stdout")
	return cmd
}
