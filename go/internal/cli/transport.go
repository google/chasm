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
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"

	"github.com/creack/pty"

	"github.com/google/chasm/go/chasm"
)

// transport connects a Buffer to a device or process. The returned closer releases it.
type transport func(ctx context.Context) (*chasm.Buffer, func() error, error)

// spawnTransport runs command (split on whitespace) on a new pseudo-terminal.
func spawnTransport(command string) transport {
	return spawnArgvTransport(strings.Fields(command))
}

// spawnArgvTransport runs the command argv[0] with arguments argv[1:] on a new pseudo-terminal.
func spawnArgvTransport(argv []string) transport {
	return func(ctx context.Context) (*chasm.Buffer, func() error, error) {
		if len(argv) == 0 {
			return nil, nil, fmt.Errorf("empty command")
		}
		ctx, cancel := context.WithCancel(ctx)
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		f, err := pty.Start(cmd)
		if err != nil {
			cancel()
			return nil, nil, err
		}
		buf := &chasm.Buffer{In: eofOnEIO{f}, Out: f}
		return buf, func() error {
			cancel()
			f.Close()
			return cmd.Wait()
		}, nil
	}
}

// eofOnEIO reports EIO from a pseudo-terminal as io.EOF. On Linux, reading the controlling side
// of a pseudo-terminal returns EIO once the spawned process has exited and closed its side; for
// a machine, that is the end of the stream (S_EOF), not an error (S_ERROR).
type eofOnEIO struct {
	r io.Reader
}

func (e eofOnEIO) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, syscall.EIO) {
		err = io.EOF
	}
	return n, err
}
