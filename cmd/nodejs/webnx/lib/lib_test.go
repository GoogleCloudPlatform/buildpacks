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
	alphaEnvs := []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"}
	testCases := []struct {
		name  string
		files map[string]string
		envs  []string
		want  int
	}{
		{
			name:  "gate_off_opts_out",
			files: map[string]string{"nx.json": "{}"},
			envs:  []string{"GOOGLE_BUILDABLE=apps/web"},
			want:  100,
		},
		{
			name:  "fah_platform_opts_out",
			files: map[string]string{"nx.json": "{}"},
			envs:  append([]string{"X_GOOGLE_TARGET_PLATFORM=fah"}, alphaEnvs...),
			want:  100,
		},
		{
			name:  "missing_google_buildable_opts_out",
			files: map[string]string{"nx.json": "{}"},
			envs:  []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want:  100,
		},
		{
			name:  "google_buildable_dot_opts_out",
			files: map[string]string{"nx.json": "{}"},
			envs:  []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=."},
			want:  100,
		},
		{
			name:  "google_buildable_dot_slash_opts_out",
			files: map[string]string{"nx.json": "{}"},
			envs:  []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=./"},
			want:  100,
		},
		{
			name:  "google_buildable_with_trailing_slash_opts_in",
			files: map[string]string{"nx.json": "{}", "apps/web/project.json": `{"name":"web"}`},
			envs:  []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web/"},
			want:  0,
		},
		{
			// BuildFn warns about the invalid GOOGLE_BUILDABLE.
			name:  "google_buildable_outside_root_opts_in",
			files: map[string]string{"nx.json": "{}"},
			envs:  []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=../x"},
			want:  0,
		},
		{
			name:  "with_nx_json_opts_in",
			files: map[string]string{"nx.json": "{}"},
			envs:  alphaEnvs,
			want:  0,
		},
		{
			name:  "without_nx_json_opts_out",
			files: map[string]string{"package.json": "{}"},
			envs:  alphaEnvs,
			want:  100,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buildpacktest.TestDetect(t, DetectFn, tc.name, tc.files, tc.envs, tc.want)
		})
	}
}

