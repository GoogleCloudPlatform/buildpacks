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

package nodejs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	gcpbuildpack "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
)

func TestWebFrameworksEnabled(t *testing.T) {
	testCases := []struct {
		name           string
		webFrameworks  string
		targetPlatform string
		releaseTrack   string
		envs           map[string]string
		want           bool
	}{
		{
			name: "default_off",
			want: false,
		},
		{
			name:          "true_on_gcp_but_no_track",
			webFrameworks: "true",
			want:          false,
		},
		{
			name:          "true_on_gcp_alpha_track",
			webFrameworks: "true",
			releaseTrack:  "ALPHA",
			want:          true,
		},
		{
			name:          "true_on_gcp_beta_track",
			webFrameworks: "true",
			releaseTrack:  "BETA",
			want:          false,
		},
		{
			name:          "true_on_gcp_ga_track",
			webFrameworks: "true",
			releaseTrack:  "GA",
			want:          false,
		},
		{
			name:          "TRUE_case_insensitive_alpha",
			webFrameworks: "TRUE",
			releaseTrack:  "ALPHA",
			want:          true,
		},
		{
			name:          "1_on_gcp_alpha",
			webFrameworks: "1",
			releaseTrack:  "ALPHA",
			want:          true,
		},
		{
			name:          "false_explicit_alpha",
			webFrameworks: "false",
			releaseTrack:  "ALPHA",
			want:          false,
		},
		{
			name:           "true_alpha_but_on_fah",
			webFrameworks:  "true",
			releaseTrack:   "ALPHA",
			targetPlatform: "fah",
			want:           false,
		},
		{
			name:           "true_alpha_but_on_gcf",
			webFrameworks:  "true",
			releaseTrack:   "ALPHA",
			targetPlatform: "gcf",
			want:           false,
		},
		{
			name:           "true_alpha_but_on_gae",
			webFrameworks:  "true",
			releaseTrack:   "ALPHA",
			targetPlatform: "gae",
			want:           false,
		},
		{
			name:          "true_alpha_but_dev_mode",
			webFrameworks: "true",
			releaseTrack:  "ALPHA",
			envs:          map[string]string{env.DevMode: "true"},
			want:          false,
		},
		{
			name:          "true_alpha_dev_mode_false",
			webFrameworks: "true",
			releaseTrack:  "ALPHA",
			envs:          map[string]string{env.DevMode: "false"},
			want:          true,
		},
		{
			name:          "true_alpha_but_dev_sync",
			webFrameworks: "true",
			releaseTrack:  "ALPHA",
			envs:          map[string]string{env.XGoogleDevSyncActivated: "true", env.DevSync: "true"},
			want:          false,
		},
		{
			name:          "true_alpha_dev_sync_without_activation_flag",
			webFrameworks: "true",
			releaseTrack:  "ALPHA",
			envs:          map[string]string{env.DevSync: "true"},
			want:          true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvWebFrameworks, tc.webFrameworks)
			t.Setenv("X_GOOGLE_TARGET_PLATFORM", tc.targetPlatform)
			t.Setenv(env.ReleaseTrack, tc.releaseTrack)
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}
			if got := WebFrameworksEnabled(); got != tc.want {
				t.Errorf("WebFrameworksEnabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWebAdapterActive(t *testing.T) {
	testCases := []struct {
		name           string
		webFrameworks  string
		adapterActive  string
		targetPlatform string
		releaseTrack   string
		want           bool
	}{
		{
			name: "default_off",
			want: false,
		},
		{
			name:          "adapter_active_but_gate_unset_returns_false",
			adapterActive: "true",
			want:          false,
		},
		{
			name:          "adapter_active_but_gate_false_returns_false",
			webFrameworks: "false",
			adapterActive: "true",
			releaseTrack:  "ALPHA",
			want:          false,
		},
		{
			name:           "adapter_active_and_gate_true_but_gae_returns_false",
			webFrameworks:  "true",
			adapterActive:  "true",
			targetPlatform: "gae",
			releaseTrack:   "ALPHA",
			want:           false,
		},
		{
			name:           "adapter_active_and_gate_true_but_fah_returns_false",
			webFrameworks:  "true",
			adapterActive:  "true",
			targetPlatform: "fah",
			releaseTrack:   "ALPHA",
			want:           false,
		},
		{
			name:          "adapter_active_and_gate_true_on_gcp_but_no_track_returns_false",
			webFrameworks: "true",
			adapterActive: "true",
			want:          false,
		},
		{
			name:          "adapter_active_and_gate_true_on_gcp_alpha_returns_true",
			webFrameworks: "true",
			adapterActive: "true",
			releaseTrack:  "ALPHA",
			want:          true,
		},
		{
			name:          "adapter_active_1_and_gate_1_on_gcp_alpha_returns_true",
			webFrameworks: "1",
			adapterActive: "1",
			releaseTrack:  "ALPHA",
			want:          true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvWebFrameworks, tc.webFrameworks)
			t.Setenv(EnvWebAdapterActive, tc.adapterActive)
			t.Setenv("X_GOOGLE_TARGET_PLATFORM", tc.targetPlatform)
			t.Setenv(env.ReleaseTrack, tc.releaseTrack)
			if got := WebAdapterActive(); got != tc.want {
				t.Errorf("WebAdapterActive() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestValidMonorepoTargetName(t *testing.T) {
	testCases := []struct {
		name       string
		targetName string
		want       bool
	}{
		{name: "simple", targetName: "web", want: true},
		{name: "with_dash_dot_underscore", targetName: "my-app_v2.next", want: true},
		{name: "uppercase_and_digits", targetName: "Web2", want: true},
		{name: "scoped_npm_package", targetName: "@acme/web-app", want: true},
		{name: "nx_project_with_path", targetName: "apps/web", want: true},
		{name: "empty", targetName: "", want: false},
		{name: "leading_dash", targetName: "-web", want: false},
		{name: "flag", targetName: "--help", want: false},
		{name: "leading_dot", targetName: "./apps/web", want: false},
		{name: "space", targetName: "web --force", want: false},
		{name: "tab", targetName: "web\t--force", want: false},
		{name: "newline", targetName: "web\n", want: false},
		{name: "comma", targetName: "web,--force", want: false},
		{name: "colon", targetName: "web:deploy", want: false},
		{name: "shell_metacharacter", targetName: "web;id", want: false},
		{name: "non_ascii", targetName: "w\u00e9b", want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidMonorepoTargetName(tc.targetName); got != tc.want {
				t.Errorf("%s: ValidMonorepoTargetName(%q) = %t, want %t", tc.name, tc.targetName, got, tc.want)
			}
		})
	}
}

func TestBuildableSubdir(t *testing.T) {
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootDir, "apps/web"), 0755); err != nil {
		t.Fatalf("os.MkdirAll(apps/web) failed: %v", err)
	}
	symlinks := map[string]string{
		"apps/link":  "web",
		"root_link":  ".",
		"escape_dir": outsideDir,
	}
	for link, target := range symlinks {
		if err := os.Symlink(target, filepath.Join(rootDir, link)); err != nil {
			t.Fatalf("os.Symlink(%q, %q) failed: %v", target, link, err)
		}
	}

	testCases := []struct {
		name      string
		buildable string
		// wantDir is relative to rootDir.
		wantDir string
		wantOK  bool
		wantErr bool
	}{
		{
			name:      "unset",
			buildable: "",
		},
		{
			name:      "dot",
			buildable: ".",
		},
		{
			name:      "dot_slash",
			buildable: "./",
		},
		{
			name:      "symlink_to_root",
			buildable: "root_link",
		},
		{
			name:      "subdir",
			buildable: "apps/web",
			wantDir:   "apps/web",
			wantOK:    true,
		},
		{
			name:      "subdir_with_trailing_slash",
			buildable: "apps/web/",
			wantDir:   "apps/web",
			wantOK:    true,
		},
		{
			name:      "subdir_with_inner_dot_dot",
			buildable: "apps/../apps/web",
			wantDir:   "apps/web",
			wantOK:    true,
		},
		{
			name:      "symlink_inside_root",
			buildable: "apps/link",
			wantDir:   "apps/link",
			wantOK:    true,
		},
		{
			name:      "parent_dir",
			buildable: "../x",
			wantErr:   true,
		},
		{
			name:      "dot_dot_leaving_root",
			buildable: "apps/../../x",
			wantErr:   true,
		},
		{
			name:      "absolute_path",
			buildable: filepath.Join(rootDir, "apps/web"),
			wantErr:   true,
		},
		{
			name:      "symlink_escaping_root",
			buildable: "escape_dir",
			wantErr:   true,
		},
		{
			name:      "missing_dir",
			buildable: "apps/missing",
			wantErr:   true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(env.Buildable, tc.buildable)
			wantDir := ""
			if tc.wantOK {
				wantDir = filepath.Join(rootDir, tc.wantDir)
			}

			gotDir, gotOK, err := BuildableSubdir(rootDir)
			if (err != nil) != tc.wantErr {
				t.Fatalf("%s: BuildableSubdir(%q) with %s=%q error = %v, wantErr %v", tc.name, rootDir, env.Buildable, tc.buildable, err, tc.wantErr)
			}
			if gotDir != wantDir || gotOK != tc.wantOK {
				t.Errorf("%s: BuildableSubdir(%q) with %s=%q = (%q, %t), want (%q, %t)", tc.name, rootDir, env.Buildable, tc.buildable, gotDir, gotOK, wantDir, tc.wantOK)
			}
		})
	}
}

func TestBuildableAppDir(t *testing.T) {
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootDir, "apps/web"), 0755); err != nil {
		t.Fatalf("os.MkdirAll(apps/web) failed: %v", err)
	}
	for link, target := range map[string]string{
		"apps/link":  "web",
		"root_link":  ".",
		"escape_dir": outsideDir,
	} {
		if err := os.Symlink(target, filepath.Join(rootDir, link)); err != nil {
			t.Fatalf("os.Symlink(%q, %q) failed: %v", target, link, err)
		}
	}

	testCases := []struct {
		name      string
		buildable string
		wantDir   string
		wantErr   bool
	}{
		{name: "unset", buildable: "", wantDir: rootDir},
		{name: "dot", buildable: ".", wantDir: rootDir},
		{name: "dot_slash", buildable: "./", wantDir: rootDir},
		{name: "symlink_to_root", buildable: "root_link", wantDir: rootDir},
		{name: "subdir", buildable: "apps/web", wantDir: filepath.Join(rootDir, "apps/web")},
		{name: "subdir_with_inner_dot_dot", buildable: "apps/../apps/web", wantDir: filepath.Join(rootDir, "apps/web")},
		{name: "symlink_inside_root", buildable: "apps/link", wantDir: filepath.Join(rootDir, "apps/link")},
		{name: "parent_traversal", buildable: "../x", wantErr: true},
		{name: "absolute_path", buildable: filepath.Join(rootDir, "apps/web"), wantErr: true},
		{name: "symlink_escaping_root", buildable: "escape_dir", wantErr: true},
		{name: "missing_dir", buildable: "apps/missing", wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(env.Buildable, tc.buildable)
			gotDir, err := BuildableAppDir(rootDir)
			if (err != nil) != tc.wantErr {
				t.Fatalf("%s: BuildableAppDir(%q) with %s=%q error = %v, wantErr %v", tc.name, rootDir, env.Buildable, tc.buildable, err, tc.wantErr)
			}
			if gotDir != tc.wantDir {
				t.Errorf("%s: BuildableAppDir(%q) with %s=%q = %q, want %q", tc.name, rootDir, env.Buildable, tc.buildable, gotDir, tc.wantDir)
			}
		})
	}
}

