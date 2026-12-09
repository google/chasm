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
	"os"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/proto"

	"github.com/google/chasm/go/internal/protoload"
)

func newConvertCmd(opts *globalOptions) *cobra.Command {
	var toType, msgType, outFile string
	cmd := &cobra.Command{
		Use:   "convert [input_file|-]",
		Short: "Convert Chasm machines and histories between YAML, JSON and Protobuf formats",
		Long: `Convert transforms Chasm machines and run histories between formats: YAML, JSON,
Protobuf text and binary Protobuf.

The input format and message type (Machine or History) are auto-detected. Input is read from
stdin if no file (or "-") is given.`,
		Example: `  chasm convert machine.yaml -t json
  chasm convert machine.json -t textproto -o machine.textproto
  cat machine.textproto | chasm convert -t yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inputFile := "-"
			if len(args) > 0 {
				inputFile = args[0]
			}

			var msg proto.Message
			var err error
			switch strings.ToLower(msgType) {
			case "machine":
				msg, err = loadMachineProto(inputFile)
			case "history":
				msg, err = loadHistoryProto(inputFile)
			case "":
				var data []byte
				if data, err = protoload.ReadInput(inputFile); err != nil {
					return err
				}
				if histories, runErr := parseRun(data); runErr == nil && len(histories) > 1 {
					return fmt.Errorf("%q is a saved run of %d histories; use chasm dump, or convert one history at a time", inputFile, len(histories))
				}
				msg, err = decodeAny(inputFile, data)
			default:
				return fmt.Errorf("unsupported --type %q (expected machine or history)", msgType)
			}
			if err != nil {
				return fmt.Errorf("conversion failed: %w", err)
			}

			formatted, err := formatProto(msg, toType)
			if err != nil {
				return fmt.Errorf("formatting failed: %w", err)
			}

			if outFile == "" {
				_, err := cmd.OutOrStdout().Write(append(formatted, '\n'))
				return err
			}
			if err := os.WriteFile(outFile, formatted, 0644); err != nil {
				return fmt.Errorf("failed to write output to %q: %w", outFile, err)
			}
			if opts.verbose {
				cmd.Printf("Converted %s successfully to %q\n", inputFile, outFile)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&toType, "to", "t", "proto", "Target format (proto/textproto, json, yaml, binary/bin)")
	cmd.Flags().StringVar(&msgType, "type", "", "Explicit message type (machine, history); auto-detected if unset")
	cmd.Flags().StringVarP(&outFile, "output", "o", "", "Output file (defaults to stdout)")
	return cmd
}
