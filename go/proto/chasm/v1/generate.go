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

package chasmpb

// Regenerate chasm.pb.go from the schema in spec/proto. Requires protoc and
// protoc-gen-go on PATH. Alternatively, run `buf generate` from the repository
// root.
//go:generate protoc -I ../../../../spec/proto --go_out=../../.. --go_opt=module=github.com/google/chasm/go ../../../../spec/proto/chasm/v1/chasm.proto
