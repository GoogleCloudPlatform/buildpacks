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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	bpt "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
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
			name: "with package",
			files: map[string]string{
				"index.js": "",

				"package.json": "",
			},
			want: 0,
		},
		{
			name: "without package",
			files: map[string]string{
				"index.js": "",
			},
			want: 100,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			bpt.TestDetect(t, DetectFn, tc.name, tc.files, []string{}, tc.want)
		})
	}
}

func TestBuild(t *testing.T) {
	testCases := []struct {
		name              string
		app               string
		envs              []string
		opts              []bpt.Option
		mocks             []*mockprocess.Mock
		wantExitCode      int // 0 if unspecified
		wantCommands      []string
		doNotWantCommands []string
		files             map[string]string
		wantLockFile      buildermetadata.MetadataValue // not checked if empty
	}{
		{
			name: "package-lock.json",
			app:  "package_lock",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=production",
			},
			wantLockFile: "package-lock.json",
		},
		{
			name: "npm-shrinkwrap.json",
			app:  "npm_shrinkwrap",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			doNotWantCommands: []string{
				"npm install --package-lock-only",
			},
			wantLockFile: "npm-shrinkwrap.json",
		},
		{
			name: "respect user NODE_ENV",
			app:  "package_lock",
			envs: []string{"NODE_ENV=custom"},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=custom",
			},
		},
		{
			name: "gcp-build script",
			app:  "gcp_build_npm",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=development",
				"npm run gcp-build",
			},
		},
		{
			name: "build script",
			app:  "typescript",
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=development",
				"npm run build",
			},
		},
		{
			name: "node scripts env set",
			app:  "gcp_build_npm",
			envs: []string{fmt.Sprintf("%s=lint", nodejs.GoogleNodeRunScriptsEnv)},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=development",
				"npm run lint",
			},
			doNotWantCommands: []string{
				"npm run build",
				"npm run gcp-build",
			},
		},
		{
			name: "node scripts env set but empty",
			app:  "gcp_build_npm",
			envs: []string{fmt.Sprintf("%s=", nodejs.GoogleNodeRunScriptsEnv)},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=production",
			},
			doNotWantCommands: []string{
				"npm run build",
				"npm run gcp-build",
			},
		},
		{
			name: "node rebuild for vendored deps",
			envs: []string{"GOOGLE_VENDOR_NPM_DEPENDENCIES=true"},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			wantCommands: []string{
				"npm rebuild",
			},
			doNotWantCommands: []string{
				"npm ci",
			},
			files: map[string]string{
				"node_modules/index.js": "",
			},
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

			if tc.wantLockFile != "" {
				if got := result.MetadataAdded()[buildermetadata.LockFile]; got != tc.wantLockFile {
					t.Errorf("LockFile metadata = %q, want %q", got, tc.wantLockFile)
				}
			}
		})
	}
}

type fakeCacheCopier struct {
	restoredModules bool
	savedModules    bool
}

func (c *fakeCacheCopier) Restore(_ *gcp.Context, src, dst string) error {
	if dst == "node_modules" {
		c.restoredModules = true
	}
	return os.CopyFS(dst, os.DirFS(src))
}

func (c *fakeCacheCopier) Save(_ *gcp.Context, src, dst string) error {
	if src == "node_modules" {
		c.savedModules = true
	}
	if err := os.MkdirAll(src, 0755); err != nil {
		return err
	}
	return os.CopyFS(dst, os.DirFS(src))
}

type directBuildResult struct {
	codeDir       string
	copier        fakeCacheCopier
	ranNPMInstall bool
	ranNPMCI      bool
}

const sampleNextLockfile = `{
  "name": "test-next-app",
  "version": "1.0.0",
  "lockfileVersion": 3,
  "requires": true,
  "packages": {
    "": {"name": "test-next-app", "version": "1.0.0"},
    "node_modules/next": {"version": "15.1.9"},
    "node_modules/typescript": {"version": "5.7.2", "dev": true}
  }
}`

