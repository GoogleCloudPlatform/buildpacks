// Copyright 2020 Google LLC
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
	"bytes"
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	buildpacktest "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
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
		files map[string]string
		want  int
	}{
		{
			name: "without package without pnpm",
			files: map[string]string{
				"index.js": "",
			},
			want: 100,
		},
		{
			name: "with package without pnpm",
			files: map[string]string{
				"index.js":     "",
				"package.json": "",
			},
			want: 100,
		},
		{
			name: "without package with pnpm",
			files: map[string]string{
				"index.js":       "",
				"pnpm-lock.yaml": "",
			},
			want: 100,
		},
		{
			name: "with pnpm and package",
			files: map[string]string{
				"index.js":       "",
				"pnpm-lock.yaml": "",
				"package.json":   "",
			},
			want: 0,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buildpacktest.TestDetect(t, DetectFn, tc.name, tc.files, []string{}, tc.want)
		})
	}
}

func TestPnpmInstallModulesMonorepoFallback(t *testing.T) {
	testCases := []struct {
		name             string
		pkgJSON          string
		files            map[string]string
		envs             map[string]string
		mocks            []*mockprocess.Mock
		wantLogSubstring string
	}{
		{
			name:    "turbo_bin_present_runs_turbo",
			pkgJSON: `{"scripts":{"build":"turbo run build"}}`,
			files:   map[string]string{"node_modules/.bin/turbo": ""},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "turbo",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^pnpm install$`, mockprocess.WithStdout("installed")),
				mockprocess.New(`^node_modules/.bin/turbo run build --filter=web --env-mode=loose$`, mockprocess.WithStdout("built")),
			},
		},
		{
			name:    "turbo_bin_missing_falls_back_to_root_build",
			pkgJSON: `{"scripts":{"build":"pnpm dlx turbo run build"}}`,
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "turbo",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^pnpm install$`, mockprocess.WithStdout("installed")),
				mockprocess.New(`^pnpm run build$`, mockprocess.WithStdout("built")),
			},
			wantLogSubstring: `falling back to root build script "pnpm run build"`,
		},
		{
			name:    "nx_bin_missing_with_production_env_and_no_root_build_skips_build",
			pkgJSON: `{"name":"monorepo"}`,
			envs: map[string]string{
				nodejs.EnvNodeEnv:           nodejs.EnvProduction,
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "nx",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--project=web",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^pnpm install --prod$`, mockprocess.WithStdout("installed")),
			},
			wantLogSubstring: "root package.json has no build script; skipping build",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			appDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(tc.pkgJSON), 0644); err != nil {
				t.Fatalf("os.WriteFile(package.json) failed: %v", err)
			}
			for rel, content := range tc.files {
				full := filepath.Join(appDir, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
					t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(full), err)
				}
				if err := os.WriteFile(full, []byte(content), 0644); err != nil {
					t.Fatalf("os.WriteFile(%q) failed: %v", full, err)
				}
			}

			execCmd, err := mockprocess.NewExecCmd(tc.mocks...)
			if err != nil {
				t.Fatalf("mockprocess.NewExecCmd() failed: %v", err)
			}

			origWorkDir, err := os.Getwd()
			if err != nil {
				t.Fatalf("os.Getwd() failed: %v", err)
			}
			if err := os.Chdir(appDir); err != nil {
				t.Fatalf("os.Chdir(%q) failed: %v", appDir, err)
			}
			t.Cleanup(func() {
				_ = os.Chdir(origWorkDir)
			})

			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			var pkgJSON nodejs.PackageJSON
			if err := json.Unmarshal([]byte(tc.pkgJSON), &pkgJSON); err != nil {
				t.Fatalf("json.Unmarshal(package.json) failed: %v", err)
			}

			var logBuf bytes.Buffer
			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(appDir),
				gcp.WithExecCmd(execCmd),
				gcp.WithLogger(log.New(&logBuf, "", 0)),
			)
			if err := pnpmInstallModules(ctx, &pkgJSON); err != nil {
				t.Fatalf("%s: pnpmInstallModules() unexpected error: %v", tc.name, err)
			}
			if tc.wantLogSubstring != "" && !strings.Contains(logBuf.String(), tc.wantLogSubstring) {
				t.Errorf("%s: logs = %q, want substring %q", tc.name, logBuf.String(), tc.wantLogSubstring)
			}
		})
	}
}

