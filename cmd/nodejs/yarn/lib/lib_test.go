// Copyright 2025 Google LLC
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
	"path/filepath"
	"strings"
	"testing"

	buildpacktest "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	bmd "github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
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
			name: "without package without yarn",
			files: map[string]string{
				"index.js": "",
			},
			want: 100,
		},
		{
			name: "with package without yarn",
			files: map[string]string{
				"index.js":     "",
				"package.json": "",
			},
			want: 100,
		},
		{
			name: "without package with yarn",
			files: map[string]string{
				"index.js":  "",
				"yarn.lock": "",
			},
			want: 100,
		},
		{
			name: "with yarn and package",
			files: map[string]string{
				"index.js":     "",
				"yarn.lock":    "",
				"package.json": "",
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

func TestYarn1InstallModulesWebAdapterGateOffVsOn(t *testing.T) {
	testCases := []struct {
		name                 string
		envs                 map[string]string
		mocks                []*mockprocess.Mock
		wantYarnModulesLayer bool
	}{
		{
			name: "gate_off_uses_yarn_modules_layer_and_skips_plain_build",
			envs: map[string]string{
				nodejs.EnvWebFrameworks:    "",
				nodejs.EnvWebAdapterActive: "",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`node -v`, mockprocess.WithStdout("v22.0.0")),
				mockprocess.New(`yarn install --non-interactive --prefer-offline --modules-folder=yarn_modules/node_modules`, mockprocess.WithStdout("installed")),
			},
			wantYarnModulesLayer: true,
		},
		{
			name: "gate_off_even_with_adapter_active_env_uses_yarn_modules_layer",
			envs: map[string]string{
				nodejs.EnvWebFrameworks:    "",
				nodejs.EnvWebAdapterActive: "true",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`node -v`, mockprocess.WithStdout("v22.0.0")),
				mockprocess.New(`yarn install --non-interactive --prefer-offline --modules-folder=yarn_modules/node_modules`, mockprocess.WithStdout("installed")),
			},
			wantYarnModulesLayer: true,
		},
		{
			name: "web_adapter_active_installs_into_workspace_and_runs_build_without_yarn_modules_layer",
			envs: map[string]string{
				nodejs.EnvWebFrameworks:    "true",
				"X_GOOGLE_RELEASE_TRACK":   "ALPHA",
				nodejs.EnvWebAdapterActive: "true",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`node -v`, mockprocess.WithStdout("v22.0.0")),
				mockprocess.New(`yarn install --non-interactive --prefer-offline --modules-folder=.*/node_modules --production=false`, mockprocess.WithStdout("installed")),
				mockprocess.New(`yarn run build`, mockprocess.WithStdout("built")),
				mockprocess.New(`yarn install --ignore-scripts --prefer-offline --production=true --modules-folder=.*/node_modules`, mockprocess.WithStdout("pruned")),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			appDir := t.TempDir()
			buildpackDir := t.TempDir()

			execCmd, err := mockprocess.NewExecCmd(tc.mocks...)
			if err != nil {
				t.Fatalf("mockprocess.NewExecCmd() failed: %v", err)
			}

			origWorkDir, err := os.Getwd()
			if err != nil {
				t.Fatalf("os.Getwd() failed: %v", err)
			}
			if err := os.Chdir(buildpackDir); err != nil {
				t.Fatalf("os.Chdir(%q) failed: %v", buildpackDir, err)
			}
			t.Cleanup(func() {
				_ = os.Chdir(origWorkDir)
			})

			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			pkgJSONRaw := `{"scripts":{"build":"next build"},"devDependencies":{"typescript":"^5.0.0"}}`
			if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(pkgJSONRaw), 0644); err != nil {
				t.Fatalf("os.WriteFile(package.json) failed: %v", err)
			}
			var pkgJSON nodejs.PackageJSON
			if err := json.Unmarshal([]byte(pkgJSONRaw), &pkgJSON); err != nil {
				t.Fatalf("json.Unmarshal(package.json) failed: %v", err)
			}

			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(appDir),
				gcp.WithBuildpackRoot(buildpackDir),
				gcp.WithExecCmd(execCmd),
			)
			if err := yarn1InstallModules(ctx, &pkgJSON); err != nil {
				t.Fatalf("yarn1InstallModules() unexpected error: %v", err)
			}
			_, statErr := os.Stat(filepath.Join(buildpackDir, "yarn_modules"))
			if gotLayer := statErr == nil; gotLayer != tc.wantYarnModulesLayer {
				t.Errorf("yarn1InstallModules() created yarn_modules layer = %v, want %v (stat err: %v)", gotLayer, tc.wantYarnModulesLayer, statErr)
			}
		})
	}
}

func TestYarn2InstallModulesWebAdapter(t *testing.T) {
	appDir := t.TempDir()
	buildpackDir := t.TempDir()

	execCmd, err := mockprocess.NewExecCmd(
		mockprocess.New(`yarn install --immutable`, mockprocess.WithStdout("installed")),
		mockprocess.New(`yarn run build`, mockprocess.WithStdout("built")),
	)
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

	t.Setenv(nodejs.EnvWebFrameworks, "true")
	t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
	t.Setenv(nodejs.EnvWebAdapterActive, "true")

	pkgJSONRaw := `{"scripts":{"build":"next build"}}`
	if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(pkgJSONRaw), 0644); err != nil {
		t.Fatalf("os.WriteFile(package.json) failed: %v", err)
	}
	var pkgJSON nodejs.PackageJSON
	if err := json.Unmarshal([]byte(pkgJSONRaw), &pkgJSON); err != nil {
		t.Fatalf("json.Unmarshal(package.json) failed: %v", err)
	}

	ctx := gcp.NewContext(
		gcp.WithApplicationRoot(appDir),
		gcp.WithBuildpackRoot(buildpackDir),
		gcp.WithExecCmd(execCmd),
	)
	if err := yarn2InstallModules(ctx, &pkgJSON); err != nil {
		t.Fatalf("yarn2InstallModules() unexpected error: %v", err)
	}
}

