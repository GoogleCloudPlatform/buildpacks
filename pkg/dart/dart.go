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

// Package dart provides utility methods for building Dart applications.
package dart

import (
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"os"
	"path/filepath"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildererror"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/Masterminds/semver"
	"gopkg.in/yaml.v2"
)

var versionURL = "https://storage.googleapis.com/dart-archive/channels/stable/release/latest/VERSION"

// minDartSDKVersion is the oldest Dart SDK the buildpack supports. Dart 3.10
// made build hooks (native assets) stable and ships `dart build cli`.
var minDartSDKVersion = semver.MustParse("3.10.0")

// dartSDKTooOld reports whether v is older than minDartSDKVersion, comparing
// only major and minor versions.
func dartSDKTooOld(v *semver.Version) bool {
	return v.Major() < minDartSDKVersion.Major() || (v.Major() == minDartSDKVersion.Major() && v.Minor() < minDartSDKVersion.Minor())
}

// pinFix is appended to user errors about a GOOGLE_RUNTIME_VERSION pin.
var pinFix = fmt.Sprintf("set %s to %s or newer, or unset it to use the latest stable release", env.RuntimeVersion, minDartSDKVersion)

// checkPinnedDartSDKVersion returns a user error if version, taken from
// GOOGLE_RUNTIME_VERSION, can't be parsed or is older than minDartSDKVersion.
func checkPinnedDartSDKVersion(version string) error {
	v, err := semver.NewVersion(version)
	if err != nil {
		return gcp.UserErrorf("%s=%q is not a valid Dart SDK version: %v; %s", env.RuntimeVersion, version, err, pinFix)
	}
	if dartSDKTooOld(v) {
		return gcp.UserErrorf("%s=%s pins Dart SDK %s, which is older than the minimum supported version %s; %s", env.RuntimeVersion, version, version, minDartSDKVersion, pinFix)
	}
	return nil
}

// releaseInfo contains information about a Dart SDK release.
type releaseInfo struct {
	Date     string `json:"date"`
	Version  string `json:"version"`
	Revision string `json:"revision"`
}

// pubspec represents the contents of a pubspec.yaml.
type pubspec struct {
	Dependencies    map[string]any `yaml:"dependencies"`
	DevDependencies map[string]any `yaml:"dev_dependencies"`
}

// DetectSDKVersion detects which SDK version should be installed from the environment or fetches
// the latest stable available version.
func DetectSDKVersion() (string, error) {
	if envVersion := os.Getenv(env.RuntimeVersion); envVersion != "" {
		if err := checkPinnedDartSDKVersion(envVersion); err != nil {
			return "", err
		}
		return envVersion, nil
	}
	return fetchLatestSdkVersion()
}

func fetchLatestSdkVersion() (string, error) {
	retryClient := retryablehttp.NewClient()
	retryClient.RetryMax = 3

	resp, err := retryClient.StandardClient().Get(versionURL)
	if err != nil {
		return "", buildererror.InternalErrorf("fetching Dart SDK version from %q: %v", versionURL, err)
	}
	defer resp.Body.Close()

	bytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", buildererror.InternalErrorf("reading response: %v", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", buildererror.InternalErrorf("unexpected status code from %q: %d (%s)", versionURL, resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	var info releaseInfo
	if err := json.Unmarshal(bytes, &info); err != nil {
		return "", buildererror.InternalErrorf("unmarshalling response from %q: %v", versionURL, err)
	}
	return info.Version, nil
}

// HasBuildRunner returns true if the given Dart project contains a pubspec.yaml that declares a
// dependency on build_runner.
func HasBuildRunner(dir string) (bool, error) {
	f := filepath.Join(dir, "pubspec.yaml")
	rawpjs, err := ioutil.ReadFile(f)
	if os.IsNotExist(err) {
		// If there is no pubspec.yaml, there is no build_runner dependency.
		return false, nil
	}
	if err != nil {
		return false, gcp.InternalErrorf("reading pubspec.yaml: %v", err)
	}

	var ps pubspec
	if err := yaml.Unmarshal(rawpjs, &ps); err != nil {
		return false, gcp.UserErrorf("unmarshalling pubspec.yaml: %v", err)
	}

	if _, exists := ps.Dependencies["build_runner"]; exists {
		return true, nil
	}
	if _, exists := ps.DevDependencies["build_runner"]; exists {
		return true, nil
	}
	return false, nil
}