func TestPNPMInstallModulesPruning(t *testing.T) {
	const (
		rootBuildPkgJSON = `{"name":"app","scripts":{"build":"next build"},"devDependencies":{"typescript":"^5.7.0"}}`
		webPkgJSON       = `{"name":"web","scripts":{"build":"next build"},"dependencies":{"next":"16.4.3"}}`
		workspaceYAML    = "packages:\n  - \"apps/*\"\n  - \"packages/*\"\n"
	)
	webAdapterEnvs := map[string]string{
		nodejs.EnvWebFrameworks:    "true",
		env.ReleaseTrack:           "ALPHA",
		nodejs.EnvWebAdapterActive: "true",
	}

	testCases := []struct {
		name     string
		files    map[string]string
		envs     map[string]string
		wantCmds []string
	}{
		{
			name: "pnpm_workspace_with_web_adapter_and_buildable_skips_prune",
			files: map[string]string{
				"package.json":          `{"name":"ws-pnpm","private":true,"devDependencies":{"typescript":"^5.7.0"}}`,
				"pnpm-workspace.yaml":   workspaceYAML,
				"apps/web/package.json": webPkgJSON,
			},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:    "true",
				env.ReleaseTrack:           "ALPHA",
				nodejs.EnvWebAdapterActive: "true",
				env.Buildable:              "apps/web",
			},
			wantCmds: []string{"pnpm install", "pnpm --filter ./apps/web run build"},
		},
		{
			name: "pnpm_turbo_workspace_with_web_adapter_skips_prune",
			files: map[string]string{
				"package.json":          `{"name":"monorepo-pnpm-turbo","private":true,"scripts":{"build":"turbo run build"},"devDependencies":{"turbo":"^2.0.0"}}`,
				"pnpm-workspace.yaml":   workspaceYAML,
				"turbo.json":            `{"tasks":{"build":{}}}`,
				"apps/web/package.json": webPkgJSON,
			},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:    "true",
				env.ReleaseTrack:           "ALPHA",
				nodejs.EnvWebAdapterActive: "true",
				env.Buildable:              "apps/web",
			},
			wantCmds: []string{"pnpm install", "pnpm run build"},
		},
		{
			name: "pnpm_turbo_workspace_with_monorepo_command_skips_prune",
			files: map[string]string{
				"package.json":            `{"name":"monorepo-pnpm-turbo","private":true,"devDependencies":{"turbo":"^2.0.0"}}`,
				"pnpm-workspace.yaml":     workspaceYAML,
				"turbo.json":              `{"tasks":{"build":{}}}`,
				"apps/web/package.json":   webPkgJSON,
				"node_modules/.bin/turbo": "#!/bin/sh\n",
			},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				env.ReleaseTrack:            "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "turbo",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--filter=web,--env-mode=loose",
				env.Buildable:               "apps/web",
			},
			wantCmds: []string{"pnpm install", "node_modules/.bin/turbo run build --filter=web --env-mode=loose"},
		},
		{
			name: "pnpm_workspace_root_app_with_web_adapter_skips_prune",
			files: map[string]string{
				"package.json":        rootBuildPkgJSON,
				"pnpm-workspace.yaml": "packages:\n  - \"packages/*\"\n",
			},
			envs:     webAdapterEnvs,
			wantCmds: []string{"pnpm install", "pnpm run build"},
		},
		{
			name: "pnpm_workspace_malformed_yaml_with_web_adapter_skips_prune",
			files: map[string]string{
				"package.json":        rootBuildPkgJSON,
				"pnpm-workspace.yaml": "packages: [unclosed\n",
			},
			envs:     webAdapterEnvs,
			wantCmds: []string{"pnpm install", "pnpm run build"},
		},
		{
			name:     "single_package_pnpm_with_web_adapter_still_prunes",
			files:    map[string]string{"package.json": rootBuildPkgJSON},
			envs:     webAdapterEnvs,
			wantCmds: []string{"pnpm install", "pnpm run build", "pnpm prune --prod"},
		},
		{
			name: "single_package_pnpm_with_config_only_workspace_yaml_still_prunes",
			files: map[string]string{
				"package.json":        rootBuildPkgJSON,
				"pnpm-workspace.yaml": "onlyBuiltDependencies:\n  - esbuild\n",
			},
			envs:     webAdapterEnvs,
			wantCmds: []string{"pnpm install", "pnpm run build", "pnpm prune --prod"},
		},
		{
			name: "pnpm_workspace_with_web_frameworks_disabled_still_prunes",
			files: map[string]string{
				"package.json":        rootBuildPkgJSON,
				"pnpm-workspace.yaml": workspaceYAML,
			},
			envs:     map[string]string{nodejs.EnvWebFrameworks: "", nodejs.EnvWebAdapterActive: "true"},
			wantCmds: []string{"pnpm install", "pnpm run build", "pnpm prune --prod"},
		},
		{
			name: "pnpm_workspace_with_web_adapter_inactive_still_prunes",
			files: map[string]string{
				"package.json":        rootBuildPkgJSON,
				"pnpm-workspace.yaml": workspaceYAML,
			},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:    "true",
				env.ReleaseTrack:           "ALPHA",
				nodejs.EnvWebAdapterActive: "",
			},
			wantCmds: []string{"pnpm install", "pnpm run build", "pnpm prune --prod"},
		},
		{
			name:  "single_package_pnpm_with_explicit_node_env_skips_prune",
			files: map[string]string{"package.json": rootBuildPkgJSON},
			envs: map[string]string{
				nodejs.EnvNodeEnv:          nodejs.EnvDevelopment,
				nodejs.EnvWebFrameworks:    "true",
				env.ReleaseTrack:           "ALPHA",
				nodejs.EnvWebAdapterActive: "true",
			},
			wantCmds: []string{"pnpm install", "pnpm run build"},
		},
		{
			name:     "pnpm_app_on_fah_skips_prune",
			files:    map[string]string{"package.json": rootBuildPkgJSON},
			envs:     map[string]string{env.XGoogleTargetPlatform: env.TargetPlatformFAH},
			wantCmds: []string{"pnpm install", "pnpm run build"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			appDir := t.TempDir()
			for rel, content := range tc.files {
				full := filepath.Join(appDir, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
					t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(full), err)
				}
				if err := os.WriteFile(full, []byte(content), 0644); err != nil {
					t.Fatalf("os.WriteFile(%q) failed: %v", full, err)
				}
			}

			origWorkDir, err := os.Getwd()
			if err != nil {
				t.Fatalf("os.Getwd() failed: %v", err)
			}
			if err := os.Chdir(appDir); err != nil {
				t.Fatalf("os.Chdir(%q) failed: %v", appDir, err)
			}
			t.Cleanup(func() { _ = os.Chdir(origWorkDir) })

			for _, key := range []string{
				nodejs.EnvNodeEnv, nodejs.EnvWebFrameworks, nodejs.EnvWebAdapterActive,
				nodejs.EnvMonorepoCommand, nodejs.EnvMonorepoProject, nodejs.EnvMonorepoBuildArgs,
				nodejs.AppHostingBuildEnv, nodejs.GoogleNodeRunScriptsEnv,
				env.ReleaseTrack, env.XGoogleTargetPlatform, env.Buildable,
				// Cleared directly because WebFrameworksEnabled still checks
				// GOOGLE_DEVMODE, while env.DevMode is deprecated.
				"GOOGLE_DEVMODE", env.DevSync, env.XGoogleDevSyncActivated,
			} {
				unsetEnvForTest(t, key)
			}
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			var gotCmds []string
			execCmd := func(name string, args ...string) *exec.Cmd {
				gotCmds = append(gotCmds, strings.Join(append([]string{name}, args...), " "))
				return exec.Command("true")
			}

			ctx := gcp.NewContext(gcp.WithApplicationRoot(appDir), gcp.WithExecCmd(execCmd))
			pjs, err := nodejs.ReadPackageJSONIfExists(appDir)
			if err != nil {
				t.Fatalf("ReadPackageJSONIfExists(%q) failed: %v", appDir, err)
			}
			if err := pnpmInstallModules(ctx, pjs); err != nil {
				t.Fatalf("pnpmInstallModules() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantCmds, gotCmds); diff != "" {
				t.Errorf("pnpmInstallModules() executed commands mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	if val, ok := os.LookupEnv(key); ok {
		t.Cleanup(func() {
			_ = os.Setenv(key, val)
		})
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("os.Unsetenv(%q) failed: %v", key, err)
		}
	}
}

func TestBuildNextJSFrameworkMetadata(t *testing.T) {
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
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.PackageManager: "pnpm", bmd.FrameworkName: "nextjs"},
		},
		{
			name:          "nextjs_build_failure_retains_framework_name",
			packageJSON:   `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			buildExitCode: 1,
			wantErr:       true,
			wantMetadata:  map[bmd.MetadataID]bmd.MetadataValue{bmd.PackageManager: "pnpm", bmd.FrameworkName: "nextjs"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			bmd.Reset()
			t.Cleanup(bmd.Reset)

			appDir, bpDir, layersDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			for p, c := range map[string]string{
				filepath.Join(homeDir, ".npmrc"):        "",
				filepath.Join(appDir, "package.json"):   tc.packageJSON,
				filepath.Join(appDir, "pnpm-lock.yaml"): "",
			} {
				if err := os.WriteFile(p, []byte(c), 0644); err != nil {
					t.Fatalf("%s: os.WriteFile(%q) failed: %v", tc.name, p, err)
				}
			}
			t.Setenv("HOME", homeDir)

			eCmd, err := mockprocess.NewExecCmd(
				mockprocess.New(`^pnpm install.*`, mockprocess.WithExitCode(0)),
				mockprocess.New(`^pnpm run build$`, mockprocess.WithExitCode(tc.buildExitCode)),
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
				gcp.WithDisabledCapability(nodejs.PNPMInstallerCapability),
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