func TestDecodeYAML(t *testing.T) {
	var got struct {
		Version string `yaml:"version"`
	}
	if err := DecodeYAML([]byte("version: \"1\"\n"), &got); err != nil {
		t.Fatalf("DecodeYAML() unexpected error: %v", err)
	}
	if got.Version != "1" {
		t.Errorf("DecodeYAML() Version = %q, want %q", got.Version, "1")
	}
}

func TestWorkspaceLockfileVersion(t *testing.T) {
	testCases := []struct {
		name      string
		files     map[string]string
		appSubdir string
		pkg       string
		want      string
	}{
		{
			name: "pnpm_v9_importers_monorepo",
			files: map[string]string{
				"pnpm-lock.yaml": `lockfileVersion: '9.0'
importers:
  .:
    devDependencies:
      turbo:
        specifier: ^2.0.0
        version: 2.0.0
  apps/web:
    dependencies:
      next:
        specifier: ^16.0.0
        version: 16.4.3(react-dom@19.0.0)(react@19.0.0)
`,
			},
			appSubdir: "apps/web",
			pkg:       "next",
			want:      "16.4.3",
		},
		{
			name: "pnpm_v6_importers_dev_dependencies",
			files: map[string]string{
				"pnpm-lock.yaml": `lockfileVersion: '6.0'
importers:
  apps/web:
    devDependencies:
      next:
        version: 16.4.3(react@19.0.0)
`,
			},
			appSubdir: "apps/web",
			pkg:       "next",
			want:      "16.4.3",
		},
		{
			name: "pnpm_importers_direct_string_version",
			files: map[string]string{
				"pnpm-lock.yaml": `importers:
  apps/web:
    dependencies:
      next: 16.4.3(react@19.0.0)
`,
			},
			appSubdir: "apps/web",
			pkg:       "next",
			want:      "16.4.3",
		},
		{
			name: "npm_monorepo_non_hoisted_prefers_workspace_entry",
			files: map[string]string{
				"package-lock.json": `{
					"lockfileVersion": 3,
					"packages": {
						"node_modules/next": {"version": "15.2.0"},
						"apps/web/node_modules/next": {"version": "16.4.3"}
					}
				}`,
			},
			appSubdir: "apps/web",
			pkg:       "next",
			want:      "16.4.3",
		},
		{
			name: "npm_monorepo_hoisted_falls_back_to_root_node_modules",
			files: map[string]string{
				"package-lock.json": `{
					"lockfileVersion": 3,
					"packages": {
						"node_modules/next": {"version": "16.4.3"}
					}
				}`,
			},
			appSubdir: "apps/web",
			pkg:       "next",
			want:      "16.4.3",
		},
		{
			name: "single_app_returns_empty",
			files: map[string]string{
				"package-lock.json": `{
					"lockfileVersion": 3,
					"packages": {
						"node_modules/next": {"version": "16.4.3"}
					}
				}`,
			},
			appSubdir: "",
			pkg:       "next",
			want:      "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rootDir := t.TempDir()
			for rel, content := range tc.files {
				full := filepath.Join(rootDir, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
					t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(full), err)
				}
				if err := os.WriteFile(full, []byte(content), 0644); err != nil {
					t.Fatalf("os.WriteFile(%q) failed: %v", full, err)
				}
			}
			appDir := rootDir
			if tc.appSubdir != "" {
				appDir = filepath.Join(rootDir, tc.appSubdir)
			}
			got, err := WorkspaceLockfileVersion(rootDir, appDir, tc.pkg)
			if err != nil {
				t.Fatalf("WorkspaceLockfileVersion(%q, %q, %q) unexpected error: %v", rootDir, appDir, tc.pkg, err)
			}
			if got != tc.want {
				t.Errorf("WorkspaceLockfileVersion(%q, %q, %q) = %q, want %q", rootDir, appDir, tc.pkg, got, tc.want)
			}
		})
	}
}

