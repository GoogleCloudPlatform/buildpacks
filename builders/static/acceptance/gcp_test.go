// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package acceptance

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/internal/acceptance"
)

func init() {
	acceptance.DefineFlags()
}

func writeDotfileTestFixtures(setupCtx acceptance.SetupContext) error {
	files := map[string]string{
		".well-known/assetlinks.json": `{"well_known":"WELL_KNOWN_PASS"}`,
		".well-known/.secret":         "SECRET",
		".well-known-evil/secret":     "SECRET",
		"sub/.well-known/secret":      "SECRET",
		".env":                        "SECRET=1",
	}
	for relPath, content := range files {
		fullPath := filepath.Join(setupCtx.SrcDir, relPath)
		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
			return err
		}
	}
	return nil
}

func TestAcceptanceStatic(t *testing.T) {
	imageCtx, cleanup := acceptance.ProvisionImages(t)
	t.Cleanup(cleanup)

	testCases := []acceptance.Test{
		{
			Name:    "simple static app",
			App:     "simple",
			Env:     []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			MustUse: []string{staticServe, nginxUtil},
		},
		{
			Name:    "spa with config and stylesheets",
			App:     "spa_with_config",
			Env:     []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			MustUse: []string{staticServe, nginxUtil},
		},
		{
			Name:      "serves well-known files",
			App:       "simple",
			Path:      "/.well-known/assetlinks.json",
			Env:       []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			Setup:     writeDotfileTestFixtures,
			MustMatch: "WELL_KNOWN_PASS",
			MustUse:   []string{staticServe, nginxUtil},
		},
		{
			Name:                "blocks hidden dotfiles",
			App:                 "simple",
			Path:                "/.env",
			Env:                 []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			Setup:               writeDotfileTestFixtures,
			MustMatchStatusCode: http.StatusNotFound,
			MustMatch:           "404 Not Found",
			MustUse:             []string{staticServe, nginxUtil},
		},
		{
			Name:                "blocks nested dotfiles under well-known",
			App:                 "simple",
			Path:                "/.well-known/.secret",
			Env:                 []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			Setup:               writeDotfileTestFixtures,
			MustMatchStatusCode: http.StatusNotFound,
			MustMatch:           "404 Not Found",
			MustUse:             []string{staticServe, nginxUtil},
		},
		{
			Name:                "blocks well-known prefix lookalikes",
			App:                 "simple",
			Path:                "/.well-known-evil/secret",
			Env:                 []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			Setup:               writeDotfileTestFixtures,
			MustMatchStatusCode: http.StatusNotFound,
			MustMatch:           "404 Not Found",
			MustUse:             []string{staticServe, nginxUtil},
		},
		{
			Name:                "blocks well-known in subdirectories",
			App:                 "simple",
			Path:                "/sub/.well-known/secret",
			Env:                 []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			Setup:               writeDotfileTestFixtures,
			MustMatchStatusCode: http.StatusNotFound,
			MustMatch:           "404 Not Found",
			MustUse:             []string{staticServe, nginxUtil},
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()

			acceptance.TestApp(t, imageCtx, tc)
		})
	}
}

func TestFailuresStatic(t *testing.T) {
	imageCtx, cleanup := acceptance.ProvisionImages(t)
	t.Cleanup(cleanup)

	testCases := []acceptance.FailureTest{
		{
			// Subdirectories are not scanned: index.html must be in the deployed directory.
			Name:      "index html only in dist subdirectory",
			App:       "dist_build",
			Env:       []string{"X_GOOGLE_RELEASE_TRACK=ALPHA"},
			MustMatch: "No buildpack groups passed detection|no buildpacks participating",
			// Detection fails in the lifecycle, not in a buildpack, so no buildpack
			// writes a structured error to $BUILDER_OUTPUT.
			SkipBuilderOutputMatch: true,
		},
	}

	for _, tc := range acceptance.FilterFailureTests(t, testCases) {
		tc := tc
		t.Run(tc.Name, func(t *testing.T) {
			acceptance.TestBuildFailure(t, imageCtx, tc)
		})
	}
}
