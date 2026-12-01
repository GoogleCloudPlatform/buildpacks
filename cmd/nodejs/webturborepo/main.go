// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// The webturborepo command implements the google.nodejs.webturborepo buildpack.
// It configures Turborepo monorepo builds for Cloud Run web apps.
package main

import (
	"github.com/GoogleCloudPlatform/buildpacks/cmd/nodejs/webturborepo/lib"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
)

func main() {
	gcpbuildpack.Main(lib.DetectFn, lib.BuildFn)
}
