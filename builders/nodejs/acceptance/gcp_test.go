// Copyright 2022 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package acceptance_test

import (
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/internal/acceptance"
)

const (
	entrypoint       = "google.config.entrypoint"
	nodeFF           = "google.nodejs.functions-framework"
	nodeNPM          = "google.nodejs.npm"
	nodeRuntime      = "google.nodejs.runtime"
	nodeYarn         = "google.nodejs.yarn"
	nodePNPM         = "google.nodejs.pnpm"
	nodeBun          = "google.nodejs.bun"
	nodeWebTurborepo = "google.nodejs.webturborepo"
	nodeWebNx        = "google.nodejs.webnx"
	nodeWebNextJS    = "google.nodejs.webnextjs"
	nodeWebBundle    = "google.nodejs.webbundle"
)

func init() {
	acceptance.DefineFlags()
}

func TestAcceptance(t *testing.T) {
	imageCtx, cleanup := acceptance.ProvisionImages(t)
	t.Cleanup(cleanup)

	testCases := []acceptance.Test{
		{
			Name:            "simple application",
			App:             "simple",
			MustUse:         []string{nodeRuntime, nodeNPM},
			MustNotUse:      []string{nodeWebTurborepo, nodeWebNx, nodeWebNextJS, nodeWebBundle},
			EnableCacheTest: true,
		},
		{
			Name:                "Dev mode",
			App:                 "simple",
			Env:                 []string{"GOOGLE_DEVMODE=1"},
			MustUse:             []string{nodeRuntime, nodeNPM},
			FilesMustExist:      []string{"/workspace/server.js"},
			MustRebuildOnChange: "/workspace/server.js",
		},
		{
			Name:    "simple application (custom entrypoint)",
			App:     "custom_entrypoint",
			Env:     []string{"GOOGLE_ENTRYPOINT=node custom.js"},
			MustUse: []string{nodeRuntime, nodeNPM, entrypoint},
		},
		{
			Name:       "yarn",
			App:        "yarn",
			MustUse:    []string{nodeRuntime, nodeYarn},
			MustNotUse: []string{nodeNPM},
		},
		{
			Name:       "yarn (Dev Mode)",
			App:        "yarn",
			Env:        []string{"GOOGLE_DEVMODE=1"},
			MustUse:    []string{nodeRuntime, nodeYarn},
			MustNotUse: []string{nodeNPM},
		},
		{
			Name:       "pnpm",
			App:        "pnpm",
			MustUse:    []string{nodeRuntime, nodePNPM},
			MustNotUse: []string{nodeNPM, nodeYarn},
		},
		// TODO (mattrobertson) update this to key off of the npm version
		// instead of the Node.js version.
		// {
		// 	// Test installs a specific version of node and only needs to be run with a single version
		// 	VersionInclusionConstraint: "12",
		// 	Test: acceptance.Test{
		// 		Name:    "runtime version with npm install",
		// 		App:     "simple",
		// 		Path:    "/version?want=12.13.0",
		// 		Env:     []string{"GOOGLE_RUNTIME_VERSION=12.13.0"},
		// 		MustUse: []string{nodeRuntime, nodeNPM},
		// 	},
		// },
		{
			Name: "runtime version with npm ci",
			// Test installs a specific version of node and only needs to be run with a single version
			VersionInclusionConstraint: "12",
			App:                        "simple",
			Path:                       "/version?want=16.16.0",
			Env:                        []string{"GOOGLE_RUNTIME_VERSION=16.16.0"},
			MustUse:                    []string{nodeRuntime, nodeNPM},
		},
		{
			Name:       "without package.json",
			App:        "no_package",
			Env:        []string{"GOOGLE_ENTRYPOINT=node server.js"},
			MustUse:    []string{nodeRuntime},
			MustNotUse: []string{nodeNPM, nodeYarn},
		},
		{
			Name:                       "without_package.json_ts",
			App:                        "no_package_ts",
			VersionInclusionConstraint: ">= 24.0.0",
			Env:                        []string{"GOOGLE_ENTRYPOINT=node server.ts"},
			MustUse:                    []string{nodeRuntime},
			MustNotUse:                 []string{nodeNPM, nodeYarn},
		},
		{
			Name: "NPM version specified",
			// npm@8 requires nodejs@12+
			VersionInclusionConstraint: ">= 12.0.0",
			App:                        "npm_version_specified",
			MustOutput:                 []string{"npm --version\n\n8.3.1"},
			Path:                       "/version?want=8.3.1",
		},
		{
			Name: "old NPM version specified",
			// npm@5 requires nodejs@8
			VersionInclusionConstraint: "8",
			App:                        "old_npm_version_specified",
			Path:                       "/version?want=5.5.1",
			MustUse:                    []string{nodeRuntime, nodeNPM},
			MustOutput:                 []string{"npm --version\n\n5.5.1"},
		},
		{
			SkipPreReleaseVersions: true,
			Name:                   "Native extensions",
			App:                    "native_extensions",
			Env:                    []string{"GOOGLE_ENTRYPOINT=node hello.js"},
			MustUse:                []string{nodeRuntime, nodeNPM, entrypoint},
			SkipStacks:             []string{"google.min.22"},
		},
		{
			Name:                       "nextjs",
			App:                        "nextjs",
			MustUse:                    []string{nodeRuntime, nodeNPM},
			MustNotUse:                 []string{nodeWebTurborepo, nodeWebNx, nodeWebNextJS, nodeWebBundle},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "bun_lock",
			App:                        "bun_lock",
			MustUse:                    []string{nodeBun},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "bun_engine",
			App:                        "bun_engine",
			Env:                        []string{"X_GOOGLE_RELEASE_TRACK=BETA", "GOOGLE_PACKAGE_MANAGER=bun"},
			MustUse:                    []string{nodeBun},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "bun_lockb",
			App:                        "bun_lockb",
			MustUse:                    []string{nodeBun},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "simple_no_lock_bun",
			App:                        "simple_no_lock",
			Env:                        []string{"GOOGLE_PACKAGE_MANAGER=bun"},
			MustUse:                    []string{nodeBun},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "simple_no_lock_pnpm",
			App:                        "simple_no_lock",
			Env:                        []string{"GOOGLE_PACKAGE_MANAGER=pnpm"},
			MustUse:                    []string{nodePNPM},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "simple_no_lock_yarn",
			App:                        "simple_no_lock",
			Env:                        []string{"GOOGLE_PACKAGE_MANAGER=yarn"},
			MustUse:                    []string{nodeYarn},
			VersionInclusionConstraint: ">= 20.0.0",
		},
		{
			Name:                       "simple_no_lock_default_npm",
			App:                        "simple_no_lock",
			MustUse:                    []string{nodeNPM},
			VersionInclusionConstraint: ">= 20.0.0",
		},
	}

	for _, tc := range acceptance.FilterTests(t, imageCtx, testCases) {
		tc := tc
		t.Run(tc.Name, func(t *testing.T) {
			// Running these tests in parallel causes the server to run out of disk space.
			// t.Parallel()
			acceptance.TestApp(t, imageCtx, tc)
		})
	}
}

func TestFailures(t *testing.T) {
	imageCtx, cleanup := acceptance.ProvisionImages(t)
	t.Cleanup(cleanup)

	testCases := []acceptance.FailureTest{
		{
			Name: "bad runtime version",
			// Test has no version specific characteristics and should act the same across all versions
			VersionInclusionConstraint: "12",
			App:                        "simple",
			Env:                        []string{"GOOGLE_RUNTIME_VERSION=BAD_NEWS_BEARS"},
			MustMatch:                  "invalid Node.js version specified",
		},
	}

	for _, tc := range acceptance.FilterFailureTests(t, testCases) {
		tc := tc
		t.Run(tc.Name, func(t *testing.T) {
			// Running these tests in parallel causes the server to run out of disk space.
			// t.Parallel()
			acceptance.TestBuildFailure(t, imageCtx, tc)
		})
	}
}
