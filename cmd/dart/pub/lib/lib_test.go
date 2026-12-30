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

	buildpacktest "github.com/GoogleCloudPlatform/buildpacks/internal/buildpacktest"
)

func TestDetect(t *testing.T) {
	testCases := []struct {
		name  string
		files map[string]string
		want  int
	}{
		{
			name: "with pubspec",
			files: map[string]string{
				"foo.dart":     "",
				"pubspec.yaml": "",
			},
			want: 0,
		},
		{
			name: "with flutter pubspec",
			files: map[string]string{
				"foo.dart": "",
				"pubspec.yaml": `
name: example_flutter_app

dependencies:
	flutter:
		sdk: flutter
`,
			},
			want: 0,
		},
		{
			name: "without pubspec",
			files: map[string]string{
				"foo.dart": "",
			},
			want: 100,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buildpacktest.TestDetect(t, DetectFn, tc.name, tc.files, []string{}, tc.want)
		})
	}
}

func TestBuild(t *testing.T) {
	testCases := []struct {
		name               string
		files              map[string]string
		wantErr            bool
		doNotWantCommands  []string
		wantOutputContains string
	}{
		{
			name: "malformed web_build_flags fails build",
			files: map[string]string{
				"pubspec.yaml": `
name: example_flutter_app

dependencies:
  flutter:
    sdk: flutter

buildpack:
  web_build_flags:
    wasm: true
`,
			},
			wantErr:            true,
			doNotWantCommands:  []string{"dart pub get", "flutter pub get"},
			wantOutputContains: "must be a string or a list of strings",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := buildpacktest.RunBuild(t, BuildFn,
				buildpacktest.WithTestName(tc.name),
				buildpacktest.WithFiles(tc.files),
			)
			if tc.wantErr != (err != nil) {
				t.Fatalf("RunBuild() error = %v, want error? %t, logs: %s", err, tc.wantErr, result.Output)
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
