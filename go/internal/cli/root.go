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

// Package cli implements the chasm command-line tool.
//
// The command layout and flags mirror the Google-internal Chasm CLI, without its internal-only
// features (the Chasm service, GCL and internal console transports).
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Exit codes returned by Execute.
const (
	// ExitOK indicates success: every command, and every machine run, succeeded.
	ExitOK = 0
	// ExitMachineFailed indicates that a machine run did not end with R_SUCCESS.
	ExitMachineFailed = 1
	// ExitUsage indicates a usage, load or validation error.
	ExitUsage = 2
)

// exitError is an error that carries a specific exit code.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

// globalOptions holds the root command's persistent flags.
type globalOptions struct {
	verbose bool
}

// newRootCmd builds the command tree. stdin is used for interactive input (e.g. password
// prompts) and for reading machines from "-".
func newRootCmd(stdin io.Reader) *cobra.Command {
	opts := &globalOptions{}
	root := &cobra.Command{
		Use:   "chasm",
		Short: "Chasm CLI: state machine converter, verifier, debugger and runner",
		Long: `Chasm is a declarative state machine engine for automating text-based command-line
interfaces, such as network device consoles, terminal shells and serial lines.

This CLI converts, verifies and inspects machine definitions, and runs machines against a
spawned command (such as a shell or SSH session) or a serial port.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetIn(stdin)
	root.PersistentFlags().BoolVarP(&opts.verbose, "verbose", "v", false, "Enable verbose output")
	// Flags use snake_case names (matching the internal CLI); kebab-case spellings are also
	// accepted.
	root.SetGlobalNormalizationFunc(normalizeFlagName)

	root.AddCommand(newConvertCmd(opts))
	root.AddCommand(newDumpCmd(opts))
	root.AddCommand(newRunCmd(opts))
	root.AddCommand(newVerifyCmd(opts))
	root.AddCommand(newVersionCmd())
	return root
}

// normalizeFlagName lets kebab-case flag spellings (e.g. --chained-vars) match the snake_case
// names under which flags are defined (e.g. --chained_vars).
func normalizeFlagName(_ *pflag.FlagSet, name string) pflag.NormalizedName {
	return pflag.NormalizedName(strings.ReplaceAll(name, "-", "_"))
}

// Execute runs the CLI with the given arguments and streams, and returns the process exit code.
// An interrupt (Ctrl-C) or SIGTERM cancels the command: a running machine receives S_CANCEL and
// the results so far are shown. A second interrupt terminates the process immediately.
func Execute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop() // Restore the default behaviour for a second signal.
	}()
	return executeContext(ctx, args, stdin, stdout, stderr)
}

// executeContext runs the CLI under ctx.
func executeContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRootCmd(stdin)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	fmt.Fprintln(stderr, "Error:", err)
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	return ExitUsage
}
