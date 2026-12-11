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
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bpt "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/builderoutput"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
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
			name: "opts_out_when_GOOGLE_WEB_FRAMEWORKS_not_set",
			files: map[string]string{
				"next.config.mjs": "export default {};",
				"package.json":    `{"dependencies":{"next":"15.2.0"}}`,
			},
			want: 100,
		},
		{
			name: "opts_out_when_target_platform_is_fah",
			files: map[string]string{
				"next.config.mjs": "export default {};",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"X_GOOGLE_TARGET_PLATFORM=fah",
			},
			want: 100,
		},
		{
			name: "opts_out_when_not_a_nextjs_app",
			files: map[string]string{
				"package.json": `{"dependencies":{"express":"4.19.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 100,
		},
		{
			name: "opts_in_with_next_config_ts",
			files: map[string]string{
				"next.config.ts": "export default {};",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_dependency_in_package_json",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"15.2.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_for_monorepo_app_via_GOOGLE_BUILDABLE",
			files: map[string]string{
				"apps/web/next.config.mjs": "export default {};",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/web",
			},
			want: 0,
		},
		{
			name: "opts_in_when_GOOGLE_BUILDABLE_is_dot",
			files: map[string]string{
				"next.config.mjs": "export default {};",
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=.",
			},
			want: 0,
		},
		{
			name: "opts_in_when_GOOGLE_BUILDABLE_is_dot_slash",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"16.4.3"}}`,
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=./",
			},
			want: 0,
		},
		{
			name: "opts_out_when_GOOGLE_BUILDABLE_escapes_root",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"16.4.3"}}`,
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=../outside",
			},
			want: 100,
		},
		{
			name: "opts_out_when_GOOGLE_BUILDABLE_is_absolute",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"16.4.3"}}`,
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=/etc",
			},
			want: 100,
		},
		{
			name: "opts_out_when_GOOGLE_BUILDABLE_missing_dir",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"16.4.3"}}`,
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_BUILDABLE=apps/missing",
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
	testCases := []struct {
		name         string
		files        map[string]string
		envs         map[string]string
		initialCmd   []string
		wantCmd      []string
		wantLabels   []libcnb.Label
		wantExist    []string
		wantNotExist []string
	}{
		{
			name: "no_manifest_is_noop",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{"package.json"},
		},
		{
			name: "default_report_only_mode_preserves_standalone_and_sets_project_run_command",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":                    `{"name":"next"}`,
				"src/app/page.tsx":                                  "export default function Page() {}",
				"data/Catalog.json":                                 `{"items":[]}`,
				"public/logo.png":                                   "logo",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/static/chunks/app.js":                        "chunk",
				".next/cache/webpack/0.pack":                        "cache",
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".cloudrun/serve.js", "--project"},
			wantLabels: []libcnb.Label{
				{Key: "google.web-cache-guard", Value: "true"},
				{Key: "google.web-serve-mode", Value: "project"},
			},
			wantExist: []string{
				".cloudrun/bundle.yaml",
				".cloudrun/serve.js",
				"src/app/page.tsx",
				"data/Catalog.json",
				".next/static/chunks/app.js",
				".next/cache/webpack/0.pack",
				".next/standalone/server.js",
				".next/standalone/node_modules/next/package.json",
			},
		},
		{
			// pnpm prune --prod in a workspace can leave the app without next; project
			// mode can't boot then, so the default start command is kept.
			name: "report_only_without_next_installed_keeps_initial_start_command",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{"package.json", ".cloudrun/serve.js"},
		},
		{
			name: "prune_true_copies_assets_prunes_workspace_and_sets_standalone_command",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"dependency_log.textproto":                          `runtime: "nodejs24"`,
				"dependency_log.binaryproto":                        "\n\bnodejs24",
				"src/app/page.tsx":                                  "export default function Page() {}",
				"public/logo.png":                                   "logo",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/static/chunks/app.js":                        "chunk",
				".next/cache/webpack/0.pack":                        "cache",
				".next/standalone/package.json":                     `{"name":"app"}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".cloudrun/serve.js"},
			wantLabels: []libcnb.Label{
				{Key: "google.web-cache-guard", Value: "true"},
				{Key: "google.web-serve-mode", Value: "standalone"},
			},
			wantExist: []string{
				".cloudrun/bundle.yaml",
				".cloudrun/serve.js",
				"dependency_log.textproto",
				"dependency_log.binaryproto",
				".next/standalone/package.json",
				".next/standalone/server.js",
				".next/standalone/node_modules/next/package.json",
				".next/standalone/public/logo.png",
				".next/standalone/.next/static/chunks/app.js",
			},
			wantNotExist: []string{
				"src",
				"public",
				".next/cache",
				".next/static",
			},
		},
		{
			name: "prune_false_preserves_standalone_and_sets_project_run_command",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":                    `{"name":"next"}`,
				"src/app/page.tsx":                                  "export default function Page() {}",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "false",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".cloudrun/serve.js", "--project"},
			wantLabels: []libcnb.Label{
				{Key: "google.web-cache-guard", Value: "true"},
				{Key: "google.web-serve-mode", Value: "project"},
			},
			wantExist: []string{
				"src/app/page.tsx",
				".cloudrun/serve.js",
				".next/standalone/server.js",
				".next/standalone/node_modules/next/package.json",
			},
		},
		{
			name: "report_only_missing_project_required_server_files_keeps_initial_start_command",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
				// Note: .next/required-server-files.json is missing!
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{".next/standalone/server.js"},
		},
		{
			name: "missing_next_routing_json_when_using_serve_js_keeps_initial_start_command",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
		},
		{
			name: "unknown_version_warns_and_keeps_initial_start_command",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v1"
runConfig:
  runCommand: "node .next/standalone/server.js"
metadata:
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include: [".next/standalone"]
`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
		},
		{
			name: "export_mode_warns_and_stands_down",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
metadata:
  outputMode: "export"
  projectDir: "."
  distDir: "out"
`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
		},
		{
			name: "custom_start_script_stands_down_and_keeps_user_start",
			files: map[string]string{
				"package.json":                                    `{"scripts":{"start":"node custom-server.js"}}`,
				".cloudrun/bundle.yaml":                           validBundleYAML,
				".cloudrun/serve.js":                              "console.log('serve');",
				".cloudrun/next-routing.json":                     `{"version":1}`,
				".next/standalone/server.js":                      "console.log('standalone');",
				".next/standalone/node_modules/next/package.json": `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{".next/standalone/server.js"},
		},
		{
			name: "prestart_script_stands_down_and_keeps_user_start",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"prestart":"prisma migrate deploy","start":"next start"}}`,
				"src/app/page.tsx":                                  "export default function Page() {}",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/package.json":                     `{"name":"app"}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{"src/app/page.tsx", ".next/standalone/server.js"},
		},
		{
			name: "failed_standalone_check_with_valid_fallback_files_uses_project_run_command",
			files: map[string]string{
				"package.json":                     `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":   `{"name":"next"}`,
				".cloudrun/bundle.yaml":            validBundleYAML,
				".cloudrun/serve.js":               "console.log('serve');",
				".cloudrun/next-routing.json":      `{"version":1}`,
				".next/required-server-files.json": `{"version":1}`,
				// Partial standalone dir missing node_modules/next fails CheckStandalone.
				".next/standalone/server.js": "console.log('standalone');",
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".cloudrun/serve.js", "--project"},
			wantLabels: []libcnb.Label{
				{Key: "google.web-cache-guard", Value: "true"},
				{Key: "google.web-serve-mode", Value: "project"},
			},
			wantExist: []string{".next/standalone/server.js"},
		},
		{
			name: "failed_standalone_check_without_fallback_files_keeps_initial_start_command",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": validBundleYAML,
				".cloudrun/serve.js":    "console.log('serve');",
				// Both .next/standalone/server.js and .next/required-server-files.json are missing!
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
		},
		{
			name: "corrupt_next_routing_json_keeps_initial_start_command",
			files: map[string]string{
				"package.json":                                    `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":                           validBundleYAML,
				".cloudrun/serve.js":                              "console.log('serve');",
				".cloudrun/next-routing.json":                     `{not-valid-json`,
				".next/standalone/server.js":                      "console.log('standalone');",
				".next/standalone/node_modules/next/package.json": `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
		},
		{
			name: "report_only_without_project_run_command_keeps_initial_start_command_and_no_labels",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{".next/standalone/server.js"},
		},
		{
			name: "report_only_without_project_run_command_and_user_standalone_start_preserves_standalone",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node .next/standalone/server.js"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{".next/standalone/server.js"},
		},
		{
			name: "failed_standalone_check_with_unincluded_distDir_does_not_delete_user_source",
			files: map[string]string{
				"package.json":        `{"scripts":{"start":"next start"}}`,
				"src/standalone/a.ts": "export const a = 1;",
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "."
  distDir: "src"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
				".cloudrun/serve.js":          "console.log('serve');",
				".cloudrun/next-routing.json": `{"version":1}`,
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist:  []string{"src/standalone/a.ts"},
		},
		{
			name: "non_serve_js_run_command_sets_process_without_serve_js_labels",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .next/standalone/server.js"
metadata:
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
				".next/standalone/package.json":                   `{"name":"app"}`,
				".next/standalone/server.js":                      "console.log('standalone');",
				".next/standalone/node_modules/next/package.json": `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".next/standalone/server.js"},
		},
		{
			name: "monorepo_prune_true_with_app_scoped_root_start_succeeds",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"turbo run start --filter=web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "apps/web"
  distDir: "apps/web/.next"
  serverDir: "apps/web/.next/standalone/apps/web"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - "apps/web/.next/standalone"
      - ".cloudrun"
    copy:
      - from: "apps/web/public"
        to: "apps/web/.next/standalone/apps/web/public"
`,
				".cloudrun/serve.js":                                                  "console.log('serve');",
				".cloudrun/next-routing.json":                                         `{"version":1}`,
				"apps/web/public/favicon.ico":                                         "icon",
				"apps/web/.next/standalone/apps/web/package.json":                     `{"name":"web"}`,
				"apps/web/.next/standalone/apps/web/server.js":                        "console.log('standalone');",
				"apps/web/.next/standalone/apps/web/.next/required-server-files.json": `{"version":1}`,
				"apps/web/.next/standalone/node_modules/next/package.json":            `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
				"GOOGLE_BUILDABLE": "apps/web",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".cloudrun/serve.js"},
			wantLabels: []libcnb.Label{
				{Key: "google.web-cache-guard", Value: "true"},
				{Key: "google.web-serve-mode", Value: "standalone"},
			},
			wantExist: []string{
				"apps/web/.next/standalone/apps/web/package.json",
				"apps/web/.next/standalone/apps/web/server.js",
				"apps/web/.next/standalone/apps/web/public/favicon.ico",
			},
			wantNotExist: []string{
				"apps/web/public",
			},
		},
		{
			name: "monorepo_report_only_with_boot_package_json_present_succeeds",
			files: map[string]string{
				"package.json":                   `{"scripts":{"start":"turbo run start --filter=web"}}`,
				"apps/web/package.json":          `{"name":"web","scripts":{"start":"next start"}}`,
				"node_modules/next/package.json": `{"name":"next"}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "apps/web"
  distDir: "apps/web/.next"
  serverDir: "apps/web/.next/standalone/apps/web"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - "apps/web/.next/standalone"
      - ".cloudrun"
`,
				".cloudrun/serve.js":                                                  "console.log('serve');",
				".cloudrun/next-routing.json":                                         `{"version":1}`,
				"apps/web/.next/required-server-files.json":                           `{"version":1}`,
				"apps/web/.next/standalone/apps/web/server.js":                        "console.log('standalone');",
				"apps/web/.next/standalone/apps/web/.next/required-server-files.json": `{"version":1}`,
				"apps/web/.next/standalone/node_modules/next/package.json":            `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_BUILDABLE": "apps/web",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"node", ".cloudrun/serve.js", "--project"},
			wantLabels: []libcnb.Label{
				{Key: "google.web-cache-guard", Value: "true"},
				{Key: "google.web-serve-mode", Value: "project"},
			},
			wantExist: []string{
				"apps/web/package.json",
				"apps/web/.next/standalone/apps/web/server.js",
			},
		},
		{
			name: "monorepo_root_prestart_script_stands_down_and_keeps_user_start",
			files: map[string]string{
				"package.json":          `{"scripts":{"prestart":"node scripts/init.js","start":"turbo run start --filter=web"}}`,
				"apps/web/package.json": `{"name":"web","scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "apps/web"
  distDir: "apps/web/.next"
  serverDir: "apps/web/.next/standalone/apps/web"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - "apps/web/.next/standalone"
      - ".cloudrun"
`,
				".cloudrun/serve.js":                                                  "console.log('serve');",
				".cloudrun/next-routing.json":                                         `{"version":1}`,
				"apps/web/public/favicon.ico":                                         "icon",
				"apps/web/.next/standalone/apps/web/package.json":                     `{"name":"web"}`,
				"apps/web/.next/standalone/apps/web/server.js":                        "console.log('standalone');",
				"apps/web/.next/standalone/apps/web/.next/required-server-files.json": `{"version":1}`,
				"apps/web/.next/standalone/node_modules/next/package.json":            `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
				"GOOGLE_BUILDABLE": "apps/web",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist: []string{
				"apps/web/public/favicon.ico",
				"apps/web/.next/standalone/apps/web/server.js",
			},
		},
		{
			name: "nx_monorepo_report_only_missing_project_package_json_warns_and_preserves_standalone",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"nx run web:serve"}}`,
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web"}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "apps/web"
  distDir: "apps/web/.next"
  serverDir: "apps/web/.next/standalone/apps/web"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - "apps/web/.next/standalone"
      - ".cloudrun"
`,
				".cloudrun/serve.js":                                                  "console.log('serve');",
				".cloudrun/next-routing.json":                                         `{"version":1}`,
				"apps/web/.next/required-server-files.json":                           `{"version":1}`,
				"apps/web/.next/standalone/apps/web/server.js":                        "console.log('standalone');",
				"apps/web/.next/standalone/apps/web/.next/required-server-files.json": `{"version":1}`,
				"apps/web/.next/standalone/node_modules/next/package.json":            `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_BUILDABLE": "apps/web",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist: []string{
				"apps/web/.next/standalone/apps/web/server.js",
			},
		},
		{
			name: "nx_monorepo_prune_false_missing_project_package_json_warns_and_preserves_standalone",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"nx run web:serve"}}`,
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web"}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "apps/web"
  distDir: "apps/web/.next"
  serverDir: "apps/web/.next/standalone/apps/web"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - "apps/web/.next/standalone"
      - ".cloudrun"
`,
				".cloudrun/serve.js":                                                  "console.log('serve');",
				".cloudrun/next-routing.json":                                         `{"version":1}`,
				"apps/web/.next/required-server-files.json":                           `{"version":1}`,
				"apps/web/.next/standalone/apps/web/server.js":                        "console.log('standalone');",
				"apps/web/.next/standalone/apps/web/.next/required-server-files.json": `{"version":1}`,
				"apps/web/.next/standalone/node_modules/next/package.json":            `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "false",
				"GOOGLE_BUILDABLE": "apps/web",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist: []string{
				"apps/web/.next/standalone/apps/web/server.js",
			},
		},
		{
			name: "nx_monorepo_prune_true_missing_server_package_json_warns_and_skips_pruning",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"nx run web:serve"}}`,
				"nx.json":               `{}`,
				"apps/web/project.json": `{"name":"web"}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  outputMode: "standalone"
  projectDir: "apps/web"
  distDir: "apps/web/.next"
  serverDir: "apps/web/.next/standalone/apps/web"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - "apps/web/.next/standalone"
      - ".cloudrun"
    copy:
      - from: "apps/web/public"
        to: "apps/web/.next/standalone/apps/web/public"
