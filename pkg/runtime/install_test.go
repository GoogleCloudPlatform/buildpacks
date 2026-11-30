// Copyright 2022 Google LLC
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

package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/buildpacks/internal/mockprocess"
	"github.com/GoogleCloudPlatform/buildpacks/internal/testserver"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/fetch"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/testdata"
	"github.com/buildpacks/libcnb/v2"
)

func TestInstallDartSDK(t *testing.T) {
	testCases := []struct {
		name         string
		httpStatus   int
		responseFile string
		wantFile     string
		wantError    bool
	}{
		{
			name:         "successful install",
			responseFile: "testdata/dummy-dart-sdk.zip",
			wantFile:     "lib/foo.txt",
		},
		{
			name:       "invalid version",
			httpStatus: http.StatusNotFound,
			wantError:  true,
		},
		{
			name:       "corrupt zip file",
			httpStatus: http.StatusOK,
			wantError:  true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := gcp.NewContext()
			l := &libcnb.Layer{
				Path:     t.TempDir(),
				Metadata: map[string]any{},
			}
			testserver.New(
				t,
				testserver.WithStatus(tc.httpStatus),
				testserver.WithFile(testdata.MustGetPath(tc.responseFile)),
				testserver.WithMockURL(&dartSdkURL))

			version := "2.15.1"
			err := InstallDartSDK(ctx, l, version)

			if tc.wantError && err == nil {
				t.Fatalf("Expecting error but got nil")
			}
			if !tc.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tc.wantFile != "" {
				fp := filepath.Join(l.Path, tc.wantFile)
				if _, err := os.Stat(fp); err != nil {
					t.Errorf("Failed to extract. Missing file: %s (%v)", fp, err)
				}
				if l.Metadata["version"] != version {
					t.Errorf("Layer Metadata.version = %q, want %q", l.Metadata["version"], version)
				}
			}
		})
	}
}

func TestInstallFlutterSDK(t *testing.T) {
	testCases := []struct {
		name         string
		httpStatus   int
		responseFile string
		wantFile     string
		wantError    bool
	}{
		{
			name:         "successful install",
			responseFile: "testdata/dummy-flutter-sdk.tar.xz",
			wantFile:     "bin/flutter",
		},
		{
			name:       "invalid version",
			httpStatus: http.StatusNotFound,
			wantError:  true,
		},
		{
			name:       "corrupt tar file",
			httpStatus: http.StatusOK,
			wantError:  true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := gcp.NewContext()
			l := &libcnb.Layer{
				Path:     t.TempDir(),
				Metadata: map[string]any{},
			}
			testserver.New(
				t,
				testserver.WithStatus(tc.httpStatus),
				testserver.WithFile(testdata.MustGetPath(tc.responseFile)),
				testserver.WithMockURL(&flutterSdkURL))

			version := "3.29.3"
			err := InstallFlutterSDK(ctx, l, version, "stable/linux/flutter_linux_3.29.3-stable.tar.xz")

			if tc.wantError && err == nil {
				t.Fatalf("Expecting error but got nil")
			}
			if !tc.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tc.wantFile != "" {
				fp := filepath.Join(l.Path, tc.wantFile)
				if _, err := os.Stat(fp); err != nil {
					t.Errorf("Failed to extract. Missing file: %s (%v)", fp, err)
				}
				if l.Metadata["version"] != version {
					t.Errorf("Layer Metadata.version = %q, want %q", l.Metadata["version"], version)
				}
			}
		})
	}

}

func TestInstallRuby(t *testing.T) {
	testCases := []struct {
		name         string
		version      string
		httpStatus   int
		stackID      string
		responseFile string
		wantFile     string
		wantVersion  string
		wantError    bool
		wantCached   bool
	}{
		{
			name:         "successful_install",
			version:      "2.x.x",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantFile:     "lib/foo.txt",
			wantVersion:  "2.2.2",
		},
		{
			name:         "successful_cached_install",
			version:      "2.2.2",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantCached:   true,
		},
		{
			name:         "default_to_highest_available_verions",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantFile:     "lib/foo.txt",
			wantVersion:  "3.3.3",
		},
		{
			name:         "invalid_version",
			version:      ">9.9.9",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantError:    true,
		},
		{
			name:       "not_found",
			version:    "2.2.2",
			httpStatus: http.StatusNotFound,
			wantError:  true,
		},
		{
			name:       "corrupt_tar_file",
			version:    "2.2.2",
			httpStatus: http.StatusOK,
			wantError:  true,
		},
		{
			name:         "successful_install-invalid_stackID_fallback_to_ubuntu1804",
			version:      "2.x.x",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantFile:     "lib/foo.txt",
			wantVersion:  "2.2.2",
			stackID:      "some.invalid.stackID",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// stub the file server
			testserver.New(
				t,
				testserver.WithStatus(tc.httpStatus),
				testserver.WithFile(testdata.MustGetPath(tc.responseFile)),
				testserver.WithMockURL(&googleTarballURL))

			// stub the version manifest
			testserver.New(
				t,
				testserver.WithStatus(http.StatusOK),
				testserver.WithJSON(`["1.1.1","3.3.3","2.2.2"]`),
				testserver.WithMockURL(&runtimeVersionsURL),
			)

			layer := &libcnb.Layer{
				Path:     t.TempDir(),
				Metadata: map[string]any{},
			}
			layer.Cache = true
			if tc.stackID == "" {
				tc.stackID = "google.gae.18"
			}
			ctx := gcp.NewContext(gcp.WithStackID(tc.stackID))
			if tc.wantCached {
				ctx.SetMetadata(layer, versionKey, "2.2.2")
				ctx.SetMetadata(layer, stackKey, tc.stackID)
			}
			isCached, err := InstallTarballIfNotCached(ctx, Ruby, tc.version, layer)
			if tc.wantCached && !isCached {
				t.Fatalf("InstallTarballIfNotCached(ctx, %q, %q) got isCached: %v, want error? %v", Ruby, tc.version, isCached, tc.wantCached)
			}
			if tc.wantError == (err == nil) {
				t.Fatalf("InstallTarballIfNotCached(ctx, %q, %q) got error: %v, want error? %v", Ruby, tc.version, err, tc.wantError)
			}

			if tc.wantFile != "" {
				fp := filepath.Join(layer.Path, tc.wantFile)
				if _, err := os.Stat(fp); err != nil {
					t.Errorf("Failed to extract. Missing file: %s (%v)", fp, err)
				}
			}
			if tc.wantVersion != "" && layer.Metadata["version"] != tc.wantVersion {
				t.Errorf("Layer Metadata.version = %q, want %q", layer.Metadata["version"], tc.wantVersion)
			}
		})
	}
}

