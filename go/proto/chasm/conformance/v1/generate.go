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

package conformancepb

// Regenerate conformance.pb.go from the schema in spec/conformance/proto. Requires protoc and
// protoc-gen-go on PATH. Alternatively, run `buf generate` from the repository root.
//go:generate protoc -I ../../../../../spec/proto -I ../../../../../spec/conformance/proto --go_out=../../../.. --go_opt=module=github.com/google/chasm/go ../../../../../spec/conformance/proto/chasm/conformance/v1/conformance.proto
