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
		wantLogSubstring  string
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
		{
			name: "monorepo turbo missing bin falls back to root build",
			envs: []string{
				nodejs.EnvWebFrameworks + "=true",
				"X_GOOGLE_RELEASE_TRACK=ALPHA",
				nodejs.EnvWebAdapterActive + "=true",
				nodejs.EnvMonorepoCommand + "=turbo",
				nodejs.EnvMonorepoProject + "=web",
				nodejs.EnvMonorepoBuildArgs + "=--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			files: map[string]string{
				"package.json":      `{"scripts":{"build":"npx turbo run build"}}`,
				"package-lock.json": `{}`,
			},
			wantCommands: []string{
				"npm install.*NODE_ENV=development",
				"npm run build",
			},
			doNotWantCommands: []string{
				"node_modules/.bin/turbo run build",
			},
			wantLogSubstring: `falling back to root build script "npm run build"`,
		},
		{
			name: "monorepo turbo present bin runs turbo",
			envs: []string{
				"GOOGLE_VENDOR_NPM_DEPENDENCIES=true",
				nodejs.EnvWebFrameworks + "=true",
				"X_GOOGLE_RELEASE_TRACK=ALPHA",
				nodejs.EnvWebAdapterActive + "=true",
				nodejs.EnvMonorepoCommand + "=turbo",
				nodejs.EnvMonorepoProject + "=web",
				nodejs.EnvMonorepoBuildArgs + "=--filter=web,--env-mode=loose",
			},
			mocks: []*mockprocess.Mock{
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("0.0.0")),
			},
			files: map[string]string{
				"package.json":            `{"scripts":{"build":"turbo run build"}}`,
				"package-lock.json":       `{}`,
				"node_modules/.bin/turbo": "",
			},
			wantCommands: []string{
				"npm rebuild",
				"node_modules/.bin/turbo run build --filter=web --env-mode=loose",
			},
			doNotWantCommands: []string{
				"npm run build",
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

			if tc.wantLogSubstring != "" && !strings.Contains(result.Output, tc.wantLogSubstring) {
				t.Errorf("%s: build output = %q, want substring %q", tc.name, result.Output, tc.wantLogSubstring)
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
			if strings.Contains(files["package-lock.json"], `"node_modules/next"`) {
				nmNext := filepath.Join(codeDir, "node_modules", "next")
				if err := os.MkdirAll(nmNext, 0755); err != nil {
					t.Errorf("os.MkdirAll(%q) failed: %v", nmNext, err)
				}
				if err := os.WriteFile(filepath.Join(nmNext, "package.json"), []byte(`{"name":"next","version":"15.1.9"}`), 0644); err != nil {
					t.Errorf("os.WriteFile(next/package.json) failed: %v", err)
				}
			}
		case cmd == "npm" && len(args) >= 2 && args[0] == "run" && args[1] == "build":
			if strings.Contains(files["package.json"], `"next build"`) {
				webpackDir := filepath.Join(codeDir, ".next", "cache", "webpack")
				if err := os.MkdirAll(webpackDir, 0755); err != nil {
					t.Errorf("os.MkdirAll(%q) failed: %v", webpackDir, err)
				}
				if err := os.WriteFile(filepath.Join(webpackDir, "chunk.pack"), []byte("webpack-cache-payload"), 0644); err != nil {
					t.Errorf("os.WriteFile(chunk.pack) failed: %v", err)
				}
				if err := os.WriteFile(filepath.Join(codeDir, ".next", "cache", ".tsbuildinfo"), []byte("tsbuildinfo-payload"), 0644); err != nil {
					t.Errorf("os.WriteFile(.tsbuildinfo) failed: %v", err)
				}
				if fetchTag := files[".test_fetch_cache_entry"]; fetchTag != "" {
					fetchDir := filepath.Join(codeDir, ".next", "cache", "fetch-cache")
					if err := os.MkdirAll(fetchDir, 0755); err != nil {
						t.Errorf("os.MkdirAll(%q) failed: %v", fetchDir, err)
					}
					if err := os.WriteFile(filepath.Join(fetchDir, fetchTag), []byte(fetchTag), 0644); err != nil {
						t.Errorf("os.WriteFile(%q) failed: %v", fetchTag, err)
					}
				}
				if err := os.WriteFile(filepath.Join(codeDir, ".next", "BUILD_ID"), []byte("build-id-123"), 0644); err != nil {
					t.Errorf("os.WriteFile(BUILD_ID) failed: %v", err)
				}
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
		name                   string
		seedCache              bool
		envs                   map[string]string
		opts                   []gcp.ContextOption
		wantSavedModules       bool
		wantModuleCacheTOML    bool
		wantWorkspaceNextCache bool
	}{
		{
			name: "flag_disabled_preserves_legacy_module_save_and_workspace_next_cache",
			envs: map[string]string{
				env.NoCache: "true",
			},
			wantSavedModules:       true,
			wantModuleCacheTOML:    false,
			wantWorkspaceNextCache: true,
		},
		{
			name:      "no_cache_clears_stale_cache_skips_save_and_strips_workspace_next_cache",
			seedCache: true,
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
				env.NoCache:          "1",
			},
		},
		{
			name: "cache_enabled_saves_modules_and_strips_workspace_next_cache",
			envs: map[string]string{
				env.OptimizeNPMBuild: "true",
			},
			wantSavedModules:    true,
			wantModuleCacheTOML: true,
		},
		{
			name: "maker_devsync_skips_cache_copies_and_preserves_workspace_next_cache",
			envs: map[string]string{
				env.OptimizeNPMBuild:        "true",
				env.DevSync:                 "true",
				env.XGoogleDevSyncActivated: "true",
			},
			opts:                   []gcp.ContextOption{gcp.WithCapability(nodejs.NPMCacheCopierCapability, nodejs.MakerNPMCacheCopier{})},
			wantModuleCacheTOML:    true,
			wantWorkspaceNextCache: true,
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
			_, statErr := os.Stat(filepath.Join(res.codeDir, ".next", "cache"))
			if got := (statErr == nil); got != tc.wantWorkspaceNextCache {
				t.Errorf("workspace .next/cache exists = %v (err=%v), want %v", got, statErr, tc.wantWorkspaceNextCache)
			}
		})
	}
}