func TestInstallSource(t *testing.T) {
	testCases := []struct {
		name                       string
		runtime                    InstallableRuntime
		version                    string
		httpStatus                 int
		stackID                    string
		responseFile               string
		runtimeImageRegion         string
		buildEnv                   string
		wantFile                   string
		wantVersion                string
		wantError                  bool
		wantAR                     bool
		serverlessRuntimesTarballs string
		fasterTarballExtraction    bool
		failZstdFetch              bool
		wantStripComponents        int
		tpcHostname                string
		tpcTarballProject          string
	}{
		{
			name:         "Lorry_when_region_is_not_set",
			runtime:      Ruby,
			version:      "2.x.x",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantFile:     "lib/foo.txt",
			wantVersion:  "2.2.2",
			wantAR:       false,
		},
		{
			name:               "Lorry_when_GOOGLE_BUILD_ENV_is_dev",
			runtime:            Ruby,
			version:            "2.x.x",
			responseFile:       "testdata/dummy-ruby-runtime.tar.gz",
			buildEnv:           "dev",
			runtimeImageRegion: "us-west1",
			wantFile:           "lib/foo.txt",
			wantVersion:        "2.2.2",
			wantAR:             false,
		},
		{
			name:               "Lorry_for_Go_runtime_even_when_region_and_prod_env_are_set",
			runtime:            Go,
			version:            "1.24.5",
			runtimeImageRegion: "us-west1",
			responseFile:       "testdata/dummy-ruby-runtime.tar.gz",
			buildEnv:           "prod",
			wantAR:             false,
		},
		{
			name:               "AR_QA_when_GOOGLE_BUILD_ENV_is_qual",
			runtime:            Python,
			version:            "3.10.0",
			runtimeImageRegion: "us-west1",
			buildEnv:           "qual",
			wantAR:             true,
		},
		{
			name:               "AR_Prod_when_GOOGLE_BUILD_ENV_is_prod",
			runtime:            Nodejs,
			version:            "16.20.0",
			runtimeImageRegion: "us-central1",
			buildEnv:           "prod",
			wantAR:             true,
		},
		{
			name:               "AR_Prod_when_GOOGLE_BUILD_ENV_is_not_set",
			runtime:            Nodejs,
			version:            "16.20.0",
			runtimeImageRegion: "us-central1",
			wantAR:             true,
		},
		{
			name:               "install_with_artifact_registry_1",
			runtime:            Python,
			version:            "3.10.0",
			runtimeImageRegion: "us-west1",
			wantError:          false,
			wantAR:             true,
		},
		{
			name:                       "install_with_artifact_registry_serverless_runtimes",
			runtime:                    Python,
			version:                    "3.10.0",
			runtimeImageRegion:         "us-west1",
			wantError:                  false,
			wantAR:                     true,
			serverlessRuntimesTarballs: "true",
		},
		{
			name:               "install_from_artifact_registry_2",
			runtime:            Nodejs,
			version:            "16.20.0",
			responseFile:       "testdata/dummy-ruby-runtime.tar.gz",
			runtimeImageRegion: "us-west1",
			wantError:          false,
			wantAR:             true,
		},
		{
			name:                "install_from_artifact_registry_3",
			runtime:             OpenJDK,
			version:             "17.1.0",
			responseFile:        "testdata/dummy-ruby-runtime.tar.gz",
			runtimeImageRegion:  "us-central1",
			wantError:           false,
			wantAR:              true,
			wantStripComponents: 1,
		},
		{
			name:                "install_from_artifact_registry_4",
			runtime:             Jetty,
			version:             "latest",
			responseFile:        "testdata/dummy-ruby-runtime.tar.gz",
			runtimeImageRegion:  "us-central1",
			wantError:           false,
			wantAR:              true,
			wantStripComponents: 1,
		},
		{
			name:               "install_from_artifact_registry_for_java_21.0",
			runtime:            CanonicalJDK,
			version:            "21.0",
			stackID:            "google.gae.22",
			responseFile:       "testdata/dummy-ruby-runtime.tar.gz",
			runtimeImageRegion: "us-central1",
			wantError:          false,
			wantAR:             true,
		},
		{
			name:         "missing_runtimeImageRegion",
			runtime:      Nodejs,
			version:      "16.20.0",
			responseFile: "testdata/dummy-ruby-runtime.tar.gz",
			wantError:    false,
			wantAR:       false,
		},
		{
			name:                "AR_Prod_for_jdk_version_with_beta_and_stable_present",
			runtime:             OpenJDK,
			version:             "25.0.1-beta",
			runtimeImageRegion:  "us-central1",
			buildEnv:            "prod",
			wantAR:              true,
			wantVersion:         "25.0.1-beta",
			wantStripComponents: 1,
		},
		{
			name:                "AR_Prod_for_jdk_version_with_beta_exact",
			runtime:             OpenJDK,
			version:             "25.0.1_12-beta",
			runtimeImageRegion:  "us-central1",
			buildEnv:            "prod",
			wantAR:              true,
			wantVersion:         "25.0.1_12-beta",
			wantStripComponents: 1,
		},
		{
			name:                    "install_from_artifact_registry_zstd",
			runtime:                 Nodejs,
			version:                 "24.0.0",
			responseFile:            "testdata/dummy-ruby-runtime.tar.zstd",
			runtimeImageRegion:      "us-west1",
			wantError:               false,
			wantAR:                  true,
			fasterTarballExtraction: true,
		},
		{
			name:                    "install_from_artifact_registry_zstd_fallback",
			runtime:                 Nodejs,
			version:                 "24.0.0",
			responseFile:            "testdata/dummy-ruby-runtime.tar.zstd",
			runtimeImageRegion:      "us-west1",
			wantError:               false,
			wantAR:                  true,
			fasterTarballExtraction: true,
			failZstdFetch:           true,
		},
		{
			name:                "TPC_for_Go_runtime",
			runtime:             Go,
			version:             "1.24.5",
			runtimeImageRegion:  "us-west1",
			tpcHostname:         "us-docker.pkg.dev",
			tpcTarballProject:   "my-tpc-project",
			wantAR:              true,
			wantStripComponents: 0,
		},
		{
			name:                "TPC_for_OpenJDK_runtime",
			runtime:             OpenJDK,
			version:             "17.1.0",
			runtimeImageRegion:  "us-west1",
			tpcHostname:         "us-docker.pkg.dev",
			tpcTarballProject:   "my-tpc-project",
			wantAR:              true,
			wantStripComponents: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// stub the file server
			testserver.New(
				t,
				testserver.WithStatus(tc.httpStatus),
				testserver.WithFile(testdata.MustGetPath(tc.responseFile)),
				testserver.WithMockURL(&googleTarballURL))

			testserver.New(
				t,
				testserver.WithStatus(tc.httpStatus),
				testserver.WithFile(testdata.MustGetPath(tc.responseFile)),
				testserver.WithMockURL(&goTarballURL))

			// stub the version manifest
			testserver.New(
				t,
				testserver.WithStatus(http.StatusOK),
				testserver.WithJSON(`["1.1.1","3.3.3","2.2.2","16.20.0","24.0.0"]`),
				testserver.WithMockURL(&runtimeVersionsURL),
			)
			fetchedFromAR := false
			defer func(fn func(url, fallbackURL, dir string, stripComponents int, ctx *gcp.Context) error) {
				fetch.ARImage = fn
			}(fetch.ARImage)

			fetch.ARImage = func(url, fallbackURL, dir string, stripComponents int, ctx *gcp.Context) error {
				fetchedFromAR = true
				if stripComponents != tc.wantStripComponents {
					t.Errorf("fetch.ARImage stripComponents = %d, want %d for test %s", stripComponents, tc.wantStripComponents, tc.name)
				}
				if tc.fasterTarballExtraction && !tc.failZstdFetch {
					if !strings.Contains(url, "zstd") {
						t.Errorf("For zstd, fetch.ARImage URL %q does not contain expected string \"zstd\"", url)
					}
					if !strings.Contains(fallbackURL, "zstd") {
						t.Errorf("For zstd, fetch.ARImage fallbackURL %q does not contain expected string \"zstd\"", fallbackURL)
					}
				}
				if tc.fasterTarballExtraction && tc.failZstdFetch {
					if strings.Contains(url, "zstd") {
						return fmt.Errorf("simulated zstd fetch failure")
					}
				}
				return nil
			}

			defer func(fn func(url, fallbackURL string, ctx *gcp.Context) ([]string, error)) {
				fetch.ARVersions = fn
			}(fetch.ARVersions)

			fetch.ARVersions = func(url, fallbackURL string, ctx *gcp.Context) ([]string, error) {
				return []string{"11.0.21_9-post-Ubuntu-0ubuntu122.04", "17.0.9_9-Ubuntu-122.04", "21.0.1_12-Ubuntu-222.04", "17.0.1_12-beta", "17.0.1_13"}, nil
			}

			layer := &libcnb.Layer{
				Path:     t.TempDir(),
				Metadata: map[string]any{},
			}

			layer.Cache = true
			if tc.stackID == "" {
				tc.stackID = "google.gae.18"
			}
			ctx := gcp.NewContext(gcp.WithStackID(tc.stackID))
			if tc.runtimeImageRegion != "" {
				t.Setenv(env.RuntimeImageRegion, tc.runtimeImageRegion)
			}
			if tc.serverlessRuntimesTarballs != "" {
				t.Setenv(env.ServerlessRuntimesTarballs, tc.serverlessRuntimesTarballs)
			}
			if tc.buildEnv != "" {
				t.Setenv(env.BuildEnv, tc.buildEnv)
			}
			if tc.fasterTarballExtraction {
				t.Setenv(env.FasterTarballExtraction, "true")
			}
			if tc.tpcHostname != "" {
				t.Setenv(env.TPCHostname, tc.tpcHostname)
			}
			if tc.tpcTarballProject != "" {
				t.Setenv(env.TPCTarballProject, tc.tpcTarballProject)
			}
			_, err := InstallTarballIfNotCached(ctx, tc.runtime, tc.version, layer)
			if tc.wantError == (err == nil) {
				t.Fatalf("InstallTarballIfNotCached(ctx, %q, %q) got error: %v, want error? %v", tc.runtime, tc.version, err, tc.wantError)
			}

			if tc.wantAR != fetchedFromAR {
				t.Errorf("Fetched runtime from AR = %v and want AR = %v", fetchedFromAR, tc.wantAR)
			}

			if !tc.wantError {
				if tc.wantFile != "" {
					fp := filepath.Join(layer.Path, tc.wantFile)
					if _, err := os.Stat(fp); err != nil {
						t.Errorf("Failed to extract. Missing file: %s (%v)", fp, err)
					}
				}
				if tc.wantVersion != "" && layer.Metadata["version"] != tc.wantVersion {
					t.Errorf("Layer Metadata.version = %q, want %q", layer.Metadata["version"], tc.wantVersion)
				}
			}
		})
	}
}

