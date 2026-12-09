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

// Package main implements a mock flaky device for testing Chasm resilience.
package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"time"
)

func main() {
	// Global math/rand is auto-seeded in Go 1.20+

	fmt.Println("Hello, I am flaky.")

	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)

		if line == "ping" {
			r := rand.Intn(100)
			switch {
			case r < 50:
				// 50% chance: reply pong
				fmt.Println("pong")
			case r < 75:
				// 25% chance: sleep (timeout)
				time.Sleep(5 * time.Second)
				fmt.Println("delayed pong")
			default:
				// 25% chance: exit (EOF)
				return
			}
		} else if line == "exit" {
			return
		} else {
			fmt.Println("unknown command")
		}
	}
}
