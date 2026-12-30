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
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
)

func TestDetect(t *testing.T) {
	testCases := []struct {
		name  string
		files map[string]string
		want  int
	}{
		{
			name: ".dart files",
			files: map[string]string{
				"main.dart": "",
			},
			want: 0,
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
			wantCommands:      []string{"flutter build web"},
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
			wantCommands: []string{"flutter build web --wasm --base-href=/app/"},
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
			doNotWantCommands:  []string{"dart compile exe", "flutter build web"},
			wantOutputContains: "must be a string or a list of strings",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := buildpacktest.RunBuild(t, BuildFn,
				buildpacktest.WithTestName(tc.name),
				buildpacktest.WithFiles(tc.files),
				// Unmatched commands exit 0, so this stubs every ctx.Exec call.
				buildpacktest.WithExecMocks(mockprocess.New(`^flutter build web`)),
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