func TestFetchZstd(t *testing.T) {
	testCases := []struct {
		name                    string
		fasterTarballExtraction string
		googleRuntime           string
		runtime                 InstallableRuntime
		version                 string
		arImageErr              error
		clearLayerFail          bool
		wantFetched             bool
		wantErr                 bool
	}{
		{
			name:        "faster_tarball_extraction_not_set",
			runtime:     Nodejs,
			version:     "24.19.0",
			wantFetched: false,
		},
		{
			name:                    "faster_tarball_extraction_not_true",
			fasterTarballExtraction: "false",
			runtime:                 Nodejs,
			version:                 "24.19.0",
			wantFetched:             false,
		},
		{
			name:                    "unsupported_runtime",
			fasterTarballExtraction: "true",
			runtime:                 Nodejs,
			version:                 "18.20.8",
			wantFetched:             false,
		},
		{
			name:                    "pid1_in_php_build_has_no_zstd_copy",
			fasterTarballExtraction: "true",
			googleRuntime:           "php84",
			runtime:                 Pid1,
			version:                 "1.0.8",
			wantFetched:             false,
		},
		{
			name:                    "universal_build_without_google_runtime",
			fasterTarballExtraction: "true",
			runtime:                 Nodejs,
			version:                 "24.19.0",
			wantFetched:             true,
		},
		{
			name:                    "arimage_fetch_success",
			fasterTarballExtraction: "true",
			googleRuntime:           "nodejs24",
			runtime:                 Nodejs,
			version:                 "24.19.0",
			wantFetched:             true,
		},
		{
			name:                    "arimage_fetch_fail_clearlayer_success",
			fasterTarballExtraction: "true",
			googleRuntime:           "nodejs24",
			runtime:                 Nodejs,
			version:                 "24.19.0",
			arImageErr:              errors.New("fetching AR image failed"),
			wantFetched:             false,
		},
		{
			name:                    "arimage_fetch_fail_clearlayer_fail",
			fasterTarballExtraction: "true",
			googleRuntime:           "nodejs24",
			runtime:                 Nodejs,
			version:                 "24.19.0",
			arImageErr:              errors.New("fetching AR image failed"),
			clearLayerFail:          true,
			wantFetched:             false,
			wantErr:                 true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.fasterTarballExtraction != "" {
				t.Setenv(env.FasterTarballExtraction, tc.fasterTarballExtraction)
			} else {
				t.Setenv(env.FasterTarballExtraction, "")
			}
			if tc.googleRuntime != "" {
				t.Setenv(env.Runtime, tc.googleRuntime)
			} else {
				t.Setenv(env.Runtime, "")
			}

			defer func(fn func(url, fallbackURL, dir string, stripComponents int, ctx *gcp.Context) error) {
				fetch.ARImage = fn
			}(fetch.ARImage)
			fetch.ARImage = func(url, fallbackURL, dir string, stripComponents int, ctx *gcp.Context) error {
				if !strings.Contains(url, "zstd") {
					t.Errorf("fetch.ARImage URL %q does not contain expected string 'zstd'", url)
				}
				return tc.arImageErr
			}

			ctx := gcp.NewContext()
			layerDir := t.TempDir()
			layer := &libcnb.Layer{
				Path: layerDir,
			}

			if tc.clearLayerFail {
				// Make ClearLayer fail by removing write permissions on parent dir.
				if err := os.Chmod(filepath.Dir(layer.Path), 0555); err != nil {
					t.Fatalf("Failed to chmod parent dir: %v", err)
				}
				defer os.Chmod(filepath.Dir(layer.Path), 0755)
			}

			fetched, err := fetchZstd(ctx, "hostname", "registry", Ubuntu2404, tc.runtime, tc.version, layer, 0)
			if tc.wantErr != (err != nil) {
				t.Errorf("fetchZstd(%q, %q) returned error %v, want error: %t", tc.runtime, tc.version, err, tc.wantErr)
			}
			if fetched != tc.wantFetched {
				t.Errorf("fetchZstd(%q, %q) = %t, want %t", tc.runtime, tc.version, fetched, tc.wantFetched)
			}
		})
	}
}

