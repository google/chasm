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
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/google/chasm/go/chasm"
	pb "github.com/google/chasm/go/proto/chasm/v1"
)

// runOptions holds the run command's flags.
type runOptions struct {
	spawn          string
	spawnArgv      []string // The command after "--", if given.
	serial         string
	machineFiles   []string
	vars           []string
	varList        []string
	username       string
	password       string
	passwordFile   string
	noPass         bool
	chainedVars    string
	continueOnErrs bool
	outputs        []string
	stream         []string
	save           string
}

func newRunCmd(g *globalOptions) *cobra.Command {
	o := &runOptions{}
	cmd := &cobra.Command{
		Use:   "run [machine_files...] [-- command [args...]]",
		Short: "Run Chasm machines against a spawned command or a serial port",
		Long: `Run executes one or more Chasm machines in sequence against either a command (such as a
shell or an SSH session) run on a local pseudo-terminal (--spawn), or a serial port (--serial).

The command may instead follow "--", which allows arguments containing spaces:
  chasm run login.yaml -- ssh -o "ProxyCommand nc -X connect -x proxy:8080 %h %p" admin@host

--serial takes the port, and optionally the baud rate and framing (data bits, parity N/E/O/M/S,
stop bits), as comma-separated parts in any order: only the port is required. The baud rate
defaults to 9600 and the framing to 8N1. $CHASM_SERIAL_PARAMS can set different defaults
(e.g. 115200,7E1).

Machines are given as arguments, or with -m/--machines. Variables named "username" and
"password" are filled from --username (default $USER) and --password (or a prompt) if they
have no value. The password is taken from --password, --password_file or $CHASM_PASSWORD, in
that order, or prompted for. Variables listed in --chained_vars are passed from each machine to
the next.

The exit status is 0 if every machine succeeded (ended with R_SUCCESS, or reached End without
a result), 1 if a machine did not succeed, and 2 for usage or load errors. Ctrl-C cancels the
running machine (S_CANCEL) and shows the results so far.`,
		Example: `  # Run against a local shell
  chasm run --spawn bash samples/unix_diag.yaml
  # Run against a device on a serial console (9600 8N1, or 115200 7E1)
  chasm run --serial /dev/ttyUSB0 samples/cisco_show_version.yaml
  chasm run --serial /dev/ttyUSB0,115200,7E1 samples/cisco_show_version.yaml
  # Run against a remote device over SSH
  chasm run --spawn "ssh admin@192.0.2.1" samples/cisco_show_version.yaml
  # Run a pipeline, passing variables from one machine to the next
  chasm run --spawn bash --chained_vars os,kernel samples/chain_m1.yaml samples/chain_m2.yaml`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				o.spawnArgv = args[dash:]
				args = args[:dash]
				if len(o.spawnArgv) == 0 {
					return fmt.Errorf("no command given after --")
				}
			}
			connect, err := newTransport(o)
			if err != nil {
				return err
			}
			return runMachines(cmd, g, o, args, connect)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.spawn, "spawn", "s", "", "Command to run for device I/O (e.g. 'bash', 'ssh user@host')")
	f.StringVar(&o.serial, "serial", "", "Serial port for device I/O: PORT[,BAUD][,FRAMING], in any order (defaults from $CHASM_SERIAL_PARAMS, or 9600 and 8N1)")
	f.StringSliceVarP(&o.machineFiles, "machines", "m", nil, "Machine files to run in sequence (also accepted as arguments)")
	f.StringSliceVar(&o.vars, "vars", nil, "Machine variables (k1=v1,k2=v2,...)")
	f.StringArrayVar(&o.varList, "var", nil, "A machine variable (k=v); repeatable, and the value may contain commas")
	f.StringVar(&o.username, "username", os.Getenv("USER"), "Value for machine variables named 'username'")
	f.StringVar(&o.password, "password", "", "Value for machine variables named 'password' (visible to other users; prefer $CHASM_PASSWORD or --password_file)")
	f.StringVar(&o.passwordFile, "password_file", "", "File whose first line is the value for machine variables named 'password'")
	f.BoolVar(&o.noPass, "nopass", false, "Do not prompt for a password if one is needed")
	f.StringVar(&o.chainedVars, "chained_vars", "", "Comma-separated variable names to pass from each machine to the next")
	f.BoolVarP(&o.continueOnErrs, "continue_on_errs", "c", false, "Run subsequent machines after a machine does not succeed")
	f.StringSliceVarP(&o.outputs, "output", "o", nil, "Views to display on completion (events, buffer, result, vars, mermaid, raw, all)")
	f.StringSliceVar(&o.stream, "stream", nil, "Views to stream live during the run (events, buffer, all)")
	f.StringVar(&o.save, "save", "", "Save the run (each machine's history, secrets redacted) to a file, for chasm dump")
	return cmd
}