func TestBuild(t *testing.T) {
	activeEnvs := []string{
		"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
		"GOOGLE_WEB_ADAPTER_ACTIVE=true", "GOOGLE_BUILDABLE=apps/web",
	}
	testCases := []struct {
		name                string
		envs                []string
		files               map[string]string
		wantWarningContains string
		wantMonorepo        buildermetadata.MetadataValue
	}{
		{
			name: "resolves_project_name_with_jsonc_nx_json",
			envs: activeEnvs,
			files: map[string]string{
				"nx.json":               "// jsonc comment\n{\"defaultProject\":\"fallback-proj\",}",
				"apps/web/project.json": `{"name":"web-from-project-json"}`,
				"apps/web/package.json": `{"name":"web-from-package-json","nx":{"name":"web-from-package-json-nx"}}`,
			},
			wantMonorepo: buildermetadata.MetadataValue("nx"),
		},
		{
			name: "adapter_inactive_is_noop",
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/project.json": "// jsonc comment\n{\"name\":\"web\",}",
			},
		},
		{
			name: "jsonc_project_json_warns_and_stands_down",
			envs: activeEnvs,
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/project.json": "// jsonc comment\n{\"name\":\"web\",}",
				"apps/web/package.json": `{"name":"pkg-web"}`,
			},
			wantWarningContains: "Could not parse project.json",
		},
		{
			name: "missing_project_name_ignores_nx_json_default_project_and_warns",
			envs: activeEnvs,
			files: map[string]string{
				"nx.json":               `{"defaultProject":"default-web-proj"}`,
				"apps/web/package.json": `{}`,
			},
			wantWarningContains: "Could not determine Nx project name",
		},
		{
			name: "project_name_with_colon_warns_and_stands_down",
			envs: activeEnvs,
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web:deploy"}`,
			},
			wantWarningContains: `Nx project name "web:deploy"`,
		},
		{
			name: "google_buildable_outside_root_warns_and_stands_down",
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_WEB_ADAPTER_ACTIVE=true", "GOOGLE_BUILDABLE=../x",
			},
			files: map[string]string{
				"nx.json":      `{}`,
				"project.json": `{"name":"root"}`,
			},
			wantWarningContains: `GOOGLE_BUILDABLE="../x" is not a relative path inside the application root; building from root`,
		},
		{
			name: "old_nx_version_below_15_7_0_warns_and_stands_down",
			envs: activeEnvs,
			files: map[string]string{
				"package.json":          `{"devDependencies":{"nx":"15.0.0"}}`,
				"package-lock.json":     `{"packages":{"node_modules/nx":{"version":"15.0.0"}}}`,
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web"}`,
			},
			wantWarningContains: "older than minimum supported version 15.7.0",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := buildpacktest.RunBuild(t, BuildFn, buildpacktest.WithTestName(tc.name), buildpacktest.WithEnvs(tc.envs...), buildpacktest.WithFiles(tc.files))
			if err != nil || result.ExitCode != 0 {
				t.Fatalf("RunBuild(%q) error = %v, exit code = %d, want nil error and exit code 0 (output: %s)", tc.name, err, result.ExitCode, result.Output)
			}
			if tc.wantWarningContains != "" && !strings.Contains(result.Output, tc.wantWarningContains) {
				t.Errorf("RunBuild(%q) output = %q, want warning containing %q", tc.name, result.Output, tc.wantWarningContains)
			}
			if tc.wantWarningContains == "" && strings.Contains(result.Output, "[webnx]") {
				t.Errorf("RunBuild(%q) output = %q, want no [webnx] warnings", tc.name, result.Output)
			}
			if got := result.MetadataAdded()[buildermetadata.MonorepoName]; got != tc.wantMonorepo {
				t.Errorf("RunBuild(%q) builder metadata[%q] = %q, want %q", tc.name, buildermetadata.MetadataIDNames[buildermetadata.MonorepoName], got, tc.wantMonorepo)
			}
		})
	}
}