func TestPinGemAndBundlerVersion(t *testing.T) {
	testCases := []struct {
		name         string
		version      string
		wantRubygems string
		wantBundler1 string
		wantBundler2 string
		fail         bool
		wantError    string
		mocks        []*mockprocess.Mock
	}{
		{
			name:         "Ruby 3.0.x uses rubygems 3.2.26",
			version:      "3.0.x",
			wantRubygems: "3.2.26",
			wantBundler1: "1.17.3",
			wantBundler2: "2.1.4",
		},
		{
			name:         "Ruby 2.x uses rubygems 3.1.2",
			version:      "2.x.x",
			wantRubygems: "3.1.2",
			wantBundler1: "1.17.3",
			wantBundler2: "2.1.4",
		},
		{
			name:         "Ruby 3.2+ uses rubygems 3.3.15",
			version:      "3.2.x",
			wantRubygems: "3.3.15",
			wantBundler2: "2.1.4",
		},
		{
			name:         "Ruby_4.x__rubygems_4.0.3",
			version:      "4.x.x",
			wantRubygems: "4.0.3",
			wantBundler2: "4.0.3",
		},
		{
			name:    "gem update fails",
			version: "2.7.6",
			mocks: []*mockprocess.Mock{mockprocess.New(".*gem update.*", mockprocess.WithExitCode(1),
				mockprocess.WithStderr("internal error reason"))},
			fail:      true,
			wantError: "internal error reason",
		},
		{
			name:    "gem install bundle fails",
			version: "2.7.6",
			mocks: []*mockprocess.Mock{mockprocess.New(".*gem install.*", mockprocess.WithExitCode(1),
				mockprocess.WithStderr("Bundle update failure reason"))},
			fail:      true,
			wantError: "Bundle update failure reason",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			logger := log.New(buf, "", 0)

			opts := []gcp.ContextOption{gcp.WithLogger(logger)}

			eCmd, err := mockprocess.NewExecCmd(tc.mocks...)
			if err != nil {
				t.Fatalf("PinGemAndBundlerVersion(ctx, %q, l) - error creating mock exec command: %v",
					tc.version, err)
			}
			opts = append(opts, gcp.WithExecCmd(eCmd))

			ctx := gcpbuildpack.NewContext(opts...)

			layer := &libcnb.Layer{
				Path:     t.TempDir(),
				Metadata: map[string]any{},
			}

			err = PinGemAndBundlerVersion(ctx, tc.version, layer)
			if err != nil && !tc.fail {
				t.Errorf("TesPinGemAndBundlerVersion(ctx, %q, l) got error \n%q\n want nil", tc.version, err)
			}
			if err == nil && tc.fail {
				t.Errorf("TestPinGemAndBundlerVersion(ctx, %q, l) got error \nnil\n want %q",
					tc.version, tc.wantError)
			}

			logOutput := buf.String()

			if tc.wantRubygems != "" {
				wantRubygemsLog := fmt.Sprintf("Installing RubyGems %s", tc.wantRubygems)

				if !strings.Contains(logOutput, wantRubygemsLog) {
					t.Errorf(
						"PinGemAndBundlerVersion(ctx, %q, l) log output does not contain expected rubygems string: %s",
						tc.version, wantRubygemsLog)
				}
			}

			if tc.wantBundler2 != "" {
				wantBundlerLog := fmt.Sprintf("Installing bundler %s", tc.wantBundler2)
				if tc.wantBundler1 != "" {
					wantBundlerLog = fmt.Sprintf("Installing bundler %s and %s", tc.wantBundler1, tc.wantBundler2)
				}
				if !strings.Contains(logOutput, wantBundlerLog) {
					t.Errorf(
						"PinGemAndBundlerVersion(ctx, %q, l) log output does not contain expected bundler string: %s",
						tc.version, wantBundlerLog)
				}
			}

			if tc.wantError != "" {
				if !strings.Contains(err.Error(), tc.wantError) {
					t.Errorf("PinGemAndBundlerVersion(ctx, %q, l) error = %s, want %s", tc.version,
						err.Error(), tc.wantError)
				}
			}
		})
	}
}

