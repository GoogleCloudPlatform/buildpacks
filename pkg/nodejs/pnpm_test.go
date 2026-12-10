// Copyright 2023 Google LLC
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
package nodejs

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/internal/testserver"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/tooling"
	"github.com/buildpacks/libcnb/v2"
)

func TestInstallPNPM(t *testing.T) {
	testCases := []struct {
		name        string
		npmResponse string
		packageJSON PackageJSON
		wantFile    string
		wantError   bool
	}{
		{
			name:     "no_version_constraint",
			wantFile: "bin/pnpm",
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "11.0.0"
				},
				"versions": {
					"11.0.0": {
						"name": "npm",
						"version": "11.0.0"
					}
				},
				"modified": "2026-05-21T21:10:55.626Z"
			}`,
			packageJSON: PackageJSON{},
		},
		{
			name:     "valid_version_constraint",
			wantFile: "bin/pnpm",
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "8.4.0"
				},
				"versions": {
					"8.4.0": {
						"name": "npm",
						"version": "8.4.0"
					}
				},
				"modified": "2022-01-27T21:10:55.626Z"
			}`,
			packageJSON: PackageJSON{
				Engines: packageEnginesJSON{
					PNPM: "8.x.x",
				},
			},
		},
		{
			name:     "valid_pnpm12_version_constraint",
			wantFile: "bin/pnpm",
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "11.24.0"
				},
				"versions": {
					"12.0.0": {
						"name": "npm",
						"version": "12.0.0"
					}
				},
				"modified": "2026-08-26T15:12:00.000Z"
			}`,
			packageJSON: PackageJSON{
				Engines: packageEnginesJSON{
					PNPM: "12.x.x",
				},
			},
		},
		{
			name: "invalid_version",
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "8.4.0"
				},
				"versions": {
					"8.4.0": {
						"name": "npm",
						"version": "8.4.0"
					}
				},
				"modified": "2022-01-27T21:10:55.626Z"
			}`,
			packageJSON: PackageJSON{
				Engines: packageEnginesJSON{
					PNPM: ">9.0.0",
				},
			},
			wantError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			testserver.New(
				t,
				testserver.WithHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.Contains(r.URL.String(), ".tar.gz") {
						w.WriteHeader(http.StatusOK)
						w.Write(mockTarballBytes(t))
					} else {
						w.WriteHeader(http.StatusOK)
						w.Write([]byte("pnpm!"))
					}
				})),
				testserver.WithMockURL(&pnpmDownloadURL),
			)
			testserver.New(
				t,
				testserver.WithJSON(tc.npmResponse),
				testserver.WithMockURL(&npmRegistryURL),
			)

			layer := &libcnb.Layer{
				Name:     "pnpm_test",
				Path:     t.TempDir(),
				Metadata: map[string]any{},
			}
			err := InstallPNPM(gcpbuildpack.NewContext(), layer, &tc.packageJSON)
			if tc.wantError == (err == nil) {
				t.Fatalf("InstallPNPM() got error: %v, want error? %v", err, tc.wantError)
			}

			if tc.wantFile != "" {
				fp := filepath.Join(layer.Path, tc.wantFile)
				if _, err := os.Stat(fp); err != nil {
					t.Errorf("Missing file: %s (%v)", fp, err)
				}
			}
		})
	}
}
func TestDetectPNPMVersion(t *testing.T) {
	testCases := []struct {
		name        string
		npmResponse string
		packageJSON PackageJSON
		stackID     string
		wantVersion string
		wantError   bool
	}{
		{
			name:        "no_package.json_returns_pinned_version_from_tooling_bzl",
			packageJSON: PackageJSON{},
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "9.2.0"
				},
				"versions": {
					"9.2.0": {
						"name": "npm",
						"version": "9.2.0"
					}
				},
				"modified": "2022-01-27T21:10:55.626Z"
			}`,
			stackID:     "ubuntu1804",
			wantVersion: "10.12.4", // pinned version for ubuntu1804
		},
		{
			name:        "no_package.json_returns_latest_version_from_tooling_bzl",
			packageJSON: PackageJSON{},
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "9.2.0"
				},
				"versions": {
					"9.2.0": {
						"name": "npm",
						"version": "9.2.0"
					}
				},
				"modified": "2022-01-27T21:10:55.626Z"
			}`,
			stackID:     "ubuntu2204",
			wantVersion: "10.32.1",
		},
		{
			name: "only_engines_version",
			packageJSON: PackageJSON{
				Engines: packageEnginesJSON{
					PNPM: "8.2.0",
				},
			},
			stackID:     "ubuntu2204",
			wantVersion: "8.2.0",
		},
		{
			name: "only_packageManager_version",
			packageJSON: PackageJSON{
				PackageManager: "pnpm@8.2.0",
			},
			stackID:     "ubuntu2204",
			wantVersion: "8.2.0",
		},
		{
			name: "both_engine_and_packageManager_version",
			packageJSON: PackageJSON{
				Engines: packageEnginesJSON{
					PNPM: "8.2.0",
				},
				PackageManager: "pnpm@8.1.0",
			},
			stackID:     "ubuntu2204",
			wantVersion: "8.2.0",
		},
		{
			name: "invalid_packageManager_version",
			packageJSON: PackageJSON{
				PackageManager: "yarn@8.2.0",
			},
			stackID:   "ubuntu2204",
			wantError: true,
		},
		{
			name: "engines_range_resolves_to_pnpm12",
			packageJSON: PackageJSON{
				Engines: packageEnginesJSON{
					PNPM: ">=11",
				},
			},
			npmResponse: `{
				"name": "pnpm",
				"dist-tags": {
					"latest": "11.24.0"
				},
				"versions": {
					"11.24.0": {
						"name": "pnpm",
						"version": "11.24.0"
					},
					"12.0.0": {
						"name": "pnpm",
						"version": "12.0.0"
					}
				}
			}`,
			stackID:     "ubuntu2204",
			wantVersion: "12.0.0",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			testserver.New(
				t,
				testserver.WithJSON(tc.npmResponse),
				testserver.WithMockURL(&npmRegistryURL),
			)

			ctx := gcpbuildpack.NewContext()
			defer tooling.MockData()()

			version, err := detectPNPMVersion(ctx, &tc.packageJSON, tc.stackID)
			if version != tc.wantVersion {
				t.Errorf("detectPNPMVersion() got version: %v, want version: %v", version, tc.wantVersion)
			}
			if tc.wantError == (err == nil) {
				t.Fatalf("detectPNPMVersion() got error: %v, want error? %v", err, tc.wantError)
			}
		})
	}
}