func TestBuildStripNextCompilerCache(t *testing.T) {
	t.Setenv(env.OptimizeNPMBuild, "true")
	layersDir := t.TempDir()
	// Omit "next" from root dependencies to verify hoisted monorepo/workspace Next.js detection.
	files := map[string]string{
		"package.json":            `{"name":"monorepo-root","scripts":{"build":"next build","start":"next start"}}`,
		"package-lock.json":       sampleNextLockfile,
		".test_fetch_cache_entry": "runtime-v1",
	}

	res := runBuildFnForTest(t, layersDir, files)
	if !res.ranNPMCI || !res.copier.savedModules {
		t.Fatalf("BuildFn() ranNPMCI=%v savedModules=%v, want both true", res.ranNPMCI, res.copier.savedModules)
	}
	if _, err := os.Stat(filepath.Join(res.codeDir, ".next", "cache", "webpack")); !os.IsNotExist(err) {
		t.Errorf("BuildFn() stat(.next/cache/webpack) err = %v, want not-exist", err)
	}
	if _, err := os.Stat(filepath.Join(res.codeDir, ".next", "cache", ".tsbuildinfo")); !os.IsNotExist(err) {
		t.Errorf("BuildFn() stat(.next/cache/.tsbuildinfo) err = %v, want not-exist", err)
	}
	if _, err := os.Stat(filepath.Join(res.codeDir, ".next", "cache", "fetch-cache", "runtime-v1")); err != nil {
		t.Errorf("BuildFn() stat(.next/cache/fetch-cache/runtime-v1) err = %v, want nil (runtime fetch-cache preserved)", err)
	}
	if _, err := os.Stat(filepath.Join(res.codeDir, ".next", "BUILD_ID")); err != nil {
		t.Errorf("BuildFn() stat(.next/BUILD_ID) err = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(layersDir, "next_cache")); !os.IsNotExist(err) {
		t.Errorf("BuildFn() stat(layers/next_cache) err = %v, want not-exist", err)
	}
}

func TestBuildStripNextCompilerCacheDisabledByDefault(t *testing.T) {
	layersDir := t.TempDir()
	files := map[string]string{
		"package.json":      `{"name":"test-next-app","scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"15.1.9"}}`,
		"package-lock.json": sampleNextLockfile,
	}

	res := runBuildFnForTest(t, layersDir, files)
	if _, err := os.Stat(filepath.Join(res.codeDir, ".next", "cache", "webpack", "chunk.pack")); err != nil {
		t.Errorf("BuildFn(flag disabled) stat(.next/cache/webpack/chunk.pack) err = %v, want nil", err)
	}
	if _, err := os.Stat(filepath.Join(layersDir, "next_cache")); !os.IsNotExist(err) {
		t.Errorf("BuildFn(flag disabled) stat(layers/next_cache) err = %v, want not-exist", err)
	}
}

func TestStripNextCompilerCacheWarnsOnRemoveError(t *testing.T) {
	wsDir := t.TempDir()
	wsNextCache := filepath.Join(wsDir, ".next", "cache")
	webpackDir := filepath.Join(wsNextCache, "webpack")
	if err := os.MkdirAll(webpackDir, 0755); err != nil {
		t.Fatalf("os.MkdirAll(%q) failed: %v", webpackDir, err)
	}
	if err := os.WriteFile(filepath.Join(webpackDir, "chunk.pack"), []byte("payload"), 0644); err != nil {
		t.Fatalf("os.WriteFile(chunk.pack) failed: %v", err)
	}
	// Make .next/cache read-only so os.RemoveAll on its children fails with permission denied.
	if err := os.Chmod(wsNextCache, 0555); err != nil {
		t.Fatalf("os.Chmod(%q, 0555) failed: %v", wsNextCache, err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(wsNextCache, 0755)
	})

	ctx := gcp.NewContext()
	// stripNextCompilerCache must warn rather than panic or fail the build.
	stripNextCompilerCache(ctx, wsNextCache)

	if os.Geteuid() != 0 {
		if _, err := os.Stat(webpackDir); err != nil {
			t.Errorf("stat(%q) after read-only removal err = %v, want nil (removal should have failed and warned)", webpackDir, err)
		}
	}
}

func TestStripNextCompilerCacheSkipsSymlinkDir(t *testing.T) {
	wsDir := t.TempDir()
	targetDir := t.TempDir()
	targetWebpack := filepath.Join(targetDir, "webpack")
	if err := os.MkdirAll(targetWebpack, 0755); err != nil {
		t.Fatalf("os.MkdirAll(%q) failed: %v", targetWebpack, err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, ".next"), 0755); err != nil {
		t.Fatalf("os.MkdirAll(.next) failed: %v", err)
	}
	wsNextCache := filepath.Join(wsDir, ".next", "cache")
	if err := os.Symlink(targetDir, wsNextCache); err != nil {
		t.Fatalf("os.Symlink(%q, %q) failed: %v", targetDir, wsNextCache, err)
	}

	ctx := gcp.NewContext()
	stripNextCompilerCache(ctx, wsNextCache)

	if _, err := os.Stat(targetWebpack); err != nil {
		t.Errorf("stat(%q) err = %v, want nil (symlink target must not be modified)", targetWebpack, err)
	}
}

func TestBuildNextJSFrameworkMetadata(t *testing.T) {
	testCases := []struct {
		name          string
		packageJSON   string
		envs          map[string]string
		buildExitCode int
		wantErr       bool
		wantMetadata  map[buildermetadata.MetadataID]buildermetadata.MetadataValue
	}{
		{
			name:         "nextjs_success",
			packageJSON:  `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			wantMetadata: map[buildermetadata.MetadataID]buildermetadata.MetadataValue{buildermetadata.PackageManager: "npm", buildermetadata.LockFile: "package-lock.json", buildermetadata.LayerCacheStatus: "cold", buildermetadata.FrameworkName: "nextjs"},
		},
		{
			name:          "nextjs_build_failure_retains_framework_name",
			packageJSON:   `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			buildExitCode: 1,
			wantErr:       true,
			wantMetadata:  map[buildermetadata.MetadataID]buildermetadata.MetadataValue{buildermetadata.PackageManager: "npm", buildermetadata.LockFile: "package-lock.json", buildermetadata.LayerCacheStatus: "cold", buildermetadata.FrameworkName: "nextjs"},
		},
		{
			name:         "non_nextjs_app",
			packageJSON:  `{"scripts":{"start":"node index.js"},"dependencies":{"express":"^4.0.0"}}`,
			wantMetadata: map[buildermetadata.MetadataID]buildermetadata.MetadataValue{buildermetadata.PackageManager: "npm", buildermetadata.LockFile: "package-lock.json", buildermetadata.LayerCacheStatus: "cold"},
		},
		{
			name:         "fah_does_not_set_framework_name",
			packageJSON:  `{"scripts":{"build":"next build","start":"next start"},"dependencies":{"next":"16.4.0"}}`,
			envs:         map[string]string{env.XGoogleTargetPlatform: env.TargetPlatformFAH},
			wantMetadata: map[buildermetadata.MetadataID]buildermetadata.MetadataValue{buildermetadata.PackageManager: "npm", buildermetadata.LockFile: "package-lock.json", buildermetadata.LayerCacheStatus: "cold"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buildermetadata.Reset()
			t.Cleanup(buildermetadata.Reset)

			appDir, bpDir, layersDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			for p, c := range map[string]string{
				filepath.Join(homeDir, ".npmrc"):           "",
				filepath.Join(appDir, "package.json"):      tc.packageJSON,
				filepath.Join(appDir, "package-lock.json"): `{"lockfileVersion":3,"packages":{}}`,
			} {
				if err := os.WriteFile(p, []byte(c), 0644); err != nil {
					t.Fatalf("%s: os.WriteFile(%q) failed: %v", tc.name, p, err)
				}
			}
			t.Setenv("HOME", homeDir)
			for k, v := range tc.envs {
				t.Setenv(k, v)
			}

			eCmd, err := mockprocess.NewExecCmd(
				mockprocess.New(`^node -v$`, mockprocess.WithStdout("v22.0.0")),
				mockprocess.New(`^npm --version$`, mockprocess.WithStdout("10.0.0")),
				mockprocess.New(`^npm (ci|install) .*`, mockprocess.WithExitCode(0)),
				mockprocess.New(`^npm run build$`, mockprocess.WithExitCode(tc.buildExitCode)),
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
				gcp.WithCapability(nodejs.NPMCacheCopierCapability, nodejs.MakerNPMCacheCopier{}),
				gcp.WithExecCmd(eCmd),
			)
			if err := BuildFn(ctx); (err != nil) != tc.wantErr {
				t.Fatalf("%s: BuildFn() err = %v, wantErr = %v", tc.name, err, tc.wantErr)
			}

			got := map[buildermetadata.MetadataID]buildermetadata.MetadataValue{}
			buildermetadata.GlobalBuilderMetadata().ForEachValue(func(id buildermetadata.MetadataID, v buildermetadata.MetadataValue) {
				got[id] = v
			})
			if diff := cmp.Diff(tc.wantMetadata, got); diff != "" {
				t.Errorf("%s: BuildFn() metadata diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}