func runBuildFnForTest(t *testing.T, layersDir string, files map[string]string, extraOpts ...gcp.ContextOption) directBuildResult {
	t.Helper()

	codeDir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(codeDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("os.MkdirAll(%q) failed: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			t.Fatalf("os.WriteFile(%q) failed: %v", full, err)
		}
	}
	t.Chdir(codeDir)

	bpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bpDir, "buildpack.toml"), []byte("api = \"0.9\"\n[buildpack]\nid = \"google.nodejs.npm\"\nversion = \"1.0.0\"\n"), 0644); err != nil {
		t.Fatalf("os.WriteFile(buildpack.toml) failed: %v", err)
	}
	platformDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(platformDir, "env"), 0755); err != nil {
		t.Fatalf("os.MkdirAll(platform/env) failed: %v", err)
	}
	t.Setenv("CNB_BUILDPACK_DIR", bpDir)
	t.Setenv("CNB_LAYERS_DIR", layersDir)
	t.Setenv("CNB_PLATFORM_DIR", platformDir)
	t.Setenv("CNB_BP_PLAN_PATH", filepath.Join(t.TempDir(), "plan.toml"))

	res := directBuildResult{codeDir: codeDir}
	mockExec := func(cmd string, args ...string) *exec.Cmd {
		switch {
		case cmd == "node":
			return exec.Command("printf", "v22.12.0\n")
		case cmd == "npm" && len(args) > 0 && args[0] == "--version":
			return exec.Command("printf", "10.9.0\n")
		case cmd == "npm" && len(args) > 0 && (args[0] == "ci" || args[0] == "install"):
			if args[0] == "ci" {
				res.ranNPMCI = true
			} else {
				res.ranNPMInstall = true
			}
		}
		return exec.Command("true")
	}

	origArgs := os.Args
	os.Args = []string{"build"}
	defer func() { os.Args = origArgs }()

	opts := append([]gcp.ContextOption{
		gcp.WithCapability(nodejs.NPMCacheCopierCapability, &res.copier),
		gcp.WithExecCmd(mockExec),
	}, extraOpts...)
	gcp.Main(DetectFn, BuildFn, opts...)
	return res
}

func TestSkipUnpersistedDependencyCache(t *testing.T) {
	testCases := []struct {
		name string
		envs map[string]string
		want bool
	}{
		{
			name: "flag_disabled_with_no_cache",
			envs: map[string]string{env.NoCache: "true"},
			want: false,
		},
		{
			name: "flag_disabled_with_cnb_skip_restore",
			envs: map[string]string{env.CNBSkipRestore: "true"},
			want: false,
		},
		{
			name: "flag_enabled_with_no_cache",
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.NoCache:          "1",
			},
			want: true,
		},
		{
			name: "flag_enabled_with_cnb_skip_restore",
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.CNBSkipRestore:   "true",
			},
			want: true,
		},
		{
			name: "flag_enabled_with_caching_enabled",
			envs: map[string]string{env.OptimizeNPMBuild: "true"},
			want: false,
		},
		{
			name: "flag_enabled_with_false_values",
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.NoCache:          "false",
				env.CNBSkipRestore:   "false",
			},
			want: false,
		},
		{
			name: "flag_enabled_with_malformed_cnb_skip_restore",
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.CNBSkipRestore:   "invalid",
			},
			want: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}
			if got := skipUnpersistedDependencyCache(); got != tc.want {
				t.Errorf("skipUnpersistedDependencyCache() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBuildCNBSkipRestore(t *testing.T) {
	nextFiles := map[string]string{
		"package.json":      `{"name":"test-next-app","scripts":{"build":"next build","start":"next start","dev":"next dev"},"dependencies":{"next":"15.1.9"},"devDependencies":{"typescript":"5.7.2"}}`,
		"package-lock.json": sampleNextLockfile,
	}
	testCases := []struct {
		name                string
		seedCache           bool
		envs                map[string]string
		wantSavedModules    bool
		wantModuleCacheTOML bool
	}{
		{
			name: "flag_disabled_preserves_legacy_module_save",
			envs: map[string]string{
				env.CNBSkipRestore: "true",
			},
			wantSavedModules:    true,
			wantModuleCacheTOML: true,
		},
		{
			name:      "flag_enabled_clears_stale_cache_and_skips_save",
			seedCache: true,
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.CNBSkipRestore:   "true",
			},
			wantSavedModules:    false,
			wantModuleCacheTOML: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			layersDir := t.TempDir()
			if tc.seedCache {
				t.Setenv(env.OptimizeNPMBuild, "true")
				runBuildFnForTest(t, layersDir, nextFiles)
			}
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			res := runBuildFnForTest(t, layersDir, nextFiles)

			if res.copier.restoredModules {
				t.Errorf("BuildFn() restoredModules = true, want false")
			}
			if !res.ranNPMCI && !res.ranNPMInstall {
				t.Errorf("BuildFn() ranNPMCI=%v ranNPMInstall=%v, want fresh install", res.ranNPMCI, res.ranNPMInstall)
			}
			if res.copier.savedModules != tc.wantSavedModules {
				t.Errorf("BuildFn() savedModules = %v, want %v", res.copier.savedModules, tc.wantSavedModules)
			}
			rawTOML, err := os.ReadFile(filepath.Join(layersDir, "npm_modules.toml"))
			if err != nil {
				t.Fatalf("os.ReadFile(npm_modules.toml) failed: %v", err)
			}
			if got := strings.Contains(string(rawTOML), "cache = true"); got != tc.wantModuleCacheTOML {
				t.Errorf("npm_modules.toml cache=true is %v, want %v; content:\n%s", got, tc.wantModuleCacheTOML, string(rawTOML))
			}
		})
	}
}

