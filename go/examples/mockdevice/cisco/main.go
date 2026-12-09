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

// Package main implements a mock Cisco device for testing Chasm.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

func main() {
	reader := bufio.NewReader(os.Stdin)

	// 1. Username
	fmt.Print("Username: ")
	username, _ := reader.ReadString('\n')
	username = strings.TrimSpace(username)

	// 2. Password
	fmt.Print("Password: ")
	password, _ := reader.ReadString('\n')
	password = strings.TrimSpace(password)

	// Accept any login for simplicity
	_ = username
	_ = password

	// 3. User Prompt
	fmt.Print("router> ")
	inEnable := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)

		switch line {
		case "enable":
			fmt.Print("Password: ")
			enablePwd, _ := reader.ReadString('\n')
			_ = enablePwd
			inEnable = true
			fmt.Print("router# ")
		case "show version":
			if inEnable {
				fmt.Println(`Cisco IOS Software, C2960 Software (C2960-LANBASEK9-M), Version 15.0(2)SE4, RELEASE SOFTWARE (fc1)
Technical Support: http://www.cisco.com/techsupport
Copyright (c) 1986-2013 by Cisco Systems, Inc.
Compiled Wed 26-Jun-13 02:49 by prod_rel_team

ROM: Bootstrap program is 12.2(44)SE5
System bootstrap, Version 12.2(44)SE5, RELEASE SOFTWARE (fc1)

router uptime is 2 weeks, 3 days, 5 hours, 32 minutes
System returned to ROM by power-on
System image file is "flash:/c2960-lanbasek9-mz.150-2.SE4.bin"

cisco WS-C2960-24TT-L (PowerPC376) processor with 65536K bytes of memory.
Processor board ID FOC1437W1YY
Last reset from power-on
1 Virtual Ethernet interface
24 FastEthernet interfaces
2 Gigabit Ethernet interfaces
The password-recovery mechanism is enabled.

64K bytes of flash-simulated non-volatile configuration memory.
Base ethernet MAC Address       : 00:27:0D:3F:8A:80
Motherboard assembly number     : 73-9837-08
Power supply part number        : 341-0097-02
Motherboard serial number       : FOC143505X3
Model revision number           : B0
Motherboard revision number     : A0
Model number                    : WS-C2960-24TT-L
System serial number            : FOC1437W1YY

Configuration register is 0xF`)
				fmt.Print("router# ")
			} else {
				fmt.Println("% Invalid input detected at '^' marker.")
				fmt.Print("router> ")
			}
		case "exit":
			return
		default:
			if inEnable {
				fmt.Print("router# ")
			} else {
				fmt.Print("router> ")
			}
		}
	}
}