func TestBuildLayerEnvironmentVars(t *testing.T) {
	testCases := []struct {
		name            string
		buildable       string
		adapterInactive bool
		files           map[string]string
		wantNilLayer    bool
		wantProject     string
		wantVersion     string
	}{
		{
			name: "project_json_takes_precedence_over_package_json",
			files: map[string]string{
				"nx.json":               "// comment\n{\"defaultProject\":\"from-nx-json\",}",
				"apps/web/project.json": `{"name":"from-project-json"}`,
				"apps/web/package.json": `{"name":"from-package-json","nx":{"name":"from-package-json-nx"}}`,
				"bun.lock":              `{"lockfileVersion":1,"packages":{"nx":["nx@19.8.0","",{}, "sha512-abc"],},}`,
			},
			wantProject: "from-project-json",
			wantVersion: "19.8.0",
		},
		{
			name: "package_json_nx_name_takes_precedence_over_package_json_name",
			files: map[string]string{
				"nx.json":               `{"defaultProject":"from-nx-json"}`,
				"apps/web/project.json": `{}`,
				"apps/web/package.json": `{"name":"@org/from-package-json","nx":{"name":"from-package-json-nx"}}`,
			},
			wantProject: "from-package-json-nx",
		},
		{
			name: "package_json_takes_precedence_over_nameless_project_json",
			files: map[string]string{
				"nx.json":               `{"defaultProject":"from-nx-json"}`,
				"apps/web/project.json": `{}`,
				"apps/web/package.json": `{"name":"@org/from-package-json"}`,
			},
			wantProject: "@org/from-package-json",
		},
		{
			name:      "nameless_project_json_infers_lowercased_folder_basename",
			buildable: "apps/MyWeb",
			files: map[string]string{
				"nx.json":                 `{"defaultProject":"from-nx-json"}`,
				"apps/MyWeb/project.json": `{"targets":{"build":{}}}`,
				"apps/MyWeb/package.json": `{}`,
			},
			wantProject: "myweb",
		},
		{
			// Without the root check, the project name would be the basename of the
			// application root.
			name:      "google_buildable_naming_root_returns_nil_layer",
			buildable: ".",
			files: map[string]string{
				"nx.json":      `{}`,
				"project.json": `{"targets":{"build":{}}}`,
				"package.json": `{}`,
			},
			wantNilLayer: true,
		},
		{
			name:      "google_buildable_outside_root_returns_nil_layer",
			buildable: "../x",
			files: map[string]string{
				"nx.json":      `{}`,
				"project.json": `{"name":"root"}`,
			},
			wantNilLayer: true,
		},
		{
			name: "project_name_with_space_returns_nil_layer",
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web --skip-nx-cache"}`,
			},
			wantNilLayer: true,
		},
		{
			name: "package_json_name_with_comma_returns_nil_layer",
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/package.json": `{"name":"web,--verbose"}`,
			},
			wantNilLayer: true,
		},
		{
			name:            "adapter_inactive_returns_nil_layer",
			adapterInactive: true,
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web"}`,
			},
			wantNilLayer: true,
		},
		{
			name: "jsonc_project_json_returns_nil_layer",
			files: map[string]string{
				"nx.json":               `{}`,
				"apps/web/project.json": "// jsonc\n{\"name\":\"web\",}",
				"apps/web/package.json": `{"name":"pkg-web"}`,
			},
			wantNilLayer: true,
		},
		{
			name: "does_not_fall_back_to_nx_json_default_project",
			files: map[string]string{
				"nx.json":               `{"defaultProject":"from-nx-json"}`,
				"apps/web/package.json": `{}`,
			},
			wantNilLayer: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rootDir := t.TempDir()
			layersDir := t.TempDir()
			for rel, content := range tc.files {
				full := filepath.Join(rootDir, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
					t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(full), err)
				}
				if err := os.WriteFile(full, []byte(content), 0644); err != nil {
					t.Fatalf("os.WriteFile(%q) failed: %v", rel, err)
				}
			}

			buildable := tc.buildable
			if buildable == "" {
				buildable = "apps/web"
			}
			t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
			t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
			if !tc.adapterInactive {
				t.Setenv("GOOGLE_WEB_ADAPTER_ACTIVE", "true")
			}
			t.Setenv("GOOGLE_BUILDABLE", buildable)
			buildermetadata.Reset()

			ctx := gcpbuildpack.NewContext(
				gcpbuildpack.WithApplicationRoot(rootDir),
				gcpbuildpack.WithBuildContext(libcnb.BuildContext{
					Layers: libcnb.Layers{Path: layersDir},
				}),
			)

			layer, err := runBuild(ctx)
			if err != nil {
				t.Fatalf("runBuild(%q) unexpected error: %v", tc.name, err)
			}
			if tc.wantNilLayer {
				if layer != nil {
					t.Errorf("runBuild(%q) = %v, want nil layer", tc.name, layer)
				}
				return
			}
			if layer == nil {
				t.Fatalf("runBuild(%q) = nil, want %q layer", tc.name, layerName)
			}
			if !layer.Build {
				t.Errorf("runBuild(%q) layer.Build = false, want true", tc.name)
			}
			if layer.Launch {
				t.Errorf("runBuild(%q) layer.Launch = true, want false", tc.name)
			}

			wantEnv := libcnb.Environment{
				nodejs.EnvMonorepoProject + ".override":   tc.wantProject,
				nodejs.EnvMonorepoCommand + ".override":   "nx",
				nodejs.EnvMonorepoBuildArgs + ".override": "--project=" + tc.wantProject,
				"NX_NO_CLOUD.override":                    "true",
				"NX_SKIP_REMOTE_CACHE.override":           "true",
			}
			if diff := cmp.Diff(wantEnv, layer.BuildEnvironment); diff != "" {
				t.Errorf("runBuild(%q) layer.BuildEnvironment diff (-want +got):\n%s", tc.name, diff)
			}
			if gotVersion := ctx.GetMetadata(layer, versionKey); gotVersion != tc.wantVersion {
				t.Errorf("runBuild(%q) layer metadata[%q] = %q, want %q", tc.name, versionKey, gotVersion, tc.wantVersion)
			}
		})
	}
}