// newTransport selects the transport for the run options. Tests replace it with a fake device.
var newTransport = func(o *runOptions) (transport, error) {
	set := 0
	for _, given := range []bool{o.spawn != "", len(o.spawnArgv) > 0, o.serial != ""} {
		if given {
			set++
		}
	}
	switch {
	case set > 1:
		return nil, fmt.Errorf("--spawn, --serial and a command after -- are mutually exclusive")
	case len(o.spawnArgv) > 0:
		return spawnArgvTransport(o.spawnArgv), nil
	case o.spawn != "":
		return spawnTransport(o.spawn), nil
	case o.serial != "":
		spec, err := parseSerialSpec(o.serial, os.Getenv(serialParamsEnv))
		if err != nil {
			return nil, err
		}
		return serialTransport(spec), nil
	default:
		return nil, fmt.Errorf("one of --spawn, --serial or a command after -- must be specified")
	}
}

// splitList splits comma-separated values, trimming spaces and dropping empty entries.
func splitList(values []string) []string {
	var out []string
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

// runMachines loads, prepares and runs the machines over the transport, then renders the results.
func runMachines(cmd *cobra.Command, g *globalOptions, o *runOptions, args []string, connect transport) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	// Output is written from several goroutines (streamed buffer and events, and the summary), so
	// serialise it.
	cmd.SetOut(&lockedWriter{w: cmd.OutOrStdout()})
	viewOpts, err := parseDumpOptions(o.outputs)
	if err != nil {
		return err
	}
	stream := splitList(o.stream)
	streamEvents := slices.Contains(stream, "events") || slices.Contains(stream, "all")
	streamBuffer := slices.Contains(stream, "buffer") || slices.Contains(stream, "all")

	files := append(splitList(o.machineFiles), splitList(args)...)
	if len(files) == 0 {
		return fmt.Errorf("at least one machine file must be given, as an argument or with --machines")
	}
	var machines []*chasm.Machine
	for _, f := range files {
		pm, err := loadMachineProto(f)
		if err != nil {
			return fmt.Errorf("failed to load machine from %q: %w", f, err)
		}
		m := chasm.FromProto(pm)
		machines = append(machines, &m)
	}

	chained := make(map[string]bool)
	for _, v := range splitList([]string{o.chainedVars}) {
		chained[v] = true
	}
	if err := validateChainedVars(machines, chained); err != nil {
		return err
	}
	if err := applyVariables(cmd, machines, o); err != nil {
		return err
	}
	for _, m := range machines {
		if err := m.Build(); err != nil {
			return fmt.Errorf("machine %q failed verification: %w", m.Name, err)
		}
	}

	buf, closer, err := connect(ctx)
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer func() {
		if err := closer(); err != nil && g.verbose {
			cmd.PrintErrf("warning: transport close returned: %v\n", err)
		}
	}()

	var sw *redactingWriter
	if streamBuffer {
		sw = &redactingWriter{w: cmd.OutOrStdout()}
		buf.In = io.TeeReader(buf.In, sw)
		defer sw.Flush()
	}
	buf.Start(ctx)
	buf.Next()

	chainedValues := make(map[string]string)
	var histories []*pb.History
	allSucceeded := true
	for _, m := range machines {
		cmd.Printf("========================================\n  STARTING MACHINE [%s]\n========================================\n", m.Name)
		for k, val := range chainedValues {
			if v, ok := m.Runtime.V[k]; ok {
				v.Value = val
			}
		}
		if sw != nil {
			m := m
			sw.setSecrets(func() []string { return secretValues(machines, m) })
		}

		var listenerDone sync.WaitGroup
		if streamEvents {
			listener := m.History.GetEventListener()
			listenerDone.Add(1)
			go func() {
				defer listenerDone.Done()
				for e := range listener {
					cmd.Println(e.String())
				}
			}()
		}

		err := m.Start(ctx, buf)
		listenerDone.Wait()
		if err != nil {
			return fmt.Errorf("machine %q failed to run: %w", m.Name, err)
		}

		histories = append(histories, m.HistoryProto())

		if succeeded(m.Result) {
			for k, v := range m.Runtime.V {
				if chained[k] {
					chainedValues[k] = v.Value
				}
			}
		}
		if !succeeded(m.Result) {
			allSucceeded = false
			if !o.continueOnErrs {
				cmd.Printf("Machine %q ended with result %s. Stopping.\n", m.Name, m.Result)
				break
			}
		}
	}

	if o.save != "" {
		if err := saveRun(o.save, histories); err != nil {
			return err
		}
	}
	if err := renderHistories(cmd.OutOrStdout(), histories, viewOpts); err != nil {
		return err
	}
	if !allSucceeded {
		return &exitError{code: ExitMachineFailed, err: fmt.Errorf("not every machine succeeded")}
	}
	return nil
}