func TestBuildCacheModes(t *testing.T) {
	nextFiles := map[string]string{
		"package.json":      `{"name":"test-next-app","scripts":{"build":"next build","start":"next start","dev":"next dev"},"dependencies":{"next":"15.1.9"},"devDependencies":{"typescript":"5.7.2"}}`,
		"package-lock.json": sampleNextLockfile,
	}
	testCases := []struct {
		name                string
		seedCache           bool
		envs                map[string]string
		opts                []gcp.ContextOption
		wantSavedModules    bool
		wantModuleCacheTOML bool
	}{
		{
			name: "flag_disabled_preserves_legacy_module_save",
			envs: map[string]string{
				env.NoCache: "true",
			},
			wantSavedModules:    true,
			wantModuleCacheTOML: false,
		},
		{
			name:      "no_cache_clears_stale_cache_and_skips_save",
			seedCache: true,
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.NoCache:          "1",
			},
		},
		{
			name: "cache_enabled_saves_modules_on_cold_build",
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
			},
			wantSavedModules:    true,
			wantModuleCacheTOML: true,
		},
		{
			name: "maker_devsync_skips_cache_copies",
			envs: map[string]string{
				env.OptimizeNPMBuild:        "true",
				env.DevSync:                 "true",
				env.XGoogleDevSyncActivated: "true",
			},
			opts:                []gcp.ContextOption{gcp.WithCapability(nodejs.NPMCacheCopierCapability, nodejs.MakerNPMCacheCopier{})},
			wantModuleCacheTOML: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			layersDir := t.TempDir()
			if tc.seedCache {
				t.Setenv(env.OptimizeNPMBuild, "true")
				runBuildFnForTest(t, layersDir, nextFiles)
			}
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			res := runBuildFnForTest(t, layersDir, nextFiles, tc.opts...)

			if res.copier.restoredModules {
				t.Errorf("BuildFn() restoredModules = true, want false")
			}
			if !res.ranNPMCI && !res.ranNPMInstall {
				t.Errorf("BuildFn() ranNPMCI=%v ranNPMInstall=%v, want fresh install", res.ranNPMCI, res.ranNPMInstall)
			}
			if res.copier.savedModules != tc.wantSavedModules {
				t.Errorf("BuildFn() savedModules = %v, want %v", res.copier.savedModules, tc.wantSavedModules)
			}
			rawTOML, err := os.ReadFile(filepath.Join(layersDir, "npm_modules.toml"))
			if err != nil {
				t.Fatalf("os.ReadFile(npm_modules.toml) failed: %v", err)
			}
			if got := strings.Contains(string(rawTOML), "cache = true"); got != tc.wantModuleCacheTOML {
				t.Errorf("npm_modules.toml cache=true is %v, want %v; content:\n%s", got, tc.wantModuleCacheTOML, string(rawTOML))
			}
		})
	}
}