func TestRuntimeImageURL(t *testing.T) {
	testCases := []struct {
		name     string
		runtime  InstallableRuntime
		osName   string
		version  string
		region   string
		registry string
		want     string
	}{
		{
			name:     "python_qual",
			runtime:  "python",
			osName:   "ubuntu2204",
			version:  "3.7.2",
			region:   "us",
			registry: "serverless-runtimes-qa",
			want:     "us-docker.pkg.dev/serverless-runtimes-qa/runtimes-ubuntu2204/python:3.7.2",
		},
		{
			name:     "nodejs_prod_gae",
			runtime:  "nodejs",
			osName:   "ubuntu2204",
			version:  "18.18.1",
			region:   "eu",
			registry: "gae-runtimes",
			want:     "eu-docker.pkg.dev/gae-runtimes/runtimes-ubuntu2204/nodejs:18.18.1",
		},
		{
			name:     "php_prod_serverless",
			runtime:  "php",
			osName:   "ubuntu2204",
			version:  "8.2.0",
			region:   "us-west1",
			registry: "serverless-runtimes",
			want:     "us-west1-docker.pkg.dev/serverless-runtimes/runtimes-ubuntu2204/php:8.2.0",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := gcp.NewContext()
			hostname, err := arHostname(ctx, tc.region)
			if err != nil {
				t.Fatalf("arHostname(%q) failed: %v", tc.region, err)
			}
			got := runtimeImageURL(hostname, tc.registry, tc.osName, tc.runtime, tc.version)
			if got != tc.want {
				t.Errorf("runtimeImageURL() got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRuntimeImageURLZstd(t *testing.T) {
	testCases := []struct {
		name     string
		runtime  InstallableRuntime
		osName   string
		version  string
		region   string
		registry string
		want     string
	}{
		{
			name:     "nodejs24_zstd",
			runtime:  "nodejs",
			osName:   "ubuntu2204",
			version:  "24.0.0",
			region:   "us",
			registry: "serverless-runtimes-qa",
			want:     "us-docker.pkg.dev/serverless-runtimes-qa/runtimes-ubuntu2204/zstd/nodejs:24.0.0",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := gcp.NewContext()
			hostname, err := arHostname(ctx, tc.region)
			if err != nil {
				t.Fatalf("arHostname(%q) failed: %v", tc.region, err)
			}
			got := runtimeImageURLZstd(hostname, tc.registry, tc.osName, tc.runtime, tc.version)
			if got != tc.want {
				t.Errorf("runtimeImageURLZstd() got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFallbackRuntimeImageURL(t *testing.T) {
	testCases := []struct {
		name     string
		runtime  InstallableRuntime
		osName   string
		version  string
		hostname string
		registry string
		isZstd   bool
		want     string
	}{
		{
			name:     "non-TPC non-zstd",
			runtime:  Nodejs,
			osName:   "ubuntu2204",
			version:  "18.18.1",
			hostname: "us-central1-docker.pkg.dev",
			registry: "gae-runtimes",
			isZstd:   false,
			want:     "us-docker.pkg.dev/gae-runtimes/runtimes-ubuntu2204/nodejs:18.18.1",
		},
		{
			name:     "non-TPC zstd",
			runtime:  Nodejs,
			osName:   "ubuntu2204",
			version:  "18.18.1",
			hostname: "us-central1-docker.pkg.dev",
			registry: "gae-runtimes",
			isZstd:   true,
			want:     "us-docker.pkg.dev/gae-runtimes/runtimes-ubuntu2204/zstd/nodejs:18.18.1",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := gcp.NewContext()
			got, err := fallbackRuntimeImageURL(ctx, tc.hostname, tc.registry, tc.osName, tc.runtime, tc.version, tc.isZstd)
			if err != nil {
				t.Fatalf("fallbackRuntimeImageURL() failed: %v", err)
			}
			if got != tc.want {
				t.Errorf("fallbackRuntimeImageURL() got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGetTarballRegistry(t *testing.T) {
	testCases := []struct {
		name                       string
		buildEnv                   string
		serverlessRuntimesTarballs string
		want                       string
	}{
		{
			name:     "dev_env",
			buildEnv: "dev",
			want:     tarballRegistryDev,
		},
		{
			name:     "qual_env",
			buildEnv: "qual",
			want:     tarballRegistryQual,
		},
		{
			name:     "prod_env_without_serverless_runtimes_flag",
			buildEnv: "prod",
			want:     tarballRegistryProdGae,
		},
		{
			name:                       "prod_env_with_serverless_runtimes_flag",
			buildEnv:                   "prod",
			serverlessRuntimesTarballs: "true",
			want:                       tarballRegistryProdServerless,
		},
		{
			name: "unspecified_env_defaults_to_prod",
			want: tarballRegistryProdGae,
		},
		{
			name:                       "unspecified_env_with_serverless_runtimes_flag",
			serverlessRuntimesTarballs: "true",
			want:                       tarballRegistryProdServerless,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.buildEnv != "" {
				t.Setenv(env.BuildEnv, tc.buildEnv)
			}
			if tc.serverlessRuntimesTarballs != "" {
				t.Setenv(env.ServerlessRuntimesTarballs, tc.serverlessRuntimesTarballs)
			}
			got := tarballRegistry()
			if got != tc.want {
				t.Errorf("tarballRegistry() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateMinFlexVersion(t *testing.T) {
	testCases := []struct {
		name       string
		version    string
		minVersion string
		runtime    InstallableRuntime
		env        string
		envRuntime string
		wantErr    bool
	}{
		{
			name:       "non language runtime pid1",
			version:    "2.8",
			minVersion: "3.7.0",
			runtime:    Pid1,
			wantErr:    false,
		},
		{
			name:       "non language runtime nginx",
			version:    "2.8",
			minVersion: "3.7.0",
			runtime:    Nginx,
			wantErr:    false,
		},
		{
			name:       "valid version",
			version:    "3.7.2",
			minVersion: "3.7.0",
			wantErr:    false,
		},
		{
			name:       "version below min version",
			version:    "2.8",
			minVersion: "3.7.0",
			wantErr:    true,
		},
		{
			name:       "invalid semver in env",
			version:    "4.3.2",
			minVersion: "cde",
			wantErr:    false,
		},
		{
			name:       "invalid semver version input",
			version:    "abc",
			minVersion: "3.7.0",
			wantErr:    true,
		},
		{
			name:    "non flex environment",
			env:     env.TargetPlatformAppEngine,
			wantErr: false,
		},
		{
			name:       "no validation if runtime does not match",
			env:        env.TargetPlatformFlex,
			version:    "abc",
			minVersion: "3.7.0",
			runtime:    Python,
			envRuntime: "php",
			wantErr:    false,
		},
	}
	t.Setenv(env.XGoogleTargetPlatform, env.TargetPlatformFlex)
	t.Setenv(env.Runtime, "python")
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := Python
			if tc.runtime != "" {
				runtime = tc.runtime
			}
			if tc.envRuntime != "" {
				t.Setenv(env.Runtime, tc.envRuntime)
			}

			ctx := gcp.NewContext()
			if tc.env != "" {
				t.Setenv(env.XGoogleTargetPlatform, tc.env)
			}
			t.Setenv(env.FlexMinVersion, tc.minVersion)
			err := ValidateFlexMinVersion(ctx, runtime, tc.version)
			gotErr := err != nil
			if gotErr != tc.wantErr {
				t.Errorf("ValidateMinFlexVersion(%v)= %v, want error presence: %v, ", tc.version, err, tc.wantErr)
			}

			t.Setenv(env.Runtime, "python")
		})
	}
}

func TestRuntimeMatchesInstallableRuntime(t *testing.T) {
	tests := []struct {
		installableRuntime InstallableRuntime
		env                string
		want               bool
	}{
		{
			installableRuntime: OpenJDK,
			env:                "java",
			want:               true,
		},
		{
			installableRuntime: CanonicalJDK,
			env:                "java",
			want:               true,
		},
		{
			installableRuntime: AspNetCore,
			env:                "dotnet",
			want:               true,
		},
		{
			installableRuntime: DotnetSDK,
			env:                "dotnet",
			want:               true,
		},
		{
			installableRuntime: Python,
			env:                "nodejs",
			want:               false,
		},
		{
			installableRuntime: Nodejs,
			env:                "nodejs",
			want:               true,
		},
	}

	for _, tc := range tests {
		t.Setenv(env.Runtime, tc.env)
		got := runtimeMatchesInstallableRuntime(tc.installableRuntime)
		if got != tc.want {
			t.Errorf("runtimeMatchesInstallableRuntime(%v) = %v, want: %v", tc.installableRuntime, got, tc.want)
		}
	}
}

func TestResolveVersionARFallback(t *testing.T) {
	testCases := []struct {
		name               string
		runtime            InstallableRuntime
		versionConstraint  string
		runtimeImageRegion string
		primaryARVersions  []string
		primaryARError     error
		fallbackARVersions []string
		fallbackARError    error
		wantVersion        string
		wantErr            bool
	}{
		{
			name:               "Primary OK, Version Found",
			runtime:            Nodejs,
			versionConstraint:  "18.x.x",
			runtimeImageRegion: "europe-west1",
			primaryARVersions:  []string{"18.15.0", "18.16.0"},
			fallbackARVersions: []string{"18.14.0"},
			wantVersion:        "18.16.0",
		},
		{
			name:               "Primary OK, Version NOT Found, Fallback OK, Version Found",
			runtime:            Nodejs,
			versionConstraint:  "18.17.x",
			runtimeImageRegion: "europe-west1",
			primaryARVersions:  []string{"18.15.0", "18.16.0"},
			fallbackARVersions: []string{"18.16.0", "18.17.0"},
			wantVersion:        "18.17.0",
		},
		{
			name:               "Primary OK, Version NOT Found, Fallback OK, Version NOT Found",
			runtime:            Nodejs,
			versionConstraint:  "19.x.x",
			runtimeImageRegion: "europe-west1",
			primaryARVersions:  []string{"18.15.0", "18.16.0"},
			fallbackARVersions: []string{"18.16.0", "18.17.0"},
			wantErr:            true,
		},
		{
			name:               "Primary ERR, Fallback OK, Version Found",
			runtime:            Nodejs,
			versionConstraint:  "18.17.x",
			runtimeImageRegion: "asia-east1",
			primaryARError:     errors.New("primary region down"),
			fallbackARVersions: []string{"18.16.0", "18.17.0"},
			wantVersion:        "18.17.0",
		},
		{
			name:               "Primary ERR, Fallback OK, Version NOT Found",
			runtime:            Nodejs,
			versionConstraint:  "19.x.x",
			runtimeImageRegion: "asia-east1",
			primaryARError:     errors.New("primary region down"),
			fallbackARVersions: []string{"18.16.0", "18.17.0"},
			wantErr:            true,
		},
		{
			name:               "Primary ERR, Fallback ERR",
			runtime:            Nodejs,
			versionConstraint:  "18.x.x",
			runtimeImageRegion: "australia-southeast1",
			primaryARError:     errors.New("primary region down"),
			fallbackARError:    errors.New("fallback region down"),
			wantErr:            true,
		},
		{
			name:               "Primary OK, Version NOT Found, Fallback ERR",
			runtime:            Nodejs,
			versionConstraint:  "18.17.x",
			runtimeImageRegion: "europe-west2",
			primaryARVersions:  []string{"18.15.0", "18.16.0"},
			fallbackARError:    errors.New("fallback region down"),
			wantErr:            true,
		},
		{
			name:               "OpenJDK Primary OK, Fallback has version",
			runtime:            OpenJDK,
			versionConstraint:  "11",
			runtimeImageRegion: "europe-west3",
			primaryARVersions:  []string{"8.0.302_8"},
			fallbackARVersions: []string{"11.0.21_9", "11.0.22_10"},
			wantVersion:        "11.0.22_10",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(env.RuntimeImageRegion, tc.runtimeImageRegion)
			t.Setenv(env.BuildEnv, "prod") // Ensure AR is used

			origARVersions := fetch.ARVersions
			defer func() {
				fetch.ARVersions = origARVersions
			}()

			fetch.ARVersions = func(url, fallbackURL string, ctx *gcp.Context) ([]string, error) {
				if fallbackURL != "" {
					return nil, errors.New("fallbackURL should be empty in fetch.ARVersions calls")
				}
				if strings.Contains(url, tc.runtimeImageRegion) {
					return tc.primaryARVersions, tc.primaryARError
				}
				if strings.Contains(url, fallbackRegion) {
					return tc.fallbackARVersions, tc.fallbackARError
				}
				return nil, fmt.Errorf("unexpected URL in ARVersions mock: %s", url)
			}

			ctx := gcp.NewContext(gcp.WithStackID("google.22"))
			gotVersion, err := ResolveVersion(ctx, tc.runtime, tc.versionConstraint, "ubuntu2204")

			if tc.wantErr {
				if err == nil {
					t.Errorf("ResolveVersion(%q, %q) succeeded, want error", tc.runtime, tc.versionConstraint)
				}
			} else {
				if err != nil {
					t.Fatalf("ResolveVersion(%q, %q) failed: %v", tc.runtime, tc.versionConstraint, err)
				}
				if gotVersion != tc.wantVersion {
					t.Errorf("ResolveVersion(%q, %q) = %q, want %q", tc.runtime, tc.versionConstraint, gotVersion, tc.wantVersion)
				}
			}
		})
	}
}

func TestIsZstdSupportedRuntime(t *testing.T) {
	testCases := []struct {
		name       string
		runtimeEnv string
		want       bool
	}{
		{
			name:       "nodejs20 is supported",
			runtimeEnv: "nodejs20",
			want:       true,
		},
		{
			name:       "nodejs22 is supported",
			runtimeEnv: "nodejs22",
			want:       true,
		},
		{
			name:       "nodejs24 is supported",
			runtimeEnv: "nodejs24",
			want:       true,
		},
		{
			name:       "nodejs26 is supported",
			runtimeEnv: "nodejs26",
			want:       true,
		},
		{
			name:       "nodejs18 is not supported",
			runtimeEnv: "nodejs18",
			want:       false,
		},
		{
			name:       "nodejs generic is not supported",
			runtimeEnv: "nodejs",
			want:       false,
		},
		{
			name:       "python310 is supported",
			runtimeEnv: "python310",
			want:       true,
		},
		{
			name:       "python314 is supported",
			runtimeEnv: "python314",
			want:       true,
		},
		{
			name:       "python315 is supported",
			runtimeEnv: "python315",
			want:       true,
		},
		{
			name:       "python316 is supported",
			runtimeEnv: "python316",
			want:       true,
		},
		{
			name:       "python38 is not supported",
			runtimeEnv: "python38",
			want:       false,
		},
		{
			name:       "ruby32 is supported",
			runtimeEnv: "ruby32",
			want:       true,
		},
		{
			name:       "ruby40 is supported",
			runtimeEnv: "ruby40",
			want:       true,
		},
		{
			name:       "ruby41 is supported",
			runtimeEnv: "ruby41",
			want:       true,
		},
		{
			name:       "php82 is supported",
			runtimeEnv: "php82",
			want:       true,
		},
		{
			name:       "php85 is supported",
			runtimeEnv: "php85",
			want:       true,
		},
		{
			name:       "php86 is supported",
			runtimeEnv: "php86",
			want:       true,
		},
		{
			name:       "java17 is supported",
			runtimeEnv: "java17",
			want:       true,
		},
		{
			name:       "java21 is supported",
			runtimeEnv: "java21",
			want:       true,
		},
		{
			name:       "java25 is supported",
			runtimeEnv: "java25",
			want:       true,
		},
		{
			name:       "dotnet8 is supported",
			runtimeEnv: "dotnet8",
			want:       true,
		},
		{
			name:       "dotnet10 is supported",
			runtimeEnv: "dotnet10",
			want:       true,
		},
		{
			name:       "go is not supported",
			runtimeEnv: "go126",
			want:       false,
		},
		{
			name:       "static24 is not supported",
			runtimeEnv: "static24",
			want:       false,
		},
		{
			name:       "empty string is not supported",
			runtimeEnv: "",
			want:       false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := isZstdSupportedRuntime(tc.runtimeEnv)
			if got != tc.want {
				t.Errorf("isZstdSupportedRuntime(%q) = %v, want %v", tc.runtimeEnv, got, tc.want)
			}
		})
	}
}

func TestZstdAvailable(t *testing.T) {
	testCases := []struct {
		runtime InstallableRuntime
		version string
		want    bool
	}{
		{runtime: Nodejs, version: "24.19.0", want: true},
		{runtime: Nodejs, version: "20.20.2", want: true},
		{runtime: Nodejs, version: "18.20.8", want: false},
		{runtime: Python, version: "3.13.14", want: true},
		{runtime: Python, version: "3.9.23", want: false},
		{runtime: Ruby, version: "3.3.12", want: true},
		{runtime: PHP, version: "8.4.25", want: true},
		{runtime: PHP, version: "8.1.33", want: false},
		{runtime: OpenJDK, version: "8.0.504_1", want: false},
		{runtime: OpenJDK, version: "11.0.32_9", want: false},
		{runtime: OpenJDK, version: "17.0.20_8", want: true},
		{runtime: OpenJDK, version: "25.0.4_7.0.LTS", want: true},
		{runtime: CanonicalJDK, version: "21.0.12_8-1-24.04-Ubuntu", want: true},
		{runtime: DotnetSDK, version: "8.0.425", want: true},
		{runtime: AspNetCore, version: "10.0.12", want: true},
		{runtime: DotnetSDK, version: "6.0.428", want: false},
		{runtime: Bun, version: "1.4.2", want: true},
		{runtime: Nginx, version: "1.31.6", want: true},
		{runtime: Pid1, version: "1.0.8", want: false},
		{runtime: Go, version: "1.25.4", want: false},
		{runtime: Jetty, version: "latest", want: false},
		{runtime: CanonicalNginx, version: "1.24.0", want: false},
		{runtime: Nodejs, version: "", want: false},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("%s_%s", tc.runtime, tc.version), func(t *testing.T) {
			if got := zstdAvailable(tc.runtime, tc.version); got != tc.want {
				t.Errorf("zstdAvailable(%q, %q) = %v, want %v", tc.runtime, tc.version, got, tc.want)
			}
		})
	}
}

func TestCheckLocalRuntimeVersion(t *testing.T) {
	testCases := []struct {
		name       string
		runtime    InstallableRuntime
		mocks      []*mockprocess.Mock
		want       string
		wantErr    bool
		wantErrStr string
	}{
		{
			name:    "success python3",
			runtime: Python,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`python3 -c.*`, mockprocess.WithStdout("3.10.1\n")),
			},
			want: "3.10.1",
		},
		{
			name:    "fallback to python",
			runtime: Python,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`python3 -c.*`, mockprocess.WithExitCode(1)),
				mockprocess.New(`python -c.*`, mockprocess.WithStdout("3.10.1\n")),
			},
			want: "3.10.1",
		},
		{
			name:    "empty output handled",
			runtime: Python,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`python3 -c.*`, mockprocess.WithStdout("")),
				mockprocess.New(`python -c.*`, mockprocess.WithStdout("")),
			},
			wantErr:    true,
			wantErrStr: "returned empty output",
		},
		{
			name:    "all commands fail",
			runtime: Python,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`python3 -c.*`, mockprocess.WithExitCode(1), mockprocess.WithStderr("python3 not found")),
				mockprocess.New(`python -c.*`, mockprocess.WithExitCode(1), mockprocess.WithStderr("python not found")),
			},
			wantErr:    true,
			wantErrStr: "failed to check local python version using any candidate command",
		},
		{
			name:    "success php",
			runtime: PHP,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`php -r.*`, mockprocess.WithStdout("8.3.12\n")),
			},
			want: "8.3.12",
		},
		{
			name:    "fallback to php `--version`",
			runtime: PHP,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`php -r.*`, mockprocess.WithExitCode(1)),
				mockprocess.New(`php --version`, mockprocess.WithStdout("PHP 8.3.12 (cli) ...\n")),
			},
			want: "8.3.12",
		},
		{
			name:    "success ruby",
			runtime: Ruby,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`ruby -e.*`, mockprocess.WithStdout("3.3.8\n")),
			},
			want: "3.3.8",
		},
		{
			name:    "fallback to ruby `--version`",
			runtime: Ruby,
			mocks: []*mockprocess.Mock{
				mockprocess.New(`ruby -e.*`, mockprocess.WithExitCode(1)),
				mockprocess.New(`ruby --version`, mockprocess.WithStdout("ruby 3.3.8 (2025-04-09 revision b200bad6cd) [x86_64-linux-gnu]\n")),
			},
			want: "3.3.8",
		},
		{
			name:    "unsupported runtime",
			runtime: "unsupported",
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var opts []gcp.ContextOption
			if len(tc.mocks) > 0 {
				eCmd, err := mockprocess.NewExecCmd(tc.mocks...)
				if err != nil {
					t.Fatalf("creating mock exec command: %v", err)
				}
				opts = append(opts, gcp.WithExecCmd(eCmd))
			}
			ctx := gcpbuildpack.NewContext(opts...)

			got, err := checkLocalRuntimeVersion(ctx, tc.runtime)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("checkLocalRuntimeVersion() got nil error, want error")
				}
				if tc.wantErrStr != "" && !strings.Contains(err.Error(), tc.wantErrStr) {
					t.Errorf("checkLocalRuntimeVersion() error = %v, want to contain %q", err, tc.wantErrStr)
				}
			} else {
				if err != nil {
					t.Fatalf("checkLocalRuntimeVersion() unexpected error: %v", err)
				}
				if got != tc.want {
					t.Errorf("checkLocalRuntimeVersion() = %q, want %q", got, tc.want)
				}
			}
		})
	}
}

