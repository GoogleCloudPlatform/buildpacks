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

package lib

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	bpt "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	bmd "github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
	"github.com/google/go-cmp/cmp"
	"github.com/buildpacks/libcnb/v2"
)

func TestDetect(t *testing.T) {
	testCases := []struct {
		name  string
		envs  []string
		files map[string]string
		want  int
	}{
		{
			name: "with_lock",
			files: map[string]string{
				"index.js":     "",
				"package.json": "",
				"bun.lock":     "",
			},
			envs: []string{},
			want: 0,
		},
		{
			name: "with_lockb",
			files: map[string]string{
				"index.js":     "",
				"package.json": "",
				"bun.lockb":    "",
			},
			envs: []string{},
			want: 0,
		},
		{
			name: "package_no_lock",
			files: map[string]string{
				"index.js":     "",
				"package.json": "",
			},
			envs: []string{
				env.PackageManager + "=bun",
			},
			want: 0,
		},
		{
			name: "without_package",
			files: map[string]string{
				"index.js": "",
			},
			want: 100,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			bpt.TestDetect(t, DetectFn, tc.name, tc.files, tc.envs, tc.want)
		})
	}
}

func TestBuild(t *testing.T) {
	originalInstallBun := installBun
	defer func() { installBun = originalInstallBun }()
	installBun = func(ctx *gcp.Context, pjs *nodejs.PackageJSON) error {
		return nil
	}
	testCases := []struct {
		name              string
		app               string
		envs              []string
		opts              []bpt.Option
		mocks             []*mockprocess.Mock
		wantExitCode      int
		wantCommands      []string
		doNotWantCommands []string
		wantLogSubstring  string
		files             map[string]string
	}{
		{
			name: "bun.lockb_exists_frozen_lockfile",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^bun install --frozen-lockfile`, mockprocess.WithExitCode(0)),
			},
			files: map[string]string{
				"package.json": "{}",
				"bun.lockb":    "binary-content",
			},
			wantCommands: []string{
				"bun install --frozen-lockfile",
			},
		},
		{
			name: "bun.lock_exists_frozen_lockfile",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^bun install --frozen-lockfile`, mockprocess.WithExitCode(0)),
			},
			files: map[string]string{
				"package.json": "{}",
				"bun.lock":     "lock-content",
			},
			wantCommands: []string{
				"bun install --frozen-lockfile",
			},
		},
		{
			name: "no_lockfile",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^bun install`, mockprocess.WithExitCode(0)),
			},
			files: map[string]string{
				"package.json": "{}",
			},
			wantCommands: []string{
				"bun install",
			},
			doNotWantCommands: []string{
				"bun install --frozen-lockfile",
			},
		},
		{
			name: "monorepo_turbo_present_runs_turbo",
			envs: []string{
				nodejs.EnvWebFrameworks + "=true",
				"X_GOOGLE_RELEASE_TRACK=ALPHA",
				nodejs.EnvWebAdapterActive + "=true",
				nodejs.EnvMonorepoCommand + "=turbo",
				nodejs.EnvMonorepoProject + "=web",
				nodejs.EnvMonorepoBuildArgs + "=--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^bun install --frozen-lockfile`, mockprocess.WithExitCode(0)),
				mockprocess.New(`^node_modules/.bin/turbo run build --filter=web --env-mode=loose`, mockprocess.WithExitCode(0)),
			},
			files: map[string]string{
				"package.json":            `{"scripts":{"build":"turbo run build"}}`,
				"bun.lock":                "lock-content",
				"node_modules/.bin/turbo": "",
			},
			wantCommands: []string{
				"bun install --frozen-lockfile",
				"node_modules/.bin/turbo run build --filter=web --env-mode=loose",
			},
			doNotWantCommands: []string{
				"bun run build",
			},
		},
		{
			name: "monorepo_turbo_missing_falls_back_to_root_build",
			envs: []string{
				nodejs.EnvWebFrameworks + "=true",
				"X_GOOGLE_RELEASE_TRACK=ALPHA",
				nodejs.EnvWebAdapterActive + "=true",
				nodejs.EnvMonorepoCommand + "=turbo",
				nodejs.EnvMonorepoProject + "=web",
				nodejs.EnvMonorepoBuildArgs + "=--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^bun install --frozen-lockfile`, mockprocess.WithExitCode(0)),
				mockprocess.New(`^bun run build`, mockprocess.WithExitCode(0)),
			},
			files: map[string]string{
				"package.json": `{"scripts":{"build":"bunx turbo run build"}}`,
				"bun.lock":     "lock-content",
			},
			wantCommands: []string{
				"bun install --frozen-lockfile",
				"bun run build",
			},
			doNotWantCommands: []string{
				"node_modules/.bin/turbo run build",
			},
			wantLogSubstring: `falling back to root build script "bun run build"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			opts := []bpt.Option{
				bpt.WithTestName(tc.name),
				bpt.WithApp(tc.app),
				bpt.WithEnvs(tc.envs...),
				bpt.WithExecMocks(tc.mocks...),
				bpt.WithFiles(tc.files),
			}
			opts = append(opts, tc.opts...)
			result, err := bpt.RunBuild(t, BuildFn, opts...)
			if err != nil && tc.wantExitCode == 0 {
				t.Fatalf("error running build: %v, logs: %s", err, result.Output)
			}

			if result.ExitCode != tc.wantExitCode {
				t.Errorf("build exit code mismatch, got: %d, want: %d", result.ExitCode, tc.wantExitCode)
			}

			for _, cmd := range tc.wantCommands {
				if !result.CommandExecuted(cmd) {
					t.Errorf("expected command %q to be executed, but it was not, build output: %s", cmd, result.Output)
				}
			}

			for _, cmd := range tc.doNotWantCommands {
				if result.CommandExecuted(cmd) {
					t.Errorf("expected command %q not to be executed, but it was, build output: %s", cmd, result.Output)
				}
			}

			if tc.wantLogSubstring != "" && !strings.Contains(result.Output, tc.wantLogSubstring) {
				t.Errorf("%s: build output = %q, want substring %q", tc.name, result.Output, tc.wantLogSubstring)
			}
		})
	}
}

func TestBuildNextJSFrameworkMetadata(t *testing.T) {
	originalInstallBun := installBun
	t.Cleanup(func() { installBun = originalInstallBun })
	installBun = func(ctx *gcp.Context, pjs *nodejs.PackageJSON) error {
		return nil
	}

	testCases := []struct {
		name          string
		packageJSON   string
		buildExitCode int
		wantErr       bool
		wantMetadata  map[bmd.MetadataID]bmd.MetadataValue
	}{
		{
			name:         "nextjs_success",
			packageJSON:  `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.PackageManager: "bun", bmd.FrameworkName: "nextjs"},
		},
		{
			name:          "nextjs_build_failure_retains_framework_name",
			packageJSON:   `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			buildExitCode: 1,
			wantErr:       true,
			wantMetadata:  map[bmd.MetadataID]bmd.MetadataValue{bmd.PackageManager: "bun", bmd.FrameworkName: "nextjs"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			bmd.Reset()
			t.Cleanup(bmd.Reset)

			appDir, bpDir, layersDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			for p, c := range map[string]string{
				filepath.Join(homeDir, ".npmrc"):      "",
				filepath.Join(appDir, "package.json"): tc.packageJSON,
				filepath.Join(appDir, "bun.lock"):     "{}",
			} {
				if err := os.WriteFile(p, []byte(c), 0644); err != nil {
					t.Fatalf("%s: os.WriteFile(%q) failed: %v", tc.name, p, err)
				}
			}
			t.Setenv("HOME", homeDir)

			eCmd, err := mockprocess.NewExecCmd(
				mockprocess.New(`^bun install.*`, mockprocess.WithExitCode(0)),
				mockprocess.New(`^bun run build$`, mockprocess.WithExitCode(tc.buildExitCode)),
			)
			if err != nil {
				t.Fatalf("%s: mockprocess.NewExecCmd() failed: %v", tc.name, err)
			}
			origWd, err := os.Getwd()
			if err != nil {
				t.Fatalf("%s: os.Getwd() failed: %v", tc.name, err)
			}
			if err := os.Chdir(appDir); err != nil {
				t.Fatalf("%s: os.Chdir(%q) failed: %v", tc.name, appDir, err)
			}
			t.Cleanup(func() { _ = os.Chdir(origWd) })

			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(appDir),
				gcp.WithBuildpackRoot(bpDir),
				gcp.WithBuildContext(libcnb.BuildContext{Layers: libcnb.Layers{Path: layersDir}}),
				gcp.WithExecCmd(eCmd),
			)
			if err := BuildFn(ctx); (err != nil) != tc.wantErr {
				t.Fatalf("%s: BuildFn() err = %v, wantErr = %v", tc.name, err, tc.wantErr)
			}

			got := map[bmd.MetadataID]bmd.MetadataValue{}
			bmd.GlobalBuilderMetadata().ForEachValue(func(id bmd.MetadataID, v bmd.MetadataValue) {
				got[id] = v
			})
			if diff := cmp.Diff(tc.wantMetadata, got); diff != "" {
				t.Errorf("%s: BuildFn() metadata diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}