func TestWebStandDownReason(t *testing.T) {
	testCases := []struct {
		name            string
		files           map[string]string
		envs            map[string]string
		appSubdir       string
		wantAllow       bool
		wantReasonMatch string
	}{
		{
			name: "plain_next_start",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","start":"next start"}}`,
			},
			wantAllow: true,
		},
		{
			name: "next_start_with_port_and_hostname_flags",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start -p 8080 -H 0.0.0.0"}}`,
			},
			wantAllow: true,
		},
		{
			name: "next_start_with_long_equals_flags",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start --port=3000 --hostname=0.0.0.0"}}`,
			},
			wantAllow: true,
		},
		{
			name: "node_standalone_server_js",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node .next/standalone/server.js"}}`,
			},
			wantAllow: true,
		},
		{
			name: "no_start_script_and_no_server_js_or_main",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build"}}`,
			},
			wantAllow: true,
		},
		{
			name: "custom_server_node_server_js_in_start",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node server.js"}}`,
			},
			wantAllow: false,
		},
		{
			name: "unsupported_next_start_flag",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start --experimental-https"}}`,
			},
			wantAllow: false,
		},
		{
			name: "env_prefix_on_next_start",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"NODE_OPTIONS=--inspect next start"}}`,
			},
			wantAllow: false,
		},
		{
			name: "cross_env_prefix_on_next_start",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"cross-env PORT=3000 next start"}}`,
			},
			wantAllow: false,
		},
		{
			name: "no_start_script_but_server_js_present",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build"}}`,
				"server.js":    `console.log("custom");`,
			},
			wantAllow: false,
		},
		{
			name: "no_start_script_but_main_present",
			files: map[string]string{
				"package.json": `{"main":"custom.js","scripts":{"build":"next build"}}`,
			},
			wantAllow: false,
		},
		{
			name: "procfile_present",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				"Procfile":     "web: node custom.js\n",
			},
			wantAllow: false,
		},
		{
			name: "google_entrypoint_set",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Entrypoint: "node custom.js",
			},
			wantAllow: false,
		},
		{
			name: "monorepo_with_app_scoped_turbo_start",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"turbo run start --filter=web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: true,
		},
		{
			name: "monorepo_with_app_scoped_nx_start",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"nx run web:start"}}`,
				"apps/web/project.json": `{"name":"web"}`,
				"apps/web/package.json": `{"scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: true,
		},
		{
			name: "monorepo_with_app_scoped_npm_workspace_start",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"npm run start -w apps/web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: true,
		},
		{
			name: "monorepo_with_app_scoped_pnpm_filter_start",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"pnpm --filter web start"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: true,
		},
		{
			name: "monorepo_with_app_scoped_yarn_workspace_start",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"yarn workspace web start"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: true,
		},
		{
			name: "monorepo_with_root_custom_start_stands_down",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"node root-server.js"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: false,
		},
		{
			name: "prestart_script_stands_down",
			files: map[string]string{
				"package.json": `{"scripts":{"prestart":"prisma migrate deploy","start":"next start"}}`,
			},
			wantAllow:       false,
			wantReasonMatch: `package.json defines a "prestart" script "prisma migrate deploy"`,
		},
		{
			name: "prestart_script_without_start_stands_down",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","prestart":"node scripts/gen-config.js"}}`,
			},
			wantAllow:       false,
			wantReasonMatch: `package.json defines a "prestart" script "node scripts/gen-config.js"`,
		},
		{
			name: "whitespace_only_prestart_script_allowed",
			files: map[string]string{
				"package.json": `{"scripts":{"prestart":"   ","start":"next start"}}`,
			},
			wantAllow: true,
		},
		{
			name: "monorepo_with_app_prestart_script_stands_down",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"turbo run start --filter=web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"prestart":"prisma migrate deploy","start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir:       "apps/web",
			wantAllow:       false,
			wantReasonMatch: `package.json defines a "prestart" script "prisma migrate deploy"`,
		},
		{
			name: "monorepo_with_root_prestart_script_stands_down",
			files: map[string]string{
				"package.json":          `{"scripts":{"prestart":"node scripts/init.js","start":"turbo run start --filter=web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir:       "apps/web",
			wantAllow:       false,
			wantReasonMatch: `root package.json defines a "prestart" script "node scripts/init.js"`,
		},
		{
			name: "monorepo_with_root_whitespace_prestart_script_allowed",
			files: map[string]string{
				"package.json":          `{"scripts":{"prestart":"  ","start":"turbo run start --filter=web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
			},
			envs: map[string]string{
				env.Buildable: "apps/web",
			},
			appSubdir: "apps/web",
			wantAllow: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rootDir := t.TempDir()
			for rel, content := range tc.files {
				full := filepath.Join(rootDir, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
					t.Fatalf("MkdirAll: %v", err)
				}
				if err := os.WriteFile(full, []byte(content), 0644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}
			t.Setenv(env.Entrypoint, "")
			t.Setenv(env.Buildable, "")
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}
			appDir := rootDir
			if tc.appSubdir != "" {
				appDir = filepath.Join(rootDir, tc.appSubdir)
			}
			ctx := gcpbuildpack.NewContext(gcpbuildpack.WithApplicationRoot(rootDir))
			reason, err := WebStandDownReason(ctx, appDir)
			if err != nil {
				t.Fatalf("WebStandDownReason(%q) unexpected error: %v", tc.name, err)
			}
			gotAllow := reason == ""
			if gotAllow != tc.wantAllow {
				t.Errorf("WebStandDownReason(%q) reason = %q (allow=%v), want allow=%v", tc.name, reason, gotAllow, tc.wantAllow)
			}
			if tc.wantReasonMatch != "" && reason != tc.wantReasonMatch {
				t.Errorf("WebStandDownReason(%q) reason = %q, want %q", tc.name, reason, tc.wantReasonMatch)
			}
		})
	}
}

