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

	"github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
	"github.com/google/go-cmp/cmp"
	"github.com/buildpacks/libcnb/v2"
)

func TestDetect(t *testing.T) {
	testCases := []struct {
		name  string
		files map[string]string
		envs  []string
		want  int
	}{
		{
			name: "gate_off_opts_out",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 100,
		},
		{
			name: "fah_platform_opts_out",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"X_GOOGLE_TARGET_PLATFORM=fah",
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 100,
		},
		{
			name: "missing_google_buildable_opts_out",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
			},
			want: 100,
		},
		{
			name: "google_buildable_dot_opts_out",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=.",
			},
			want: 100,
		},
		{
			name: "google_buildable_dot_slash_opts_out",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=./",
			},
			want: 100,
		},
		{
			name: "google_buildable_with_trailing_slash_opts_in",
			files: map[string]string{
				"turbo.json":            "",
				"apps/web/package.json": `{"name":"web"}`,
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/web/",
			},
			want: 0,
		},
		{
			// BuildFn warns about the invalid GOOGLE_BUILDABLE.
			name: "google_buildable_outside_root_opts_in",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=../x",
			},
			want: 0,
		},
		{
			name: "nx_json_present_defers_to_webnx",
			files: map[string]string{
				"turbo.json": "",
				"nx.json":    "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 100,
		},
		{
			name: "turbo_json_opts_in",
			files: map[string]string{
				"turbo.json": "",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 0,
		},
		{
			name: "turbo_jsonc_opts_in",
			files: map[string]string{
				"turbo.jsonc": "// comment\n{}",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=1", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 0,
		},
		{
			name: "without_turbo_config_opts_out",
			files: map[string]string{
				"package.json": "{}",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 100,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buildpacktest.TestDetect(t, DetectFn, tc.name, tc.files, tc.envs, tc.want)
		})
	}
}

func TestBuild(t *testing.T) {
	testCases := []struct {
		name                string
		envs                []string
		files               map[string]string
		wantWarningContains string
		wantBuilderMetadata map[buildermetadata.MetadataID]buildermetadata.MetadataValue
	}{
		{
			name: "successfully_configures_turbo_env_and_metadata",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"package.json": `{"devDependencies":{"turbo":"^2.1.0"}}`,
				"package-lock.json": `{
					"packages": {
						"node_modules/turbo": {
							"version": "2.1.2"
						}
					}
				}`,
				"turbo.json": `{"tasks":{"build":{"outputs":[".next/**"]}}}`,
				"apps/my-app/package.json": `{
					"name": "@scope/my-app"
				}`,
			},
			wantBuilderMetadata: map[buildermetadata.MetadataID]buildermetadata.MetadataValue{
				buildermetadata.MonorepoName: buildermetadata.MetadataValue("turbo"),
			},
		},
		{
			name: "adapter_inactive_is_noop",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"turbo.json":               `{"tasks":{"build":{}}}`,
				"apps/my-app/package.json": `{"name":"@scope/my-app"}`,
			},
		},
		{
			name: "missing_package_json_name_warns_without_failing",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"turbo.json": `{"tasks":{"build":{}}}`,
				"apps/my-app/package.json": `{
					"name": ""
				}`,
			},
			wantWarningContains: "missing a 'name' field; building from root without --filter",
		},
		{
			name: "package_json_name_with_comma_warns_without_failing",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"turbo.json":               `{"tasks":{"build":{}}}`,
				"apps/my-app/package.json": `{"name":"my-app,--force"}`,
			},
			wantWarningContains: `package.json name "my-app,--force"`,
		},
		{
			name: "package_json_name_with_leading_dash_warns_without_failing",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"turbo.json":               `{"tasks":{"build":{}}}`,
				"apps/my-app/package.json": `{"name":"--my-app"}`,
			},
			wantWarningContains: `package.json name "--my-app"`,
		},
		{
			name: "missing_app_package_json_warns_without_failing",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"turbo.json":            `{"tasks":{"build":{}}}`,
				"apps/my-app/README.md": "",
			},
			wantWarningContains: "missing a 'name' field; building from root without --filter",
		},
		{
			name: "missing_app_dir_warns_without_failing",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"turbo.json": `{"tasks":{"build":{}}}`,
			},
			wantWarningContains: `resolving GOOGLE_BUILDABLE="apps/my-app"`,
		},
		{
			name: "google_buildable_outside_root_warns_without_failing",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=../x",
			},
			files: map[string]string{
				"turbo.json":   `{"tasks":{"build":{}}}`,
				"package.json": `{"name":"root"}`,
			},
			wantWarningContains: `GOOGLE_BUILDABLE="../x" is not a relative path inside the application root; building from root without --filter`,
		},
		{
			name: "google_buildable_naming_root_is_noop",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=./",
			},
			files: map[string]string{
				"turbo.json":   `{"tasks":{"build":{}}}`,
				"package.json": `{"name":"root"}`,
			},
		},
		{
			name: "old_turbo_version_below_1_10_12_warns_and_stands_down",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true",
				"GOOGLE_BUILDABLE=apps/my-app",
			},
			files: map[string]string{
				"package.json": `{"devDependencies":{"turbo":"1.10.0"}}`,
				"package-lock.json": `{
					"packages": {
						"node_modules/turbo": {
							"version": "1.10.0"
						}
					}
				}`,
				"turbo.json":               `{"pipeline":{"build":{}}}`,
				"apps/my-app/package.json": `{"name":"my-app"}`,
			},
			wantWarningContains: "older than minimum supported version 1.10.12",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			opts := []buildpacktest.Option{
				buildpacktest.WithTestName(tc.name),
				buildpacktest.WithEnvs(tc.envs...),
				buildpacktest.WithFiles(tc.files),
			}
			result, err := buildpacktest.RunBuild(t, BuildFn, opts...)
			if err != nil || result.ExitCode != 0 {
				t.Fatalf("RunBuild(%q) error = %v, exit code = %d, want nil error and exit code 0 (output: %s)", tc.name, err, result.ExitCode, result.Output)
			}
			if tc.wantWarningContains != "" && !strings.Contains(result.Output, tc.wantWarningContains) {
				t.Errorf("RunBuild(%q) output = %q, want warning containing %q", tc.name, result.Output, tc.wantWarningContains)
			}
			if tc.wantWarningContains == "" && strings.Contains(result.Output, "[webturborepo]") {
				t.Errorf("RunBuild(%q) output = %q, want no [webturborepo] warnings", tc.name, result.Output)
			}
			for id, want := range tc.wantBuilderMetadata {
				if got := result.MetadataAdded()[id]; got != want {
					t.Errorf("RunBuild(%q) builder metadata[%q] = %q, want %q", tc.name, buildermetadata.MetadataIDNames[id], got, want)
				}
			}
			if _, ok := tc.wantBuilderMetadata[buildermetadata.MonorepoName]; !ok {
				if got := result.MetadataAdded()[buildermetadata.MonorepoName]; got != "" {
					t.Errorf("RunBuild(%q) builder metadata[%q] = %q, want empty", tc.name, buildermetadata.MetadataIDNames[buildermetadata.MonorepoName], got)
				}
			}
		})
	}
}