func TestInstallPNPMV11(t *testing.T) {
	npmResponse := `{
		"name": "pnpm",
		"dist-tags": {
			"latest": "11.0.0"
		},
		"versions": {
			"11.0.0": {
				"name": "pnpm",
				"version": "11.0.0"
			}
		}
	}`

	testserver.New(
		t,
		testserver.WithHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.String(), ".tar.gz") {
				w.WriteHeader(http.StatusOK)
				w.Write(mockTarballBytes(t))
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		})),
		testserver.WithMockURL(&pnpmDownloadURL),
	)

	testserver.New(
		t,
		testserver.WithJSON(npmResponse),
		testserver.WithMockURL(&npmRegistryURL),
	)

	layer := &libcnb.Layer{
		Name:     "pnpm_test",
		Path:     t.TempDir(),
		Metadata: map[string]any{},
	}

	pkgJSON := &PackageJSON{
		Engines: packageEnginesJSON{
			PNPM: "11.0.0",
		},
	}

	err := InstallPNPM(gcpbuildpack.NewContext(), layer, pkgJSON)
	if err != nil {
		t.Fatalf("InstallPNPM(ctx, %v, %+v) got error: %v, want nil", layer, pkgJSON, err)
	}

	fp := filepath.Join(layer.Path, "bin/pnpm")
	if _, err := os.Stat(fp); err != nil {
		t.Errorf("os.Stat(%q) got error: %v, want nil", fp, err)
	}

	content, err := os.ReadFile(fp)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) got error: %v", fp, err)
	}
	if !strings.Contains(string(content), "dist/pnpm.mjs") {
		t.Errorf("expected wrapper script in %s, got: %s", fp, string(content))
	}
}

func TestInstallPNPMV11MissingWrapperTarget(t *testing.T) {
	npmResponse := `{
		"name": "pnpm",
		"dist-tags": {
			"latest": "11.0.0"
		},
		"versions": {
			"11.0.0": {
				"name": "pnpm",
				"version": "11.0.0"
			}
		}
	}`

	testserver.New(
		t,
		testserver.WithHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.String(), ".tar.gz") {
				w.WriteHeader(http.StatusOK)
				w.Write(mockTarballWithFiles(t, map[string]string{
					"pnpm": "pnpm!",
				}))
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		})),
		testserver.WithMockURL(&pnpmDownloadURL),
	)

	testserver.New(
		t,
		testserver.WithJSON(npmResponse),
		testserver.WithMockURL(&npmRegistryURL),
	)

	layer := &libcnb.Layer{
		Name:     "pnpm_test",
		Path:     t.TempDir(),
		Metadata: map[string]any{},
	}

	pkgJSON := &PackageJSON{
		Engines: packageEnginesJSON{
			PNPM: "11.0.0",
		},
	}

	err := InstallPNPM(gcpbuildpack.NewContext(), layer, pkgJSON)
	if err == nil {
		t.Fatalf("InstallPNPM should have failed when dist/pnpm.mjs is missing for v11")
	}
}

