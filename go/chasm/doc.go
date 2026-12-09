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

// Package chasm implements the CHASM state machine.
//
// CHASM executes arbitrary state machines against io.ReaderWriter types
// with the goal of automating command line interfaces. This is similar to
// using expect(1) however by basing automation on a state machine, we gain
// a number of benefits.
//
// 1) Easily visualise the automation as a directed graph.
// 2) Trace and debug the automation by observing states and changes.
// 3) Define state machines via text/configuration, not code.
// 4) Discourage the use of hacks through messy code.
//
// # Time
//
// A Machine and its Buffer read time through a Clock. By default this is the real clock. Set the
// Clock field of both to a virtual clock, such as chasmtest.FakeClock, to test timing behaviour
// (timeouts, sleeps, buffer chunk aggregation) deterministically and without real-time waits.
package chasm