`,
				".cloudrun/serve.js":                                                  "console.log('serve');",
				".cloudrun/next-routing.json":                                         `{"version":1}`,
				"apps/web/public/favicon.ico":                                         "icon",
				"apps/web/.next/required-server-files.json":                           `{"version":1}`,
				"apps/web/.next/standalone/apps/web/server.js":                        "console.log('standalone');",
				"apps/web/.next/standalone/apps/web/.next/required-server-files.json": `{"version":1}`,
				"apps/web/.next/standalone/node_modules/next/package.json":            `{"name":"next"}`,
			},
			envs: map[string]string{
				"GOOGLE_WEB_PRUNE": "true",
				"GOOGLE_BUILDABLE": "apps/web",
			},
			initialCmd: []string{"npm", "run", "start"},
			wantCmd:    []string{"npm", "run", "start"},
			wantExist: []string{
				"apps/web/public/favicon.ico",
				"apps/web/.next/standalone/apps/web/server.js",
			},
			wantNotExist: []string{
				"apps/web/.next/standalone/apps/web/public",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ws := t.TempDir()
			setupWorkspaceFiles(t, ws, tc.files)

			t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
			t.Setenv("GOOGLE_WEB_PRUNE", "")
			t.Setenv("GOOGLE_ENTRYPOINT", "")
			t.Setenv("GOOGLE_BUILDABLE", "")
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			ctx := gcp.NewContext(gcp.WithApplicationRoot(ws))
			if len(tc.initialCmd) > 0 {
				ctx.AddWebProcess(tc.initialCmd)
			}

			if err := BuildFn(ctx); err != nil {
				t.Fatalf("BuildFn() returned error %v, want nil (never fail build)", err)
			}

			if len(ctx.Processes()) != 1 {
				t.Fatalf("BuildFn() len(ctx.Processes()) = %d, want 1", len(ctx.Processes()))
			}
			gotCmd := ctx.Processes()[0].Command
			if diff := cmp.Diff(tc.wantCmd, gotCmd); diff != "" {
				t.Errorf("BuildFn() web process command diff (-want +got):\n%s", diff)
			}

			if diff := cmp.Diff(tc.wantLabels, ctx.Labels()); diff != "" {
				t.Errorf("BuildFn() labels diff (-want +got):\n%s", diff)
			}

			for _, rel := range tc.wantExist {
				if _, err := os.Stat(filepath.Join(ws, filepath.FromSlash(rel))); err != nil {
					t.Errorf("os.Stat(%q) after BuildFn() failed: %v, want file to exist", rel, err)
				}
			}
			for _, rel := range tc.wantNotExist {
				if _, err := os.Lstat(filepath.Join(ws, filepath.FromSlash(rel))); !os.IsNotExist(err) {
					t.Errorf("os.Lstat(%q) after BuildFn() = %v, want os.IsNotExist", rel, err)
				}
			}
		})
	}
}

func TestBuildableContainment(t *testing.T) {
	outsideDir := setupContainmentOutsideDir(t)

	testCases := []struct {
		name          string
		buildable     string
		wantPass      bool
		wantPruned    bool
		wantStandDown bool
		wantCmd       []string
	}{
		{
			name:       "dot_builds_root_normally",
			buildable:  ".",
			wantPass:   true,
			wantPruned: true,
			wantCmd:    []string{"node", ".cloudrun/serve.js"},
		},
		{
			name:       "dot_slash_builds_root_normally",
			buildable:  "./",
			wantPass:   true,
			wantPruned: true,
			wantCmd:    []string{"node", ".cloudrun/serve.js"},
		},
		{
			name:       "root_symlink_builds_root_normally",
			buildable:  "root_link",
			wantPass:   true,
			wantPruned: true,
			wantCmd:    []string{"node", ".cloudrun/serve.js"},
		},
		{
			name:          "absolute_path_opts_out_and_stands_down",
			buildable:     outsideDir,
			wantStandDown: true,
			wantCmd:       []string{"npm", "run", "start"},
		},
		{
			name:          "escaping_symlink_opts_out_and_stands_down",
			buildable:     "escape_dir",
			wantStandDown: true,
			wantCmd:       []string{"npm", "run", "start"},
		},
		{
			name:          "missing_dir_opts_out_and_stands_down",
			buildable:     "apps/missing",
			wantStandDown: true,
			wantCmd:       []string{"npm", "run", "start"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ws := setupContainmentWorkspace(t, outsideDir)

			t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
			t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
			t.Setenv("GOOGLE_WEB_PRUNE", "true")
			t.Setenv("GOOGLE_ENTRYPOINT", "")
			t.Setenv("GOOGLE_BUILDABLE", tc.buildable)

			var logBuf bytes.Buffer
			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(ws),
				gcp.WithLogger(log.New(&logBuf, "", 0)),
			)
			ctx.AddWebProcess([]string{"npm", "run", "start"})

			res, err := DetectFn(ctx)
			if err != nil {
				t.Fatalf("DetectFn() with GOOGLE_BUILDABLE=%q unexpected error: %v", tc.buildable, err)
			}
			if gotPass := res.Result().Pass; gotPass != tc.wantPass {
				t.Errorf("DetectFn() with GOOGLE_BUILDABLE=%q pass = %v, want %v (reason: %s)", tc.buildable, gotPass, tc.wantPass, res.Reason())
			}

			if err := BuildFn(ctx); err != nil {
				t.Fatalf("BuildFn() with GOOGLE_BUILDABLE=%q unexpected error: %v", tc.buildable, err)
			}
			if len(ctx.Processes()) != 1 {
				t.Fatalf("BuildFn() with GOOGLE_BUILDABLE=%q len(ctx.Processes()) = %d, want 1", tc.buildable, len(ctx.Processes()))
			}
			if diff := cmp.Diff(tc.wantCmd, ctx.Processes()[0].Command); diff != "" {
				t.Errorf("BuildFn() with GOOGLE_BUILDABLE=%q web process command diff (-want +got):\n%s", tc.buildable, diff)
			}
			srcPath := filepath.Join(ws, "src")
			_, srcErr := os.Lstat(srcPath)
			if srcErr != nil && !os.IsNotExist(srcErr) {
				t.Fatalf("os.Lstat(%q) with GOOGLE_BUILDABLE=%q unexpected error: %v", srcPath, tc.buildable, srcErr)
			}
			if gotPruned := os.IsNotExist(srcErr); gotPruned != tc.wantPruned {
				t.Errorf("os.IsNotExist(os.Lstat(%q)) with GOOGLE_BUILDABLE=%q = %v (err=%v), want %v", srcPath, tc.buildable, gotPruned, srcErr, tc.wantPruned)
			}
			if gotStandDown := strings.Contains(logBuf.String(), "[webbundle] Standing down ("); gotStandDown != tc.wantStandDown {
				t.Errorf("BuildFn() with GOOGLE_BUILDABLE=%q logged stand-down = %v, want %v (logs: %q)", tc.buildable, gotStandDown, tc.wantStandDown, logBuf.String())
			}
		})
	}
}

func TestBuildableContainmentParentTraversal(t *testing.T) {
	outsideDir := setupContainmentOutsideDir(t)
	ws := setupContainmentWorkspace(t, outsideDir)
	relOutside, err := filepath.Rel(ws, outsideDir)
	if err != nil {
		t.Fatalf("filepath.Rel(%q, %q) failed: %v", ws, outsideDir, err)
	}

	t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
	t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
	t.Setenv("GOOGLE_WEB_PRUNE", "true")
	t.Setenv("GOOGLE_ENTRYPOINT", "")
	t.Setenv("GOOGLE_BUILDABLE", relOutside)

	var logBuf bytes.Buffer
	ctx := gcp.NewContext(
		gcp.WithApplicationRoot(ws),
		gcp.WithLogger(log.New(&logBuf, "", 0)),
	)
	ctx.AddWebProcess([]string{"npm", "run", "start"})

	res, err := DetectFn(ctx)
	if err != nil {
		t.Fatalf("DetectFn() with GOOGLE_BUILDABLE=%q unexpected error: %v", relOutside, err)
	}
	if gotPass := res.Result().Pass; gotPass {
		t.Errorf("DetectFn() with GOOGLE_BUILDABLE=%q pass = %v, want false (reason: %s)", relOutside, gotPass, res.Reason())
	}

	if err := BuildFn(ctx); err != nil {
		t.Fatalf("BuildFn() with GOOGLE_BUILDABLE=%q unexpected error: %v", relOutside, err)
	}
	if len(ctx.Processes()) != 1 {
		t.Fatalf("BuildFn() with GOOGLE_BUILDABLE=%q len(ctx.Processes()) = %d, want 1", relOutside, len(ctx.Processes()))
	}
	wantCmd := []string{"npm", "run", "start"}
	if diff := cmp.Diff(wantCmd, ctx.Processes()[0].Command); diff != "" {
		t.Errorf("BuildFn() with GOOGLE_BUILDABLE=%q web process command diff (-want +got):\n%s", relOutside, diff)
	}
	srcPath := filepath.Join(ws, "src")
	if _, err := os.Lstat(srcPath); err != nil {
		t.Errorf("os.Lstat(%q) with GOOGLE_BUILDABLE=%q = %v, want nil (src preserved on stand-down)", srcPath, relOutside, err)
	}
	if !strings.Contains(logBuf.String(), "[webbundle] Standing down (") {
		t.Errorf("BuildFn() with GOOGLE_BUILDABLE=%q logs = %q, want stand-down warning", relOutside, logBuf.String())
	}
}

func TestBuildWebFramework(t *testing.T) {
	testCases := []struct {
		name                string
		files               map[string]string
		envs                map[string]string
		readOnlyDirs        []string
		want                *builderoutput.WebFramework
		wantPositiveRemoved bool
		wantPositiveKept    bool
	}{
		{
			name: "no_manifest_leaves_web_framework_nil",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
			},
			want: nil,
		},
		{
			name: "export_mode",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
metadata:
  outputMode: "export"
  projectDir: "."
  distDir: "out"
`,
			},
			want: &builderoutput.WebFramework{
				ServeMode: builderoutput.WebFrameworkServeModeExport,
			},
		},
		{
			name: "invalid_bundle_yaml",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v1"`,
			},
			want: &builderoutput.WebFramework{
				ServeMode: builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "invalid_buildable_stand_down",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": validBundleYAML,
			},
			envs: map[string]string{"GOOGLE_BUILDABLE": "../outside"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "custom_server_stand_down",
			files: map[string]string{
				"package.json":          `{"scripts":{"start":"node custom-server.js"}}`,
				".cloudrun/bundle.yaml": validBundleYAML,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "prestart_script_stand_down",
			files: map[string]string{
				"package.json":          `{"scripts":{"prestart":"prisma migrate deploy","start":"next start"}}`,
				".cloudrun/bundle.yaml": validBundleYAML,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "corrupt_runtime_manifest",
			files: map[string]string{
				"package.json":                `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":       validBundleYAML,
				".cloudrun/serve.js":          "console.log('serve');",
				".cloudrun/next-routing.json": `{invalid`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "missing_serve_js",
			files: map[string]string{
				"package.json":                `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":       validBundleYAML,
				".cloudrun/next-routing.json": `{"version":1}`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "check_standalone_fail_with_project_fallback",
			files: map[string]string{
				"package.json":                     `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":   `{"name":"next"}`,
				".cloudrun/bundle.yaml":            validBundleYAML,
				".cloudrun/serve.js":               "console.log('serve');",
				".cloudrun/next-routing.json":      `{"version":1}`,
				".next/required-server-files.json": `{"version":1}`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeProject,
				PruneMode:      builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:    builderoutput.WebFrameworkPruneResultFailed,
			},
		},
		{
			name: "check_standalone_fail_without_fallback",
			files: map[string]string{
				"package.json":                `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":       validBundleYAML,
				".cloudrun/serve.js":          "console.log('serve');",
				".cloudrun/next-routing.json": `{"version":1}`,
			},
			envs: map[string]string{"GOOGLE_WEB_PRUNE": "true"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
				PruneMode:      builderoutput.WebFrameworkPruneModeEnforced,
				PruneResult:    builderoutput.WebFrameworkPruneResultFailed,
			},
		},
		{
			name: "missing_boot_package_json_enforced",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{"GOOGLE_WEB_PRUNE": "true"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
				PruneMode:      builderoutput.WebFrameworkPruneModeEnforced,
			},
		},
		{
			name: "merge_copy_fail_with_project_fallback",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":                    `{"name":"next"}`,
				"public/logo.png":                                   "logo",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/standalone/package.json":                     `{"name":"app"}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs:         map[string]string{"GOOGLE_WEB_PRUNE": "true"},
			readOnlyDirs: []string{".next/standalone"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeProject,
				PruneMode:      builderoutput.WebFrameworkPruneModeEnforced,
				PruneResult:    builderoutput.WebFrameworkPruneResultFailed,
			},
		},
		{
			name: "report_only_without_project_run_command_unchanged",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node .next/standalone/server.js"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  adapterVersion: "0.1.0"
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "0.1.0",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
				PruneMode:      builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:    builderoutput.WebFrameworkPruneResultDone,
			},
			wantPositiveRemoved: true,
			wantPositiveKept:    true,
		},
		{
			name: "prune_fail_unchanged",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"locked/file.txt":                                   "cannot delete",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/package.json":                     `{"name":"app"}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs:         map[string]string{"GOOGLE_WEB_PRUNE": "true"},
			readOnlyDirs: []string{"locked"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
				PruneMode:      builderoutput.WebFrameworkPruneModeEnforced,
				PruneResult:    builderoutput.WebFrameworkPruneResultFailed,
			},
		},
		{
			name: "report_only_done_with_untraced_data_files",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":                    `{"name":"next"}`,
				"data/catalog.json":                                 `{"items":[]}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion:         "15.10.1",
				ServeMode:              builderoutput.WebFrameworkServeModeProject,
				PruneMode:              builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:            builderoutput.WebFrameworkPruneResultDone,
				PruneUntracedDataFiles: true,
			},
			wantPositiveRemoved: true,
			wantPositiveKept:    true,
		},
		{
			name: "report_only_done_without_untraced_data_files",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":                    `{"name":"next"}`,
				"src/app/page.tsx":                                  "export default function Page() {}",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeProject,
				PruneMode:      builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:    builderoutput.WebFrameworkPruneResultDone,
			},
			wantPositiveRemoved: true,
			wantPositiveKept:    true,
		},
		{
			name: "enforced_done_standalone",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"src/app/page.tsx":                                  "export default function Page() {}",
				"public/logo.png":                                   "logo",
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/static/chunks/app.js":                        "chunk",
				".next/standalone/package.json":                     `{"name":"app"}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{"GOOGLE_WEB_PRUNE": "true"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeStandalone,
				PruneMode:      builderoutput.WebFrameworkPruneModeEnforced,
				PruneResult:    builderoutput.WebFrameworkPruneResultDone,
			},
			wantPositiveRemoved: true,
			wantPositiveKept:    true,
		},
		{
			name: "prune_off_done_project",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				"node_modules/next/package.json":                    `{"name":"next"}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/required-server-files.json":                  `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{"GOOGLE_WEB_PRUNE": "false"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeProject,
				PruneMode:      builderoutput.WebFrameworkPruneModeOff,
				PruneResult:    builderoutput.WebFrameworkPruneResultDone,
			},
		},
		{
			name: "report_only_missing_project_fallback_unchanged",
			files: map[string]string{
				"package.json":                                      `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml":                             validBundleYAML,
				".cloudrun/serve.js":                                "console.log('serve');",
				".cloudrun/next-routing.json":                       `{"version":1}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "15.10.1",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
				PruneMode:      builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:    builderoutput.WebFrameworkPruneResultDone,
			},
			wantPositiveRemoved: true,
			wantPositiveKept:    true,
		},
		{
			name: "enforced_unparsable_run_command_unchanged",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"next start"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: 'node "unterminated'
metadata:
  adapterVersion: "0.1.0"
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
				".next/standalone/package.json":                     `{"name":"app"}`,
				".next/standalone/server.js":                        "console.log('standalone');",
				".next/standalone/.next/required-server-files.json": `{"version":1}`,
				".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
			},
			envs: map[string]string{"GOOGLE_WEB_PRUNE": "true"},
			want: &builderoutput.WebFramework{
				AdapterVersion: "0.1.0",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
				PruneMode:      builderoutput.WebFrameworkPruneModeEnforced,
				PruneResult:    builderoutput.WebFrameworkPruneResultDone,
			},
			wantPositiveRemoved: true,
			wantPositiveKept:    true,
		},
		{
			name: "adapter_version_prerelease_preserved",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node custom-server.js"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  adapterVersion: "0.2.0-beta.1+build.3"
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "0.2.0-beta.1+build.3",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "adapter_version_oversized_scrubbed_to_custom",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node custom-server.js"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  adapterVersion: "` + strings.Repeat("a", 65) + `"
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "custom",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "adapter_version_invalid_chars_scrubbed_to_custom",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node custom-server.js"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  adapterVersion: "0.1.0 $(id)"
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
			},
			want: &builderoutput.WebFramework{
				AdapterVersion: "custom",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name: "adapter_version_whitespace_only_stays_empty",
			files: map[string]string{
				"package.json": `{"scripts":{"start":"node custom-server.js"}}`,
				".cloudrun/bundle.yaml": `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
metadata:
  adapterVersion: "   "
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
`,
			},
			want: &builderoutput.WebFramework{
				ServeMode: builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ws := t.TempDir()
			setupWorkspaceFiles(t, ws, tc.files)

			for _, rel := range tc.readOnlyDirs {
				dir := filepath.Join(ws, filepath.FromSlash(rel))
				if err := os.Chmod(dir, 0555); err != nil {
					t.Fatalf("os.Chmod(%q, 0555) failed: %v", dir, err)
				}
				t.Cleanup(func() {
					_ = os.Chmod(dir, 0755)
				})
			}

			t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
			t.Setenv("GOOGLE_WEB_PRUNE", "")
			t.Setenv("GOOGLE_ENTRYPOINT", "")
			t.Setenv("GOOGLE_BUILDABLE", "")
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			ctx := gcp.NewContext(gcp.WithApplicationRoot(ws))
			if err := BuildFn(ctx); err != nil {
				t.Fatalf("BuildFn(%s) returned error %v, want nil", tc.name, err)
			}

			got := ctx.WebFramework()
			if tc.want == nil {
				if got != nil {
					t.Errorf("BuildFn(%s) WebFramework = %+v, want nil", tc.name, got)
				}
				return
			}
			if got == nil {
				t.Fatalf("BuildFn(%s) WebFramework = nil, want %+v", tc.name, tc.want)
			}
			if tc.wantPositiveRemoved {
				if got.PruneRemovedBytes <= 0 {
					t.Errorf("BuildFn(%s) PruneRemovedBytes = %d, want > 0", tc.name, got.PruneRemovedBytes)
				}
				got.PruneRemovedBytes = 0
			}
			if tc.wantPositiveKept {
				if got.PruneKeptBytes <= 0 {
					t.Errorf("BuildFn(%s) PruneKeptBytes = %d, want > 0", tc.name, got.PruneKeptBytes)
				}
				got.PruneKeptBytes = 0
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("BuildFn(%s) WebFramework diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestRecordedAdapterVersion(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "whitespace_only", input: "  \t\n ", want: ""},
		{name: "semver", input: "0.1.0", want: "0.1.0"},
		{name: "semver_prerelease_and_build", input: "0.2.0-beta.1+build.3", want: "0.2.0-beta.1+build.3"},
		{name: "dist_tag_with_underscore", input: "next_16-rc.1", want: "next_16-rc.1"},
		{name: "trimmed_valid", input: " 0.1.0 ", want: "0.1.0"},
		{name: "max_length_64", input: strings.Repeat("a", 64), want: strings.Repeat("a", 64)},
		{name: "oversized_65", input: strings.Repeat("a", 65), want: "custom"},
		{name: "oversized_50k", input: strings.Repeat("a", 50000), want: "custom"},
		{name: "space_inside", input: "0.1.0 extra", want: "custom"},
		{name: "newline_inside", input: "0.1.0\ninjected", want: "custom"},
		{name: "control_char", input: "0.1.0\x00", want: "custom"},
		{name: "shell_chars", input: "$(id)", want: "custom"},
		{name: "path_slash", input: "../local/adapter", want: "custom"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recordedAdapterVersion(tc.input); got != tc.want {
				t.Errorf("recordedAdapterVersion(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

const validBundleYAML = `version: "v2"
runConfig:
  runCommand: "node .cloudrun/serve.js"
  projectRunCommand: "node .cloudrun/serve.js --project"
metadata:
  adapterPackageName: "@apphosting/adapter-nextjs"
  adapterVersion: "15.10.1"
  framework: "nextjs"
  frameworkVersion: "15.2.0"
  outputMode: "standalone"
  projectDir: "."
  distDir: ".next"
  serverDir: ".next/standalone"
  runtimeManifest: ".cloudrun/next-routing.json"
outputFiles:
  serverApp:
    include:
      - ".next/standalone"
      - ".cloudrun"
    copy:
      - from: "public"
        to: ".next/standalone/public"
      - from: ".next/static"
        to: ".next/standalone/.next/static"
`

func setupWorkspaceFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
			t.Fatalf("MkdirAll(%q) failed: %v", abs, err)
		}
		if err := os.WriteFile(abs, []byte(content), 0644); err != nil {
			t.Fatalf("WriteFile(%q) failed: %v", abs, err)
		}
	}
}

func setupContainmentOutsideDir(t *testing.T) string {
	t.Helper()
	outsideDir := t.TempDir()
	setupWorkspaceFiles(t, outsideDir, map[string]string{
		"next.config.mjs": "export default {};",
		"package.json":    `{"dependencies":{"next":"16.4.3"},"scripts":{"start":"next start"}}`,
	})
	return outsideDir
}

func setupContainmentWorkspace(t *testing.T, outsideDir string) string {
	t.Helper()
	ws := t.TempDir()
	setupWorkspaceFiles(t, ws, map[string]string{
		"next.config.mjs":                                   "export default {};",
		"package.json":                                      `{"scripts":{"start":"next start"}}`,
		"src/app/page.tsx":                                  "export default function Page() {}",
		"public/logo.png":                                   "logo",
		".cloudrun/bundle.yaml":                             validBundleYAML,
		".cloudrun/serve.js":                                "console.log('serve');",
		".cloudrun/next-routing.json":                       `{"version":1}`,
		".next/static/chunks/app.js":                        "chunk",
		".next/standalone/package.json":                     `{"name":"app"}`,
		".next/standalone/server.js":                        "console.log('standalone');",
		".next/standalone/.next/required-server-files.json": `{"version":1}`,
		".next/standalone/node_modules/next/package.json":   `{"name":"next"}`,
	})
	for link, target := range map[string]string{
		"root_link":  ".",
		"escape_dir": outsideDir,
	} {
		linkPath := filepath.Join(ws, link)
		if err := os.Symlink(target, linkPath); err != nil {
			t.Fatalf("os.Symlink(%q, %q) failed: %v", target, linkPath, err)
		}
	}
	return ws
}