func TestInstallPNPMV12(t *testing.T) {
	npmResponse := `{
		"name": "pnpm",
		"dist-tags": {
			"latest": "11.24.0"
		},
		"versions": {
			"12.0.0": {
				"name": "pnpm",
				"version": "12.0.0"
			}
		}
	}`

	testserver.New(
		t,
		testserver.WithHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.String(), ".tar.gz") {
				w.WriteHeader(http.StatusOK)
				// pnpm v12 tarball does not contain dist/pnpm.mjs
				w.Write(mockTarballWithFiles(t, map[string]string{
					"pnpm": "pnpm!",
				}))
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		})),
		testserver.WithMockURL(&pnpmDownloadURL),
	)

	testserver.New(
		t,
		testserver.WithJSON(npmResponse),
		testserver.WithMockURL(&npmRegistryURL),
	)

	layer := &libcnb.Layer{
		Name:     "pnpm_test",
		Path:     t.TempDir(),
		Metadata: map[string]any{},
	}

	pkgJSON := &PackageJSON{
		Engines: packageEnginesJSON{
			PNPM: "12.0.0",
		},
	}

	err := InstallPNPM(gcpbuildpack.NewContext(), layer, pkgJSON)
	if err != nil {
		t.Fatalf("InstallPNPM(ctx, %v, %+v) got error: %v, want nil", layer, pkgJSON, err)
	}

	fp := filepath.Join(layer.Path, "bin/pnpm")
	if _, err := os.Stat(fp); err != nil {
		t.Errorf("os.Stat(%q) got error: %v, want nil", fp, err)
	}

	content, err := os.ReadFile(fp)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) got error: %v", fp, err)
	}
	if string(content) != "pnpm!" {
		t.Errorf("expected native binary in %s, got: %s", fp, string(content))
	}
}

func mockTarballBytes(t *testing.T) []byte {
	t.Helper()
	return mockTarballWithFiles(t, map[string]string{
		"pnpm":          "pnpm!",
		"dist/pnpm.mjs": "// pnpm.mjs",
	})
}

func mockTarballWithFiles(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0755,
			Size: int64(len(body)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gw.Close()
	return buf.Bytes()
}

func TestHasPNPMWorkspacePackages(t *testing.T) {
	testCases := []struct {
		name      string
		content   string
		writeFile bool
		emptyRoot bool
		want      bool
		wantErr   bool
	}{
		{name: "empty_root_dir", emptyRoot: true},
		{name: "no_workspace_file"},
		{
			name:      "standard_workspace_packages",
			writeFile: true,
			content:   "packages:\n  - \"apps/*\"\n  - \"packages/*\"\n",
			want:      true,
		},
		{
			name:      "relative_dot_slash_package_pattern",
			writeFile: true,
			content:   "packages:\n  - \"./apps/*\"\n",
			want:      true,
		},
		{
			name:      "exclusion_and_subpackage_pattern",
			writeFile: true,
			content:   "packages:\n  - \"!**/test/**\"\n  - \"packages/*\"\n",
			want:      true,
		},
		{
			name:      "config_only_without_packages",
			writeFile: true,
			content:   "onlyBuiltDependencies:\n  - esbuild\n",
		},
		{
			name:      "empty_packages_list",
			writeFile: true,
			content:   "packages: []\n",
		},
		{
			name:      "only_root_dot_and_exclusions",
			writeFile: true,
			content:   "packages:\n  - \".\"\n  - \"./\"\n  - \"!**/test/**\"\n  - \"\"\n",
		},
		{
			name:      "empty_file",
			writeFile: true,
		},
		{
			name:      "malformed_yaml",
			writeFile: true,
			content:   "packages: [unclosed\n",
			wantErr:   true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var rootDir string
			if !tc.emptyRoot {
				rootDir = t.TempDir()
				if tc.writeFile {
					if err := os.WriteFile(filepath.Join(rootDir, PNPMWorkspace), []byte(tc.content), 0644); err != nil {
						t.Fatalf("os.WriteFile(%s) failed: %v", PNPMWorkspace, err)
					}
				}
			}

			got, err := HasPNPMWorkspacePackages(rootDir)
			if gotErr := err != nil; gotErr != tc.wantErr {
				t.Fatalf("HasPNPMWorkspacePackages(%q) error = %v, wantErr %t", rootDir, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("HasPNPMWorkspacePackages(%q) = %t, want %t", rootDir, got, tc.want)
			}
		})
	}
}
