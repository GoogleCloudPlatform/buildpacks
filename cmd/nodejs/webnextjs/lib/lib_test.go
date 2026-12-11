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
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	bmd "github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/builderoutput"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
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
				"next.config.js": "",
				"package.json":   `{"dependencies": {"next": "^16.4.0"}}`,
			},
			want: 100,
		},
		{
			name: "fah_platform_opts_out_even_with_gate_on",
			files: map[string]string{
				"next.config.js": "",
				"package.json":   `{"dependencies": {"next": "^16.4.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "X_GOOGLE_TARGET_PLATFORM=fah"},
			want: 100,
		},
		{
			name: "dev_mode_opts_out_even_with_gate_on",
			files: map[string]string{
				"next.config.js": "",
				"package.json":   `{"dependencies": {"next": "^16.4.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_DEVMODE=true"},
			want: 100,
		},
		{
			name: "gae_platform_opts_out",
			files: map[string]string{
				"next.config.js": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "X_GOOGLE_TARGET_PLATFORM=gae"},
			want: 100,
		},
		{
			name: "opts_in_with_next_config_js",
			files: map[string]string{
				"next.config.js": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_config_mjs",
			files: map[string]string{
				"next.config.mjs": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_config_cjs",
			files: map[string]string{
				"next.config.cjs": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_config_ts",
			files: map[string]string{
				"next.config.ts": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_config_mts",
			files: map[string]string{
				"next.config.mts": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_dependency_no_lockfile",
			files: map[string]string{
				"package.json": `{"dependencies": {"next": "^16.4.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_next_dev_dependency",
			files: map[string]string{
				"package.json": `{"devDependencies": {"next": "^16.4.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 0,
		},
		{
			name: "opts_in_with_google_buildable",
			files: map[string]string{
				"apps/web/next.config.ts": "",
				"package.json":            `{"private": true}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			want: 0,
		},
		{
			name: "opts_out_when_not_nextjs",
			files: map[string]string{
				"package.json": `{"dependencies": {"express": "^4.18.0"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			want: 100,
		},
		{
			name: "opts_out_in_non_nx_monorepo_when_app_package_json_has_no_next",
			files: map[string]string{
				"package.json":              `{"devDependencies": {"next": "16.4.3"}}`,
				"services/api/package.json": `{"dependencies": {"express": "4.19.0"}, "scripts": {"build": "tsc"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=services/api"},
			want: 100,
		},
		{
			name: "opts_in_in_nx_monorepo_when_next_in_root_package_json",
			files: map[string]string{
				"nx.json":               `{}`,
				"package.json":          `{"dependencies": {"next": "16.4.3"}}`,
				"apps/web/package.json": `{"name": "web"}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			want: 0,
		},
		{
			name: "opts_in_in_monorepo_when_app_has_no_package_json_and_root_has_next",
			files: map[string]string{
				"package.json":        `{"dependencies": {"next": "16.4.3"}}`,
				"apps/web/src/app.ts": "console.log('hi')",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			want: 0,
		},
		{
			name: "opts_in_when_google_buildable_is_dot",
			files: map[string]string{
				"next.config.ts": "",
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=."},
			want: 0,
		},
		{
			name: "opts_in_when_google_buildable_is_dot_slash",
			files: map[string]string{
				"package.json": `{"dependencies": {"next": "16.4.3"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=./"},
			want: 0,
		},
		{
			name: "opts_out_when_google_buildable_escapes_root",
			files: map[string]string{
				"package.json": `{"dependencies": {"next": "16.4.3"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=../outside"},
			want: 100,
		},
		{
			name: "opts_out_when_google_buildable_is_absolute",
			files: map[string]string{
				"package.json": `{"dependencies": {"next": "16.4.3"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=/etc"},
			want: 100,
		},
		{
			name: "opts_out_when_google_buildable_missing_dir",
			files: map[string]string{
				"package.json": `{"dependencies": {"next": "16.4.3"}}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/missing"},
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
		name             string
		files            map[string]string
		envs             []string
		mocks            []*mockprocess.Mock
		wantInstallCmd   string
		wantMetadata     map[bmd.MetadataID]bmd.MetadataValue
		wantLogSubstring string
	}{
		{
			name: "happy_path_default_adapter_version",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "^16.4.0"}
				}`,
				"package-lock.json": `{
					"packages": {
						"node_modules/next": {"version": "16.4.3"}
					}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
				bmd.AdapterName:      "@google-cloud/adapter-nextjs",
				bmd.AdapterVersion:   "0.1.0",
			},
		},
		{
			name: "happy_path_bun_lock_and_custom_adapter_tgz",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start -p $PORT"},
					"dependencies": {"next": "^16.3.5"}
				}`,
				"bun.lock": `{
					"lockfileVersion": 1,
					"packages": {
						"next": ["next@16.4.3", "", {}, "sha512-xyz"],
					},
				}`,
			},
			envs: []string{
				"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA",
				"GOOGLE_NEXTJS_ADAPTER_VERSION=/tmp/google-cloud-adapter-nextjs-0.1.0.tgz",
			},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter /tmp/google-cloud-adapter-nextjs-0.1.0.tgz",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
				bmd.AdapterName:      "@google-cloud/adapter-nextjs",
				bmd.AdapterVersion:   "custom",
			},
		},
		{
			name: "happy_path_no_lockfile_uses_lowest_range_version",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {"next": ">=16.3.5 <17.0.0"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.3.5",
			},
		},
		{
			name: "nx_monorepo_yarn_lock_resolves_next_version_from_root_package_json",
			files: map[string]string{
				"nx.json": `{}`,
				"package.json": `{
					"dependencies": {"next": "^16.4.0"}
				}`,
				"yarn.lock": "next@^16.4.0:\n  version \"16.4.3\"\n",
				"apps/web/package.json": `{
					"name": "web",
					"scripts": {"build": "next build"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
			},
		},
		{
			name: "pnpm_v9_monorepo_importers_resolves_locked_next_version",
			files: map[string]string{
				"package.json": `{
					"private": true
				}`,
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
				"apps/web/package.json": `{
					"name": "web",
					"scripts": {"build": "next build"},
					"dependencies": {"next": "^16.0.0"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
			},
		},
		{
			name: "npm_monorepo_non_hoisted_resolves_workspace_next_version",
			files: map[string]string{
				"package.json": `{
					"private": true,
					"workspaces": ["apps/*"]
				}`,
				"package-lock.json": `{
					"lockfileVersion": 3,
					"packages": {
						"apps/web/node_modules/next": {"version": "16.4.3"}
					}
				}`,
				"apps/web/package.json": `{
					"name": "web",
					"scripts": {"build": "next build"},
					"dependencies": {"next": "^16.0.0"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
			},
		},
		{
			name: "npm_monorepo_hoisted_resolves_root_next_version",
			files: map[string]string{
				"package.json": `{
					"private": true,
					"workspaces": ["apps/*"]
				}`,
				"package-lock.json": `{
					"lockfileVersion": 3,
					"packages": {
						"node_modules/next": {"version": "16.4.3"}
					}
				}`,
				"apps/web/package.json": `{
					"name": "web",
					"scripts": {"build": "next build"},
					"dependencies": {"next": "^16.0.0"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
			},
		},
		{
			name: "project_npmrc_with_artifact_registry_succeeds",
			files: map[string]string{
				".npmrc": "registry=https://us-central1-npm.pkg.dev/my-project/my-repo/\n//us-central1-npm.pkg.dev/my-project/my-repo/:always-auth=true\n",
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.3"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
			},
		},
		{
			name: "stands_down_when_ar_npmrc_generation_fails",
			files: map[string]string{
				".npmrc/unreadable": "dir",
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.3"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: failed to generate Artifact Registry credentials",
		},
		{
			name: "stands_down_on_next_below_16_3_5",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {"next": "^15.2.0"}
				}`,
				"package-lock.json": `{
					"packages": {
						"node_modules/next": {"version": "15.2.0"}
					}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: resolved Next.js version \"15.2.0\" is outside the supported range",
		},
		{
			name: "stands_down_on_next_16_3_4",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {"next": "16.3.4"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: resolved Next.js version \"16.3.4\" is outside the supported range",
		},
		{
			name: "stands_down_on_next_17",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {"next": "17.0.0-canary.1"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: resolved Next.js version \"17.0.0-canary.1\" is outside the supported range",
		},
		{
			name: "stands_down_on_next_16_3_5_prerelease",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {"next": "16.3.5-canary.1"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: resolved Next.js version \"16.3.5-canary.1\" is outside the supported range",
		},
		{
			name: "happy_path_next_16_prerelease",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.5.0-canary.28"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.5.0-canary.28",
			},
		},
		{
			name: "stands_down_on_google_function_target",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {"next": "16.4.0"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_FUNCTION_TARGET=myFunc"},
			wantLogSubstring: "Standing down: GOOGLE_FUNCTION_TARGET is set",
		},
		{
			name: "stands_down_on_apphosting_adapter_nextjs",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build"},
					"dependencies": {
						"next": "16.4.0",
						"@apphosting/adapter-nextjs": "14.0.0"
					}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: @apphosting/adapter-nextjs is listed in package.json",
		},
		{
			name: "stands_down_on_custom_server_start_script",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "node custom-server.js"},
					"dependencies": {"next": "16.4.0"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: `Standing down: package.json "start" script "node custom-server.js" runs a custom server`,
		},
		{
			name: "stands_down_on_prestart_script",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "prestart": "prisma migrate deploy", "start": "next start"},
					"dependencies": {"next": "16.4.0"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: `Standing down: package.json defines a "prestart" script "prisma migrate deploy"`,
		},
		{
			name: "stands_down_on_monorepo_root_prestart_script",
			files: map[string]string{
				"package.json": `{
					"scripts": {"prestart": "node scripts/init.js", "start": "turbo run start --filter=web"}
				}`,
				"apps/web/package.json": `{
					"name": "web",
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.0"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=apps/web"},
			wantLogSubstring: `Standing down: root package.json defines a "prestart" script "node scripts/init.js"`,
		},
		{
			name: "stands_down_on_procfile",
			files: map[string]string{
				"Procfile": "web: node server.js",
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.0"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			wantLogSubstring: "Standing down: Procfile is present",
		},
		{
			name: "fails_open_when_adapter_install_fails",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.0"}
				}`,
			},
			envs: []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA"},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0`, mockprocess.WithExitCode(1), mockprocess.WithStderr("npm ERR! 404")),
			},
			wantInstallCmd:   "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantLogSubstring: "Standing down: failed to install @google-cloud/adapter-nextjs@0.1.0",
		},
		{
			name: "happy_path_google_buildable_dot",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.3"}
				}`,
			},
			envs:           []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=./"},
			wantInstallCmd: "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0",
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{
				bmd.FrameworkName:    "nextjs",
				bmd.FrameworkVersion: "16.4.3",
			},
		},
		{
			name: "stands_down_on_google_buildable_traversal",
			files: map[string]string{
				"package.json": `{
					"scripts": {"build": "next build", "start": "next start"},
					"dependencies": {"next": "16.4.3"}
				}`,
			},
			envs:             []string{"GOOGLE_WEB_FRAMEWORKS=true", "X_GOOGLE_RELEASE_TRACK=ALPHA", "GOOGLE_BUILDABLE=../outside"},
			wantLogSubstring: `Standing down: GOOGLE_BUILDABLE="../outside" is not a relative path inside the application root`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			installCmd := tc.wantInstallCmd
			if installCmd == "" {
				installCmd = "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0"
			}
			mocks := tc.mocks
			if mocks == nil {
				mocks = []*mockprocess.Mock{
					mockprocess.New(installCmd, mockprocess.WithStdout("installed adapter")),
				}
			}
			opts := []bpt.Option{
				bpt.WithTestName(tc.name),
				bpt.WithFiles(tc.files),
				bpt.WithEnvs(tc.envs...),
				bpt.WithExecMocks(mocks...),
			}
			result, err := bpt.RunBuild(t, BuildFn, opts...)
			if err != nil {
				t.Fatalf("RunBuild unexpected error: %v, output: %s", err, result.Output)
			}
			if result.ExitCode != 0 {
				t.Fatalf("ExitCode = %d, want 0; output: %s", result.ExitCode, result.Output)
			}
			wantExecuted := tc.wantInstallCmd != ""
			if got := result.CommandExecuted(installCmd); got != wantExecuted {
				t.Errorf("result.CommandExecuted(%q) = %v, want %v; output: %s", installCmd, got, wantExecuted, result.Output)
			}
			if tc.wantLogSubstring != "" && !strings.Contains(result.Output, tc.wantLogSubstring) {
				t.Errorf("BuildFn() output = %q, want substring %q", result.Output, tc.wantLogSubstring)
			}
			for id, wantVal := range tc.wantMetadata {
				if got := result.MetadataAdded()[id]; got != wantVal {
					t.Errorf("metadata[%s] = %q, want %q", bmd.MetadataIDNames[id], got, wantVal)
				}
			}
		})
	}
}

func TestBuildLayerEnvironmentAndStaleCloudRunRemoval(t *testing.T) {
	appDir := t.TempDir()
	bpDir := t.TempDir()

	eCmd, err := mockprocess.NewExecCmd(
		mockprocess.New(`npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0`, mockprocess.WithStdout("installed")),
	)
	if err != nil {
		t.Fatal(err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(bpDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWd)
	})

	// Create stale /workspace/.cloudrun/bundle.yaml to verify BuildFn removes it.
	staleBundle := filepath.Join(appDir, ".cloudrun", "bundle.yaml")
	if err := os.MkdirAll(filepath.Dir(staleBundle), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleBundle, []byte("version: '1'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(`{"dependencies":{"next":"16.4.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")

	ctx := gcp.NewContext(
		gcp.WithApplicationRoot(appDir),
		gcp.WithBuildpackRoot(bpDir),
		gcp.WithExecCmd(eCmd),
	)
	if err := BuildFn(ctx); err != nil {
		t.Fatalf("BuildFn failed: %v", err)
	}

	// 1. Verify /workspace/.cloudrun was removed.
	if _, err := os.Stat(filepath.Join(appDir, ".cloudrun")); !os.IsNotExist(err) {
		t.Errorf("os.Stat(.cloudrun) err = %v, want os.ErrNotExist", err)
	}

	// 2. Verify layer build environment variables and build-only flags.
	layer := &libcnb.Layer{
		Name: adapterLayerName,
		Path: filepath.Join(bpDir, adapterLayerName),
	}
	if err := gcp.BuildLayer(ctx, layer); err != nil {
		t.Fatal(err)
	}
	if layer.Launch {
		t.Errorf("layer.Launch = true, want false (build-only layer)")
	}
	if layer.Cache {
		t.Errorf("layer.Cache = true, want false (build-only layer)")
	}
	configureAdapterLayerEnv(layer, appDir)

	wantEnvs := map[string]string{
		"NEXT_ADAPTER_PATH.default":              filepath.Join(layer.Path, "node_modules", "@google-cloud", "adapter-nextjs"),
		"NEXT_PRIVATE_OUTPUT_TRACE_ROOT.default": appDir,
		"NEXT_TELEMETRY_DISABLED.default":        "1",
		nodejs.EnvWebAdapterActive + ".override": "true",
	}
	for k, want := range wantEnvs {
		if got := layer.BuildEnvironment[k]; got != want {
			t.Errorf("BuildEnvironment[%q] = %q, want %q", k, got, want)
		}
	}
}

func TestBuildCopiesProjectNPMRCToAdapterLayer(t *testing.T) {
	testCases := []struct {
		name string
		// npmrc is the content of the app's .npmrc; empty means no file.
		npmrc string
	}{
		{
			name:  "copies_project_npmrc",
			npmrc: "registry=https://us-central1-npm.pkg.dev/my-project/my-repo/\n@acme:registry=https://npm.example.com/\n",
		},
		{
			name: "no_project_npmrc",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			appDir := t.TempDir()
			bpDir := t.TempDir()
			homeDir := t.TempDir()

			// An existing user-level .npmrc makes ar.GenerateNPMConfig skip
			// credential generation, which keeps the test hermetic.
			if err := os.WriteFile(filepath.Join(homeDir, ".npmrc"), nil, 0644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", homeDir)

			if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(`{"dependencies":{"next":"16.4.0"}}`), 0644); err != nil {
				t.Fatal(err)
			}
			if tc.npmrc != "" {
				if err := os.WriteFile(filepath.Join(appDir, ".npmrc"), []byte(tc.npmrc), 0644); err != nil {
					t.Fatal(err)
				}
			}

			eCmd, err := mockprocess.NewExecCmd(
				mockprocess.New(`npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0`, mockprocess.WithStdout("installed")),
			)
			if err != nil {
				t.Fatal(err)
			}

			// The adapter layer path is relative to the working directory when no
			// layers directory is configured.
			origWd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(bpDir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = os.Chdir(origWd)
			})

			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(appDir),
				gcp.WithBuildpackRoot(bpDir),
				gcp.WithExecCmd(eCmd),
			)
			if err := BuildFn(ctx); err != nil {
				t.Fatalf("BuildFn failed: %v", err)
			}

			layerNPMRC := filepath.Join(bpDir, adapterLayerName, ".npmrc")
			got, err := os.ReadFile(layerNPMRC)
			if tc.npmrc == "" {
				if !os.IsNotExist(err) {
					t.Errorf("os.ReadFile(%q) err = %v, want os.ErrNotExist", layerNPMRC, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", layerNPMRC, err)
			}
			if string(got) != tc.npmrc {
				t.Errorf("adapter layer .npmrc = %q, want %q", got, tc.npmrc)
			}
		})
	}
}

func TestBuildableSymlinkAndTraversalContainment(t *testing.T) {
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "next.config.js"), []byte("module.exports = {};"), 0644); err != nil {
		t.Fatalf("os.WriteFile(outside next.config.js) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "package.json"), []byte(`{"dependencies":{"next":"16.4.3"}}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(outside package.json) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "package.json"), []byte(`{"dependencies":{"express":"4.19.0"}}`), 0644); err != nil {
		t.Fatalf("os.WriteFile(root package.json) failed: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(rootDir, "escape_dir")); err != nil {
		t.Fatalf("os.Symlink(escape_dir) failed: %v", err)
	}
	relOutside, err := filepath.Rel(rootDir, outsideDir)
	if err != nil {
		t.Fatalf("filepath.Rel(%q, %q) failed: %v", rootDir, outsideDir, err)
	}

	testCases := []struct {
		name      string
		buildable string
	}{
		{name: "escaping_symlink", buildable: "escape_dir"},
		{name: "parent_traversal", buildable: relOutside},
		{name: "absolute_path", buildable: outsideDir},
		{name: "missing_dir", buildable: "apps/missing"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GOOGLE_WEB_FRAMEWORKS", "true")
			t.Setenv("X_GOOGLE_RELEASE_TRACK", "ALPHA")
			t.Setenv("GOOGLE_BUILDABLE", tc.buildable)

			var logBuf bytes.Buffer
			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(rootDir),
				gcp.WithLogger(log.New(&logBuf, "", 0)),
			)
			res, err := DetectFn(ctx)
			if err != nil {
				t.Fatalf("%s: DetectFn() unexpected error: %v", tc.name, err)
			}
			if res.Result().Pass {
				t.Errorf("%s: DetectFn() passed with GOOGLE_BUILDABLE=%q, want opt-out", tc.name, tc.buildable)
			}

			if err := BuildFn(ctx); err != nil {
				t.Fatalf("%s: BuildFn() unexpected error: %v", tc.name, err)
			}
			if !strings.Contains(logBuf.String(), "[webnextjs] Standing down:") {
				t.Errorf("%s: BuildFn() logs = %q, want stand-down warning", tc.name, logBuf.String())
			}
		})
	}
}

func TestBuildMetadata(t *testing.T) {
	const nextApp = `{"scripts": {"start": "next start"}, "dependencies": {"next": "16.4.0"}}`
	nextMetadata := map[bmd.MetadataID]bmd.MetadataValue{bmd.FrameworkName: "nextjs", bmd.FrameworkVersion: "16.4.0"}
	activeMetadata := func(fwVer, adapterVer bmd.MetadataValue) map[bmd.MetadataID]bmd.MetadataValue {
		return map[bmd.MetadataID]bmd.MetadataValue{
			bmd.FrameworkName:    "nextjs",
			bmd.FrameworkVersion: fwVer,
			bmd.AdapterName:      "@google-cloud/adapter-nextjs",
			bmd.AdapterVersion:   adapterVer,
		}
	}

	testCases := []struct {
		name  string
		files map[string]string
		envs  map[string]string
		// userNPMRC creates ~/.npmrc, which makes ar.GenerateNPMConfig return
		// before it reads the app's .npmrc.
		userNPMRC       bool
		installExitCode int
		wantMetadata    map[bmd.MetadataID]bmd.MetadataValue
	}{
		{
			name:         "adapter_active",
			files:        map[string]string{"package.json": nextApp},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": "@google-cloud/adapter-nextjs@0.2.0"},
			wantMetadata: activeMetadata("16.4.0", "0.2.0"),
		},
		{
			// Forks installed from git have no version to record, and their
			// URLs must not be recorded.
			name:         "adapter_active_with_next_and_adapter_from_git",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "git+https://example.com/fork/next.git"}}`},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": "git+https://example.com/fork/adapter.git"},
			wantMetadata: activeMetadata("custom", "custom"),
		},
		{
			name:  "function_target",
			files: map[string]string{"package.json": nextApp},
			envs:  map[string]string{"GOOGLE_FUNCTION_TARGET": "myFunc"},
			// The function target check runs before package.json is read.
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.FrameworkName: "nextjs"},
		},
		{
			name:         "custom_start_script",
			files:        map[string]string{"package.json": `{"scripts": {"start": "node server.js"}, "dependencies": {"next": "16.4.0"}}`},
			wantMetadata: nextMetadata,
		},
		{
			name:         "legacy_adapter",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "16.4.0", "@apphosting/adapter-nextjs": "14.0.0"}}`},
			wantMetadata: nextMetadata,
		},
		{
			name:         "unsupported_next_version",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "15.2.0"}}`},
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.FrameworkName: "nextjs", bmd.FrameworkVersion: "15.2.0"},
		},
		{
			// The range check takes the 2 in the fork's name for a version, as
			// it always has. That must not be recorded as the version.
			name:         "next_fork_with_a_digit_in_its_name",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "github:acme/next-2"}}`},
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.FrameworkName: "nextjs", bmd.FrameworkVersion: "custom"},
		},
		{
			// An app .npmrc that can't be read fails credential generation.
			name:         "artifact_registry_credentials_fail",
			files:        map[string]string{"package.json": nextApp, ".npmrc/unreadable": "dir"},
			wantMetadata: nextMetadata,
		},
		{
			name:         "npmrc_copy_fails",
			files:        map[string]string{"package.json": nextApp, ".npmrc/unreadable": "dir"},
			userNPMRC:    true,
			wantMetadata: nextMetadata,
		},
		{
			name:            "npm_install_fails",
			files:           map[string]string{"package.json": nextApp},
			installExitCode: 1,
			wantMetadata:    nextMetadata,
		},
		{
			name:         "adapter_trailing_at_records_custom",
			files:        map[string]string{"package.json": nextApp},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": "@google-cloud/adapter-nextjs@"},
			wantMetadata: activeMetadata("16.4.0", "custom"),
		},
		{
			name:         "adapter_and_next_dist_tags",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "canary"}}`},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": "latest"},
			wantMetadata: activeMetadata("canary", "latest"),
		},
		{
			name:         "next_dist_tag_with_digit_preserves_tag",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "beta-1"}}`},
			wantMetadata: map[bmd.MetadataID]bmd.MetadataValue{bmd.FrameworkName: "nextjs", bmd.FrameworkVersion: "beta-1"},
		},
		{
			name:         "next_semver_range_records_lowest_version",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "^16.3.5"}}`},
			wantMetadata: activeMetadata("16.3.5", "0.1.0"),
		},
		{
			name:         "next_tar_and_uppercase_tgz_specs_record_custom",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "next.tar"}}`},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": "adapter.TGZ"},
			wantMetadata: activeMetadata("custom", "custom"),
		},
		{
			name:         "next_windows_path_and_uppercase_tar_gz_record_custom",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "..\\private\\next"}}`},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": "adapter.TAR.GZ"},
			wantMetadata: activeMetadata("custom", "custom"),
		},
		{
			name:         "next_dot_prefixed_local_dir_records_custom",
			files:        map[string]string{"package.json": `{"dependencies": {"next": ".local-next"}}`},
			envs:         map[string]string{"GOOGLE_NEXTJS_ADAPTER_VERSION": ".local-adapter"},
			wantMetadata: activeMetadata("custom", "custom"),
		},
		{
			name:         "oversized_package_json_spec_records_custom",
			files:        map[string]string{"package.json": `{"dependencies": {"next": "` + strings.Repeat("a", 50000) + `"}}`},
			wantMetadata: activeMetadata("custom", "0.1.0"),
		},
		{
			name: "oversized_lockfile_semver_records_custom",
			files: map[string]string{
				"package.json":      `{"dependencies": {"next": "^16.4.0"}}`,
				"package-lock.json": `{"packages": {"node_modules/next": {"version": "16.4.3-` + strings.Repeat("a", 125) + `"}}}`,
			},
			wantMetadata: activeMetadata("custom", "0.1.0"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			bmd.Reset()
			t.Cleanup(bmd.Reset)

			appDir, bpDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
			for name, content := range tc.files {
				path := filepath.Join(appDir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.userNPMRC {
				if err := os.WriteFile(filepath.Join(homeDir, ".npmrc"), nil, 0644); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", homeDir)
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}
			eCmd, err := mockprocess.NewExecCmd(mockprocess.New("npm install --prefix web_nextjs_adapter .*", mockprocess.WithExitCode(tc.installExitCode)))
			if err != nil {
				t.Fatal(err)
			}
			// The adapter layer path is relative to the working directory.
			origWd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(bpDir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chdir(origWd) })

			ctx := gcp.NewContext(gcp.WithApplicationRoot(appDir), gcp.WithBuildpackRoot(bpDir), gcp.WithExecCmd(eCmd))
			if err := BuildFn(ctx); err != nil {
				t.Fatalf("BuildFn(%q) failed: %v", tc.name, err)
			}

			gotMetadata := make(map[bmd.MetadataID]bmd.MetadataValue)
			bmd.GlobalBuilderMetadata().ForEachValue(func(id bmd.MetadataID, v bmd.MetadataValue) {
				gotMetadata[id] = v
			})
			if diff := cmp.Diff(tc.wantMetadata, gotMetadata); diff != "" {
				t.Errorf("BuildFn(%q) metadata diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestIsSafeRecordedVersionSpec(t *testing.T) {
	testCases := []struct {
		name string
		spec string
		want bool
	}{
		{name: "exact_semver", spec: "16.3.5", want: true},
		{name: "exact_adapter_semver", spec: "0.1.0", want: true},
		{name: "exact_prerelease_semver", spec: "0.1.0-rc.1", want: true},
		{name: "caret_range", spec: "^16.3.5", want: true},
		{name: "tilde_range", spec: "~16.3.5", want: true},
		{name: "compound_range_short_upper", spec: ">=16.3.5 <17", want: true},
		{name: "compound_range", spec: ">=16.3.5 <17.0.0", want: true},
		{name: "x_range", spec: "16.x", want: true},
		{name: "caret_x_range", spec: "^16.x", want: true},
		{name: "hyphen_range", spec: "16.3.5 - 16.4.0", want: true},
		{name: "dist_tag_latest", spec: "latest", want: true},
		{name: "dist_tag_canary", spec: "canary", want: true},
		{name: "dist_tag_beta_1", spec: "beta-1", want: true},
		{name: "dist_tag_next_16", spec: "next-16", want: true},
		{name: "dist_tag_rc", spec: "rc", want: true},
		{name: "dist_tag_max_len", spec: strings.Repeat("a", 64), want: true},
		{name: "empty", spec: "", want: false},
		{name: "whitespace_only", spec: "   ", want: false},
		{name: "leading_space", spec: " 16.3.5", want: false},
		{name: "newline_in_constraint", spec: ">=16.3.5\n<17.0.0", want: false},
		{name: "tar_suffix", spec: "next.tar", want: false},
		{name: "uppercase_tar_suffix", spec: "next.TAR", want: false},
		{name: "lowercase_tgz_suffix", spec: "next.tgz", want: false},
		{name: "uppercase_tgz_suffix", spec: "next.TGZ", want: false},
		{name: "lowercase_tar_gz_suffix", spec: "next.tar.gz", want: false},
		{name: "uppercase_tar_gz_suffix", spec: "next.TAR.GZ", want: false},
		{name: "semver_with_tgz_suffix", spec: "16.3.5-local.tgz", want: false},
		{name: "windows_relative_path", spec: `..\private\next`, want: false},
		{name: "dot_prefixed_local_dir", spec: ".local-next", want: false},
		{name: "relative_unix_path", spec: "./local-next", want: false},
		{name: "parent_unix_path", spec: "../local-next", want: false},
		{name: "absolute_unix_path", spec: "/tmp/next", want: false},
		{name: "file_protocol", spec: "file:../next", want: false},
		{name: "git_url", spec: "git+https://example.com/fork/next.git", want: false},
		{name: "github_shorthand_protocol", spec: "github:acme/next-2", want: false},
		{name: "github_repo_shorthand", spec: "acme/next", want: false},
		{name: "http_url", spec: "https://example.com/next.tgz", want: false},
		{name: "dist_tag_over_64_bytes", spec: strings.Repeat("a", 65), want: false},
		{name: "semver_over_128_bytes", spec: "16.3.5-" + strings.Repeat("a", 122), want: false},
		{name: "oversized_50k_bytes", spec: strings.Repeat("a", 50000), want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSafeRecordedVersionSpec(tc.spec); got != tc.want {
				t.Errorf("isSafeRecordedVersionSpec(%q) = %v, want %v", tc.spec, got, tc.want)
			}
		})
	}
}

func TestResolveAdapterSpec(t *testing.T) {
	testCases := []struct {
		name        string
		envVal      string
		wantSpec    string
		wantVersion string
	}{
		{name: "default", wantSpec: "@google-cloud/adapter-nextjs@0.1.0", wantVersion: "0.1.0"},
		{name: "exact_semver", envVal: "0.2.0", wantSpec: "@google-cloud/adapter-nextjs@0.2.0", wantVersion: "0.2.0"},
		{name: "prefixed_exact_semver", envVal: "@google-cloud/adapter-nextjs@0.2.0", wantSpec: "@google-cloud/adapter-nextjs@0.2.0", wantVersion: "0.2.0"},
		{name: "prefixed_empty_version", envVal: "@google-cloud/adapter-nextjs@", wantSpec: "@google-cloud/adapter-nextjs@", wantVersion: "custom"},
		{name: "dist_tag_latest", envVal: "latest", wantSpec: "@google-cloud/adapter-nextjs@latest", wantVersion: "latest"},
		{name: "dist_tag_beta_1", envVal: "beta-1", wantSpec: "@google-cloud/adapter-nextjs@beta-1", wantVersion: "beta-1"},
		{name: "semver_range", envVal: "^0.1.0", wantSpec: "@google-cloud/adapter-nextjs@^0.1.0", wantVersion: "^0.1.0"},
		{name: "tar_file", envVal: "adapter.tar", wantSpec: "adapter.tar", wantVersion: "custom"},
		{name: "uppercase_tgz_file", envVal: "adapter.TGZ", wantSpec: "adapter.TGZ", wantVersion: "custom"},
		{name: "uppercase_tar_gz_file", envVal: "adapter.TAR.GZ", wantSpec: "adapter.TAR.GZ", wantVersion: "custom"},
		{name: "uppercase_file_protocol", envVal: "FILE:../adapter", wantSpec: "FILE:../adapter", wantVersion: "custom"},
		{name: "windows_relative_path", envVal: `..\private\adapter`, wantSpec: `@google-cloud/adapter-nextjs@..\private\adapter`, wantVersion: "custom"},
		{name: "dot_prefixed_local_dir", envVal: ".local-adapter", wantSpec: "@google-cloud/adapter-nextjs@.local-adapter", wantVersion: "custom"},
		{name: "oversized_spec", envVal: strings.Repeat("a", 50000), wantSpec: "@google-cloud/adapter-nextjs@" + strings.Repeat("a", 50000), wantVersion: "custom"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(nodejs.EnvNextJSAdapterVersion, tc.envVal)
			gotSpec, gotVersion := resolveAdapterSpec()
			if gotSpec != tc.wantSpec {
				t.Errorf("resolveAdapterSpec() [%s] spec = %q, want %q", tc.name, gotSpec, tc.wantSpec)
			}
			if gotVersion != tc.wantVersion {
				t.Errorf("resolveAdapterSpec() [%s] version = %q, want %q", tc.name, gotVersion, tc.wantVersion)
			}
		})
	}
}

func TestBuildWebFramework(t *testing.T) {
	const installCmd = "npm install --prefix web_nextjs_adapter @google-cloud/adapter-nextjs@0.1.0"

	testCases := []struct {
		name           string
		files          map[string]string
		dirs           []string
		envs           map[string]string
		writeHomeNPMRC bool
		mocks          []*mockprocess.Mock
		want           *builderoutput.WebFramework
	}{
		{
			name: "adapter_active",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			},
			writeHomeNPMRC: true,
			want: &builderoutput.WebFramework{
				Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
			},
		},
		{
			name: "function_target_not_recorded",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build"},"dependencies":{"next":"16.4.0"}}`,
			},
			envs:           map[string]string{"GOOGLE_FUNCTION_TARGET": "myFunc"},
			writeHomeNPMRC: true,
			want:           nil,
		},
		{
			name: "legacy_adapter_stand_down",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"16.4.0","@apphosting/adapter-nextjs":"14.0.0"}}`,
			},
			writeHomeNPMRC: true,
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownLegacyAdapter,
			},
		},
		{
			name: "unsupported_version_stand_down",
			files: map[string]string{
				"package.json": `{"dependencies":{"next":"15.2.0"}}`,
			},
			writeHomeNPMRC: true,
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownUnsupportedVersion,
			},
		},
		{
			name: "custom_server_stand_down",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","start":"node custom-server.js"},"dependencies":{"next":"16.4.0"}}`,
			},
			writeHomeNPMRC: true,
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownCustomServer,
			},
		},
		{
			name: "prestart_stand_down",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","prestart":"prisma migrate deploy","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			},
			writeHomeNPMRC: true,
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownCustomServer,
			},
		},
		{
			name: "ar_npmrc_generation_failed",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			},
			dirs:           []string{".npmrc"},
			writeHomeNPMRC: false,
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownAdapterInstallFailed,
			},
		},
		{
			name: "copy_project_npmrc_failed",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			},
			dirs:           []string{".npmrc"},
			writeHomeNPMRC: true,
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownAdapterInstallFailed,
			},
		},
		{
			name: "npm_install_failed",
			files: map[string]string{
				"package.json": `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			},
			writeHomeNPMRC: true,
			mocks: []*mockprocess.Mock{
				mockprocess.New(installCmd, mockprocess.WithExitCode(1), mockprocess.WithStderr("npm ERR! 404")),
			},
			want: &builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownAdapterInstallFailed,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(bmd.Reset)
			appDir := t.TempDir()
			bpDir := t.TempDir()
			homeDir := t.TempDir()

			if tc.writeHomeNPMRC {
				if err := os.WriteFile(filepath.Join(homeDir, ".npmrc"), nil, 0644); err != nil {
					t.Fatalf("os.WriteFile(home .npmrc) failed: %v", err)
				}
			}
			t.Setenv("HOME", homeDir)
			t.Setenv("GOOGLE_FUNCTION_TARGET", "")
			t.Setenv("GOOGLE_ENTRYPOINT", "")
			t.Setenv("GOOGLE_BUILDABLE", "")
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			for rel, content := range tc.files {
				abs := filepath.Join(appDir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
					t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(abs), err)
				}
				if err := os.WriteFile(abs, []byte(content), 0644); err != nil {
					t.Fatalf("os.WriteFile(%q) failed: %v", abs, err)
				}
			}
			for _, rel := range tc.dirs {
				abs := filepath.Join(appDir, filepath.FromSlash(rel))
				if err := os.MkdirAll(abs, 0755); err != nil {
					t.Fatalf("os.MkdirAll(%q) failed: %v", abs, err)
				}
			}

			mocks := tc.mocks
			if mocks == nil {
				mocks = []*mockprocess.Mock{
					mockprocess.New(installCmd, mockprocess.WithStdout("installed")),
				}
			}
			eCmd, err := mockprocess.NewExecCmd(mocks...)
			if err != nil {
				t.Fatalf("mockprocess.NewExecCmd() failed: %v", err)
			}

			origWd, err := os.Getwd()
			if err != nil {
				t.Fatalf("os.Getwd() failed: %v", err)
			}
			if err := os.Chdir(bpDir); err != nil {
				t.Fatalf("os.Chdir(%q) failed: %v", bpDir, err)
			}
			t.Cleanup(func() {
				_ = os.Chdir(origWd)
			})

			ctx := gcp.NewContext(
				gcp.WithApplicationRoot(appDir),
				gcp.WithBuildpackRoot(bpDir),
				gcp.WithExecCmd(eCmd),
			)
			if err := BuildFn(ctx); err != nil {
				t.Fatalf("BuildFn(%s) returned error %v, want nil", tc.name, err)
			}
			if diff := cmp.Diff(tc.want, ctx.WebFramework()); diff != "" {
				t.Errorf("BuildFn(%s) WebFramework diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}