func TestCleanVersion(t *testing.T) {
	testCases := []struct {
		input string
		want  string
	}{
		{"Python 3.10.12", "3.10.12"},
		{"v16.20.0", "16.20.0"},
		{" 3.10.12 \n", "3.10.12"},
		{"3.10.12", "3.10.12"},
		{"go version go1.24.5 linux/amd64", "1.24.5"},
		{"go version go1.25 linux/amd64", "1.25"},
		{"openjdk version \"25\" 2025-01-20", "25"},
		{"PHP 8.3.12 (cli) ...", "8.3.12"},
		{"ruby 3.3.8 (2025-04-09 revision b200bad6cd) [x86_64-linux-gnu]", "3.3.8"},
		{"", ""},
		{"6.0.402", "6.0.402"},
	}
	for _, tc := range testCases {
		got := cleanVersion(tc.input)
		if got != tc.want {
			t.Errorf("cleanVersion(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestInstallBundledRuntime(t *testing.T) {
	testCases := []struct {
		name        string
		platform    string
		runtime     InstallableRuntime
		version     string
		launch      bool
		layerHasBin bool
		wantBundled bool
		wantErr     bool
		wantBin     string
		wantCache   bool
	}{
		{name: "cloud_run_links", runtime: Nodejs, version: "24.22.1", wantBundled: true, wantBin: "link"},
		{name: "launch_layer_copies", runtime: Nodejs, version: "24.22.1", launch: true, wantBundled: true, wantBin: "dir", wantCache: true},
		{name: "link_failure_errors", runtime: Nodejs, version: "24.22.1", layerHasBin: true, wantErr: true, wantBin: "dir", wantCache: true},
		{name: "version_not_bundled", runtime: Nodejs, version: "24.21.0", wantBin: "missing", wantCache: true},
		{name: "path_traversal_downloads", runtime: Nodejs, version: "24.0.0-beta/../../python/3.14.10", wantBin: "missing", wantCache: true},
		{name: "python_not_supported", runtime: Python, version: "3.14.10", wantBin: "missing", wantCache: true},
		{name: "gcf_downloads", platform: env.TargetPlatformFunctions, runtime: Nodejs, version: "24.22.1", wantBin: "missing", wantCache: true},
		{name: "gae_downloads", platform: env.TargetPlatformAppEngine, runtime: Nodejs, version: "24.22.1", wantBin: "missing", wantCache: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(env.XGoogleTargetPlatform, tc.platform)
			setUpBundledRuntimes(t, "nodejs/24.22.1", "python/3.14.10")
			layer := &libcnb.Layer{
				Path:       t.TempDir(),
				LayerTypes: libcnb.LayerTypes{Build: true, Cache: true, Launch: tc.launch},
			}
			if tc.layerHasBin {
				if err := os.Mkdir(filepath.Join(layer.Path, "bin"), 0755); err != nil {
					t.Fatalf("creating layer bin: %v", err)
				}
			}

			bundled, err := installBundledRuntime(gcp.NewContext(), tc.runtime, tc.version, layer)
			if gotErr := err != nil; gotErr != tc.wantErr {
				t.Fatalf("installBundledRuntime(%q, %q) returned error %v, want error: %t", tc.runtime, tc.version, err, tc.wantErr)
			}
			if bundled != tc.wantBundled {
				t.Errorf("installBundledRuntime(%q, %q) = %t, want %t", tc.runtime, tc.version, bundled, tc.wantBundled)
			}
			if got := fileKind(filepath.Join(layer.Path, "bin")); got != tc.wantBin {
				t.Errorf("installBundledRuntime(%q, %q) left layer bin as %q, want %q", tc.runtime, tc.version, got, tc.wantBin)
			}
			if layer.Cache != tc.wantCache {
				t.Errorf("installBundledRuntime(%q, %q) set layer.Cache = %t, want %t", tc.runtime, tc.version, layer.Cache, tc.wantCache)
			}
		})
	}
}

// setUpBundledRuntimes points bundledRuntimesDir at a temp dir holding the given
// <runtime>/<version> folders, each with a bin directory.
func setUpBundledRuntimes(t *testing.T, runtimes ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, rt := range runtimes {
		if err := os.MkdirAll(filepath.Join(dir, rt, "bin"), 0755); err != nil {
			t.Fatalf("creating bundled runtime %q: %v", rt, err)
		}
	}
	orig := bundledRuntimesDir
	bundledRuntimesDir = dir
	t.Cleanup(func() { bundledRuntimesDir = orig })
}

// fileKind reports whether path is a "link", a "dir" or "missing".
func fileKind(path string) string {
	fi, err := os.Lstat(path)
	switch {
	case err != nil:
		return "missing"
	case fi.Mode()&os.ModeSymlink != 0:
		return "link"
	default:
		return "dir"
	}
}
