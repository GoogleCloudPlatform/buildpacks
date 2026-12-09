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
	"path/filepath"
	"strings"
	"testing"

	buildpacktest "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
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