func TestBuildLayerEnvironmentVars(t *testing.T) {
	rootDir := t.TempDir()
	layersDir := t.TempDir()
	appDir := filepath.Join(rootDir, "apps/web")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatalf("os.MkdirAll(%q) failed: %v", appDir, err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "turbo.json"), []byte(`{}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(turbo.json) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "bun.lock"), []byte(`{
		"lockfileVersion": 1,
		"packages": {
			"turbo": ["turbo@2.3.0", "", {}, "sha512-xyz"],
		},
	}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(bun.lock) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(`{"name":"@acme/web"}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(apps/web/package.json) failed: %v", err)
	}

	t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
	t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
	t.Setenv("GOOGLE_WEB_ADAPTER_ACTIVE", "true")
	t.Setenv("GOOGLE_BUILDABLE", "apps/web")
	buildermetadata.Reset()

	ctx := gcpbuildpack.NewContext(
		gcpbuildpack.WithApplicationRoot(rootDir),
		gcpbuildpack.WithBuildContext(libcnb.BuildContext{
			Layers: libcnb.Layers{Path: layersDir},
		}),
	)

	layer, err := runBuild(ctx)
	if err != nil {
		t.Fatalf("runBuild() unexpected error: %v", err)
	}
	if layer == nil {
		t.Fatalf("runBuild() = nil, want %q layer", layerName)
	}
	if !layer.Build {
		t.Errorf("runBuild() layer.Build = false, want true")
	}
	if layer.Launch {
		t.Errorf("runBuild() layer.Launch = true, want false")
	}

	wantEnv := libcnb.Environment{
		nodejs.EnvMonorepoProject + ".override":   "@acme/web",
		nodejs.EnvMonorepoCommand + ".override":   "turbo",
		nodejs.EnvMonorepoBuildArgs + ".override": "--filter=@acme/web,--env-mode=loose",
	}
	if diff := cmp.Diff(wantEnv, layer.BuildEnvironment); diff != "" {
		t.Errorf("runBuild() layer.BuildEnvironment diff (-want +got):\n%s", diff)
	}
	if gotVersion := ctx.GetMetadata(layer, versionKey); gotVersion != "2.3.0" {
		t.Errorf("runBuild() layer metadata[%q] = %q, want %q", versionKey, gotVersion, "2.3.0")
	}
}

func TestBuildInactiveAdapterReturnsNilLayer(t *testing.T) {
	rootDir := t.TempDir()
	layersDir := t.TempDir()
	appDir := filepath.Join(rootDir, "apps/web")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatalf("os.MkdirAll(%q) failed: %v", appDir, err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "turbo.json"), []byte(`{}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(turbo.json) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(`{invalid`), 0644); err != nil {
		t.Fatalf("os.WriteFile(apps/web/package.json) failed: %v", err)
	}

	t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
	t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
	t.Setenv("GOOGLE_BUILDABLE", "apps/web")
	buildermetadata.Reset()

	ctx := gcpbuildpack.NewContext(
		gcpbuildpack.WithApplicationRoot(rootDir),
		gcpbuildpack.WithBuildContext(libcnb.BuildContext{
			Layers: libcnb.Layers{Path: layersDir},
		}),
	)

	layer, err := runBuild(ctx)
	if err != nil {
		t.Fatalf("runBuild() unexpected error: %v", err)
	}
	if layer != nil {
		t.Errorf("runBuild() = %v, want nil layer when adapter is inactive", layer)
	}
}