// succeeded reports whether a machine run with result r counts as successful. A machine that
// reaches End without setting a result (R_UNKNOWN) did not fail, so it counts as success, both for
// passing chained variables on and for continuing the pipeline.
func succeeded(r chasm.Result) bool {
	return r == chasm.ResultSuccess || r == chasm.ResultUnknown
}

// validateChainedVars checks that each chained variable has the same secret setting in every
// machine declaring it, and that only the first such machine gives it an initial value.
func validateChainedVars(machines []*chasm.Machine, chained map[string]bool) error {
	secretSetting := make(map[string]bool)
	seen := make(map[string]bool)
	for _, m := range machines {
		for name := range chained {
			v, ok := m.Parameters.Variables[name]
			if !ok {
				continue
			}
			if secret, ok := secretSetting[name]; ok && secret != v.Secret {
				return fmt.Errorf("chained variable %q has a different secret setting in machine %q", name, m.Name)
			}
			secretSetting[name] = v.Secret
			if seen[name] && v.Value != "" {
				return fmt.Errorf("machine %q sets an initial value for chained variable %q; only the first machine may", m.Name, name)
			}
			seen[name] = true
		}
	}
	return nil
}

// applyVariables sets variables from --username, --vars and --password (prompting if needed).
func applyVariables(cmd *cobra.Command, machines []*chasm.Machine, o *runOptions) error {
	for _, m := range machines {
		if v, ok := m.Parameters.Variables["username"]; ok && v.Value == "" {
			v.Value = o.username
		}
	}

	for _, pair := range append(splitList(o.vars), o.varList...) {
		key, val, ok := strings.Cut(pair, "=")
		if !ok {
			return fmt.Errorf("invalid variable %q: expected key=value", pair)
		}
		declared := false
		for _, m := range machines {
			if v, ok := m.Parameters.Variables[key]; ok {
				v.Value = val
				declared = true
			}
		}
		if !declared {
			return fmt.Errorf("variable %q is not declared by any machine", key)
		}
	}

	needPassword := false
	for _, m := range machines {
		if v, ok := m.Parameters.Variables["password"]; ok && v.Value == "" {
			needPassword = true
		}
	}
	pwd, err := passwordFromOptions(cmd, o)
	if err != nil {
		return err
	}
	if needPassword && pwd == "" && !o.noPass {
		if pwd, err = promptPassword(cmd); err != nil {
			return fmt.Errorf("failed to read password: %w", err)
		}
	}
	if pwd != "" {
		for _, m := range machines {
			if v, ok := m.Parameters.Variables["password"]; ok && v.Value == "" {
				v.Value = pwd
			}
		}
	}
	return nil
}

