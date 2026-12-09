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

	"github.com/spf13/cobra"

	"github.com/google/chasm/go/chasm"
)

func newVerifyCmd(_ *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "verify machine_file...",
		Short: "Verify that Chasm machines build and validate correctly",
		Long: `Verify loads one or more Chasm machine files (YAML, JSON, TextProto or binary proto)
and runs the engine's validation on each, checking for example that:
- State names are unique and every goto target is defined
- Regular expressions compile, and their capture groups are declared variables
- Templates only reference declared variables
- Signals, MaxAttempts and timeouts are well formed`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var failed int
			for _, path := range args {
				pm, err := loadMachineProto(path)
				if err != nil {
					cmd.PrintErrf("✗ %s: failed to load machine: %v\n", path, err)
					failed++
					continue
				}
				m := chasm.FromProto(pm)
				if err := m.Build(); err != nil {
					cmd.PrintErrf("✗ %s (%q): verification failed: %v\n", path, m.Name, err)
					failed++
					continue
				}
				cmd.Printf("✓ %s: Machine %q verified successfully (%d states, %d variables)\n",
					path, m.Name, len(m.States), len(m.Parameters.Variables))
			}
			if failed > 0 {
				return fmt.Errorf("%d machine(s) failed verification", failed)
			}
			return nil
		},
	}
}