func TestYarnInstallModulesMonorepoFallback(t *testing.T) {
	testCases := []struct {
		name             string
		yarn2            bool
		pkgJSON          string
		files            map[string]string
		envs             map[string]string
		mocks            []*mockprocess.Mock
		wantLogSubstring string
	}{
		{
			name:    "yarn1_missing_turbo_bin_falls_back_to_root_build",
			yarn2:   false,
			pkgJSON: `{"scripts":{"build":"npx turbo run build"}}`,
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "turbo",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`node -v`, mockprocess.WithStdout("v22.0.0")),
				mockprocess.New(`yarn install --non-interactive --prefer-offline --modules-folder=.*/node_modules --production=false`, mockprocess.WithStdout("installed")),
				mockprocess.New(`^yarn run build$`, mockprocess.WithStdout("built")),
				mockprocess.New(`yarn install --ignore-scripts --prefer-offline --production=true --modules-folder=.*/node_modules`, mockprocess.WithStdout("pruned")),
			},
			wantLogSubstring: `falling back to root build script "yarn run build"`,
		},
		{
			name:    "yarn2_nx_bin_present_runs_nx",
			yarn2:   true,
			pkgJSON: `{"scripts":{"build":"nx build"}}`,
			files:   map[string]string{"node_modules/.bin/nx": ""},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "nx",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--project=web",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^yarn install --immutable$`, mockprocess.WithStdout("installed")),
				mockprocess.New(`^node_modules/.bin/nx run web:build$`, mockprocess.WithStdout("built")),
			},
		},
		{
			name:    "yarn2_nx_bin_missing_falls_back_to_root_build",
			yarn2:   true,
			pkgJSON: `{"scripts":{"build":"yarn dlx nx run web:build"}}`,
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "nx",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--project=web",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^yarn install --immutable$`, mockprocess.WithStdout("installed")),
				mockprocess.New(`^yarn run build$`, mockprocess.WithStdout("built")),
			},
			wantLogSubstring: `falling back to root build script "yarn run build"`,
		},
		{
			name:    "yarn2_pnp_preserves_yarn_turbo_without_node_modules",
			yarn2:   true,
			pkgJSON: `{"scripts":{"build":"turbo run build"}}`,
			files:   map[string]string{".pnp.cjs": ""},
			envs: map[string]string{
				nodejs.EnvWebFrameworks:     "true",
				"X_GOOGLE_RELEASE_TRACK":    "ALPHA",
				nodejs.EnvWebAdapterActive:  "true",
				nodejs.EnvMonorepoCommand:   "turbo",
				nodejs.EnvMonorepoProject:   "web",
				nodejs.EnvMonorepoBuildArgs: "--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^yarn install --immutable$`, mockprocess.WithStdout("installed")),
				mockprocess.New(`^yarn turbo run build --filter=web --env-mode=loose$`, mockprocess.WithStdout("built")),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			appDir := t.TempDir()
			buildpackDir := t.TempDir()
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
				gcp.WithBuildpackRoot(buildpackDir),
				gcp.WithExecCmd(execCmd),
				gcp.WithLogger(log.New(&logBuf, "", 0)),
			)
			if tc.yarn2 {
				err = yarn2InstallModules(ctx, &pkgJSON)
			} else {
				err = yarn1InstallModules(ctx, &pkgJSON)
			}
			if err != nil {
				t.Fatalf("%s: install modules unexpected error: %v", tc.name, err)
			}
			if tc.wantLogSubstring != "" && !strings.Contains(logBuf.String(), tc.wantLogSubstring) {
				t.Errorf("%s: logs = %q, want substring %q", tc.name, logBuf.String(), tc.wantLogSubstring)
			}
		})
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
			packageJSON:  `{"scripts":{"gcp-build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.PackageManager: "yarn", bmd.LayerCacheStatus: "cold", bmd.FrameworkName: "nextjs"},
		},
		{
			name:          "nextjs_build_failure_retains_framework_name",
			packageJSON:   `{"scripts":{"gcp-build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			buildExitCode: 1,
			wantErr:       true,
			wantMetadata:  map[bmd.MetadataID]bmd.MetadataValue{bmd.PackageManager: "yarn", bmd.LayerCacheStatus: "cold", bmd.FrameworkName: "nextjs"},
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
				filepath.Join(appDir, "yarn.lock"):    "",
			} {
				if err := os.WriteFile(p, []byte(c), 0644); err != nil {
					t.Fatalf("%s: os.WriteFile(%q) failed: %v", tc.name, p, err)
				}
			}
			t.Setenv("HOME", homeDir)

			eCmd, err := mockprocess.NewExecCmd(
				mockprocess.New(`^node -v$`, mockprocess.WithStdout("v22.0.0")),
				mockprocess.New(`^yarn install .*`, mockprocess.WithExitCode(0)),
				mockprocess.New(`^yarn run gcp-build$`, mockprocess.WithExitCode(tc.buildExitCode)),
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
				gcp.WithDisabledCapability(nodejs.YarnInstallerCapability),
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