// passwordFromOptions returns the password from --password, --password_file or $CHASM_PASSWORD,
// in that order, or "" if none is set. --password is visible to other users (e.g. in ps), so its
// use is warned about.
func passwordFromOptions(cmd *cobra.Command, o *runOptions) (string, error) {
	switch {
	case o.password != "" && o.passwordFile != "":
		return "", fmt.Errorf("--password and --password_file are mutually exclusive")
	case o.password != "":
		cmd.PrintErrln("warning: --password is visible to other users (e.g. in ps and shell history); prefer $CHASM_PASSWORD or --password_file")
		return o.password, nil
	case o.passwordFile != "":
		data, err := os.ReadFile(o.passwordFile)
		if err != nil {
			return "", fmt.Errorf("failed to read --password_file: %w", err)
		}
		line, _, _ := strings.Cut(string(data), "\n")
		return strings.TrimRight(line, "\r"), nil
	default:
		return os.Getenv("CHASM_PASSWORD"), nil
	}
}

// promptPassword reads a password from the command's input: without echo if it is a terminal,
// otherwise as a line.
func promptPassword(cmd *cobra.Command) (string, error) {
	in := cmd.InOrStdin()
	cmd.PrintErr("Machine requires a password. Enter password: ")
	defer cmd.PrintErrln()
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		b, err := term.ReadPassword(int(f.Fd()))
		return string(b), err
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// secretValues returns the values of secret variables relevant while machine m runs: every
// machine's declared secret values, and m's current values (including those set during the run).
// Longest first, so that a secret containing another is redacted whole.
func secretValues(machines []*chasm.Machine, m *chasm.Machine) []string {
	set := make(map[string]bool)
	for _, mach := range machines {
		for _, v := range mach.Parameters.Variables {
			if v.Secret && v.Value != "" {
				set[v.Value] = true
			}
		}
	}
	for _, v := range m.SecretValues() {
		set[v] = true
	}
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

// redactingWriter writes device output to w with secret values replaced. A secret may be split
// across writes, so output that ends with the start of a secret is held back until the next
// write (or Flush) shows whether the secret follows.
type redactingWriter struct {
	w       io.Writer
	mu      sync.Mutex
	secrets func() []string
	pending string
}

// setSecrets sets the function returning the current secret values, longest first.
func (r *redactingWriter) setSecrets(secrets func() []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.secrets = secrets
}

func (r *redactingWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var secrets []string
	if r.secrets != nil {
		secrets = r.secrets()
	}
	s := r.pending + string(p)
	for _, secret := range secrets {
		s = strings.ReplaceAll(s, secret, redacted)
	}
	hold := heldBack(s, secrets)
	r.pending = s[len(s)-hold:]
	if _, err := io.WriteString(r.w, s[:len(s)-hold]); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush writes any output held back by Write.
func (r *redactingWriter) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := io.WriteString(r.w, r.pending)
	r.pending = ""
	return err
}

// heldBack returns the length of the longest suffix of s that is a proper prefix of a secret.
func heldBack(s string, secrets []string) int {
	longest := 0
	for _, secret := range secrets {
		for n := min(len(secret)-1, len(s)); n > longest; n-- {
			if strings.HasSuffix(s, secret[:n]) {
				longest = n
				break
			}
		}
	}
	return longest
}

// lockedWriter serialises writes to w.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
