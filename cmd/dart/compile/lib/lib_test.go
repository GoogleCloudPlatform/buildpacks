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
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildererror"
)

func TestDetect(t *testing.T) {
	testCases := []struct {
		name  string
		files map[string]string
		want  int
	}{
		{
			name: "with pubspec and .dart files",
			files: map[string]string{
				"pubspec.yaml": "",
				"main.dart":    "",
			},
			want: 0,
		},
		{
			name: ".dart files without pubspec",
			files: map[string]string{
				"main.dart": "",
			},
			want: 100,
		},
		{
			name: "pubspec without .dart files",
			files: map[string]string{
				"pubspec.yaml": "",
			},
			want: 100,
		},
		{
			name:  "no files",
			files: map[string]string{},
			want:  100,
		},
		{
			name: "with flutter",
			files: map[string]string{
				"foo.dart": "",
				"pubspec.yaml": `
name: example_flutter_app

dependencies:
  flutter:       # Required for every Flutter project
    sdk: flutter # Required for every Flutter project

buildpack:
  server: exe
  static: app
`,
				"exe/pubspec.yaml": `
name: example_server

dependencies:
	build_runner: 1.0.0
`,
				"app/pubspec.yaml": `
name: example_flutter_app

dependencies:
  flutter:       # Required for every Flutter project
    sdk: flutter # Required for every Flutter project
	build_runner: 1.0.0
`,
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

func TestDefaultBuildable(t *testing.T) {
	testCases := []struct {
		name  string
		files []string
		dirs  []string
		want  string
		// wantErrContains, when set, means a user error is expected whose
		// message contains every listed substring.
		wantErrContains []string
	}{
		{
			name:  "server.dart wins",
			files: []string{"bin/server.dart", "bin/main.dart", "bin/other.dart"},
			want:  "bin/server.dart",
		},
		{
			name:  "main.dart when no server.dart",
			files: []string{"bin/main.dart", "bin/other.dart"},
			want:  "bin/main.dart",
		},
		{
			name:  "sole bin dart file",
			files: []string{"bin/my_app.dart", "lib/my_app.dart", "bin/README.md"},
			want:  "bin/my_app.dart",
		},
		{
			name:  "hidden files and directories are ignored",
			files: []string{"bin/my_app.dart", "bin/.scratch.dart"},
			dirs:  []string{"bin/generated.dart"},
			want:  "bin/my_app.dart",
		},
		{
			name:  "server.dart directory is not an entrypoint",
			files: []string{"bin/my_app.dart"},
			dirs:  []string{"bin/server.dart"},
			want:  "bin/my_app.dart",
		},
		{
			name:            "ambiguous bin dart files",
			files:           []string{"bin/a.dart", "bin/b.dart"},
			wantErrContains: []string{"a.dart, b.dart", "GOOGLE_BUILDABLE"},
		},
		{
			name:            "no bin directory",
			files:           []string{"lib/my_app.dart"},
			wantErrContains: []string{"could not find a Dart entrypoint", "GOOGLE_BUILDABLE"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, d := range tc.dirs {
				if err := os.MkdirAll(filepath.Join(dir, d), 0755); err != nil {
					t.Fatalf("creating dir %s: %v", d, err)
				}
			}
			for _, f := range tc.files {
				path := filepath.Join(dir, f)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatalf("creating dir for %s: %v", path, err)
				}
				if err := os.WriteFile(path, []byte("void main() {}\n"), 0644); err != nil {
					t.Fatalf("writing %s: %v", path, err)
				}
			}
			got, err := defaultBuildable(dir)
			if len(tc.wantErrContains) == 0 {
				if err != nil {
					t.Fatalf("defaultBuildable(%q) got error: %v", dir, err)
				}
				if got != tc.want {
					t.Errorf("defaultBuildable(%q) = %q, want %q", dir, got, tc.want)
				}
				return
			}
			var be *buildererror.Error
			if !errors.As(err, &be) || be.Status != buildererror.StatusUnknown {
				t.Fatalf("defaultBuildable(%q) error = %v, want a user error (StatusUnknown)", dir, err)
			}
			for _, sub := range tc.wantErrContains {
				if !strings.Contains(be.Message, sub) {
					t.Errorf("defaultBuildable(%q) error message %q, want it to contain %q", dir, be.Message, sub)
				}
			}
		})
	}
}

func TestLinkServer(t *testing.T) {
	testCases := []struct {
		name      string
		buildable string
		existing  bool
		want      string
	}{
		{
			name:      "default server entrypoint",
			buildable: "bin/server.dart",
			want:      "app/bundle/bin/server",
		},
		{
			name:      "nested entrypoint",
			buildable: "tool/sub/my_app.dart",
			want:      "app/bundle/bin/my_app",
		},
		{
			name:      "replaces existing link",
			buildable: "bin/main.dart",
			existing:  true,
			want:      "app/bundle/bin/main",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			outBin := filepath.Join(t.TempDir(), "server")
			if tc.existing {
				if err := os.Symlink("stale", outBin); err != nil {
					t.Fatalf("creating stale link: %v", err)
				}
			}
			if err := linkServer(outBin, tc.buildable); err != nil {
				t.Fatalf("linkServer(%q, %q) got error: %v", outBin, tc.buildable, err)
			}
			got, err := os.Readlink(outBin)
			if err != nil {
				t.Fatalf("Readlink(%q) got error: %v", outBin, err)
			}
			if got != tc.want {
				t.Errorf("linkServer(%q, %q) links to %q, want %q", outBin, tc.buildable, got, tc.want)
			}
		})
	}
}

// TestBuild must hold every buildpacktest.RunBuild case: the harness re-runs
// the child process as -test.run=TestBuild/^<name>$.
func TestBuild(t *testing.T) {
	const flutterPubspec = `
name: example_flutter_app

dependencies:
  flutter:
    sdk: flutter
`
	flutterFiles := func(buildpackYAML string) map[string]string {
		return map[string]string{
			"pubspec.yaml":        flutterPubspec + buildpackYAML,
			"exe/pubspec.yaml":    "name: example_server\n",
			"exe/bin/server.dart": "void main() {}\n",
			"app/pubspec.yaml":    flutterPubspec,
		}
	}
	testCases := []struct {
		name               string
		files              map[string]string
		envs               []string
		mocks              []*mockprocess.Mock
		wantErr            bool
		wantCommands       []string
		doNotWantCommands  []string
		wantOutputContains string
	}{
		{
			name: "flutter web without flags",
			files: flutterFiles(`
buildpack:
  server: exe
  static: app
`),
			wantCommands:      []string{`dart build cli --target=bin/server.dart --output=(\S*/)?bin/app"`, "flutter build web"},
			doNotWantCommands: []string{"flutter build web --"},
		},
		{
			name: "flutter web with web_build_flags",
			files: flutterFiles(`
buildpack:
  server: exe
  static: app
  web_build_flags: --wasm   --base-href=/app/
`),
			wantCommands: []string{`dart build cli --target=bin/server.dart --output=(\S*/)?bin/app"`, "flutter build web --wasm --base-href=/app/"},
		},
		{
			name: "web_build_flags ignored without flutter",
			files: map[string]string{
				"pubspec.yaml": `
name: example_dart_app

buildpack:
  server: exe
  static: app
  web_build_flags: --wasm
`,
				"exe/pubspec.yaml":    "name: example_server\n",
				"exe/bin/server.dart": "void main() {}\n",
			},
			doNotWantCommands:  []string{"flutter build web"},
			wantOutputContains: "Ignoring buildpack.web_build_flags",
		},
		{
			name: "malformed web_build_flags fails build",
			files: flutterFiles(`
buildpack:
  server: exe
  static: app
  web_build_flags:
    wasm: true
`),
			wantErr:            true,
			doNotWantCommands:  []string{"dart build cli", "flutter build web"},
			wantOutputContains: "must be a string or a list of strings",
		},
		{
			name: "falls back to sole bin dart file",
			files: map[string]string{
				"pubspec.yaml":    "name: my_app\n",
				"bin/my_app.dart": "void main() {}\n",
			},
			wantCommands: []string{`dart build cli --target=bin/my_app.dart --output=(\S*/)?bin/app"`},
		},
		{
			name: "GOOGLE_BUILDABLE overrides fallback",
			files: map[string]string{
				"pubspec.yaml":    "name: my_app\n",
				"bin/my_app.dart": "void main() {}\n",
			},
			envs:         []string{"GOOGLE_BUILDABLE=bin/custom.dart"},
			wantCommands: []string{`dart build cli --target=bin/custom.dart --output=(\S*/)?bin/app"`},
		},
		{
			name: "empty GOOGLE_BUILDABLE falls back",
			files: map[string]string{
				"pubspec.yaml":    "name: my_app\n",
				"bin/my_app.dart": "void main() {}\n",
			},
			envs:         []string{"GOOGLE_BUILDABLE="},
			wantCommands: []string{`dart build cli --target=bin/my_app.dart --output=(\S*/)?bin/app"`},
		},
		{
			name: "ambiguous entrypoint fails before compiling",
			files: map[string]string{
				"pubspec.yaml": "name: my_app\n",
				"bin/a.dart":   "void main() {}\n",
				"bin/b.dart":   "void main() {}\n",
			},
			wantErr:           true,
			doNotWantCommands: []string{"dart build cli"},
		},
		{
			name: "build_runner failure stops the build",
			files: map[string]string{
				"pubspec.yaml":    "name: my_app\ndev_dependencies:\n  build_runner: ^2.0.0\n",
				"bin/server.dart": "void main() {}\n",
			},
			mocks:             []*mockprocess.Mock{mockprocess.New(`^dart run build_runner`, mockprocess.WithExitCode(1))},
			wantErr:           true,
			doNotWantCommands: []string{"dart build cli"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mocks := tc.mocks
			if len(mocks) == 0 {
				// Unmatched commands exit 0, so any mock stubs every ctx.Exec call.
				mocks = []*mockprocess.Mock{mockprocess.New(`^flutter build web`)}
			}
			result, err := buildpacktest.RunBuild(t, BuildFn,
				buildpacktest.WithTestName(tc.name),
				buildpacktest.WithFiles(tc.files),
				buildpacktest.WithEnvs(tc.envs...),
				buildpacktest.WithExecMocks(mocks...),
			)
			if tc.wantErr != (err != nil) {
				t.Fatalf("RunBuild() error = %v, want error? %t, logs: %s", err, tc.wantErr, result.Output)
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
			if tc.wantOutputContains != "" && !strings.Contains(result.Output, tc.wantOutputContains) {
				t.Errorf("build output %q, want it to contain %q", result.Output, tc.wantOutputContains)
			}
		})
	}
}