func TestWebStandDownReasonBuildableContainment(t *testing.T) {
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "package.json"), []byte(`{"scripts":{"start":"next start"}}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(root package.json) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "package.json"), []byte(`{"scripts":{"start":"next start"}}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(outside package.json) failed: %v", err)
	}
	for link, target := range map[string]string{
		"root_link":  ".",
		"escape_dir": outsideDir,
	} {
		if err := os.Symlink(target, filepath.Join(rootDir, link)); err != nil {
			t.Fatalf("os.Symlink(%q, %q) failed: %v", target, link, err)
		}
	}
	relOutside, err := filepath.Rel(rootDir, outsideDir)
	if err != nil {
		t.Fatalf("filepath.Rel(%q, %q) failed: %v", rootDir, outsideDir, err)
	}

	testCases := []struct {
		name      string
		buildable string
		appDir    string
		wantAllow bool
	}{
		{name: "dot_allows_root", buildable: ".", wantAllow: true},
		{name: "dot_slash_allows_root", buildable: "./", wantAllow: true},
		{name: "symlink_to_root_allows_root", buildable: "root_link", wantAllow: true},
		{name: "empty_appdir_traversal_stands_down", buildable: relOutside, wantAllow: false},
		{name: "empty_appdir_absolute_stands_down", buildable: outsideDir, wantAllow: false},
		{name: "empty_appdir_escaping_symlink_stands_down", buildable: "escape_dir", wantAllow: false},
		{name: "empty_appdir_missing_stands_down", buildable: "apps/missing", wantAllow: false},
		{name: "explicit_outside_appdir_stands_down", appDir: outsideDir, wantAllow: false},
		{name: "explicit_escaping_symlink_appdir_stands_down", appDir: filepath.Join(rootDir, "escape_dir"), wantAllow: false},
		{name: "explicit_root_symlink_appdir_allows_root", appDir: filepath.Join(rootDir, "root_link"), wantAllow: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(env.Entrypoint, "")
			t.Setenv(env.Buildable, tc.buildable)
			ctx := gcpbuildpack.NewContext(gcpbuildpack.WithApplicationRoot(rootDir))
			reason, err := WebStandDownReason(ctx, tc.appDir)
			if err != nil {
				t.Fatalf("%s: WebStandDownReason() unexpected error: %v", tc.name, err)
			}
			gotAllow := reason == ""
			if gotAllow != tc.wantAllow {
				t.Errorf("%s: WebStandDownReason() reason = %q (allow=%v), want allow=%v", tc.name, reason, gotAllow, tc.wantAllow)
			}
		})
	}
}
