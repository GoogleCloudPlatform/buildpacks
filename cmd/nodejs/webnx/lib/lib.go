// Copyright 2026 Google LLC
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

// Package lib implements the nodejs/webnx buildpack.
package lib

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
	"github.com/buildpacks/libcnb/v2"
	"github.com/Masterminds/semver"
)

const (
	layerName  = "nx_env_vars"
	versionKey = "version"
)

var (
	minNxVersion = semver.MustParse("15.7.0")
)

type nxPackageJSON struct {
	Name string `json:"name"`
	Nx   struct {
		Name string `json:"name"`
	} `json:"nx"`
}

// DetectFn is the exported detect function for google.nodejs.webnx.
func DetectFn(ctx *gcpbuildpack.Context) (gcpbuildpack.DetectResult, error) {
	if !nodejs.WebFrameworksEnabled() {
		return gcpbuildpack.OptOut(nodejs.WebFrameworksDisabledReason), nil
	}
	// A build whose GOOGLE_BUILDABLE is unset or names the application root has
	// no monorepo target. An invalid GOOGLE_BUILDABLE still opts in so that
	// BuildFn can warn about it.
	if _, ok, err := nodejs.BuildableSubdir(ctx.ApplicationRoot()); err == nil && !ok { // if NO error
		return gcpbuildpack.OptOut(env.Buildable + " is not set or names the application root"), nil
	}
	nxJSONExists, err := ctx.FileExists(ctx.ApplicationRoot(), "nx.json")
	if err != nil {
		return nil, err
	}
	if !nxJSONExists {
		return gcpbuildpack.OptOutFileNotFound("nx.json"), nil
	}
	return gcpbuildpack.OptInFileFound("nx.json"), nil
}

// BuildFn is the exported build function for google.nodejs.webnx.
func BuildFn(ctx *gcpbuildpack.Context) error {
	_, err := runBuild(ctx)
	return err
}

func runBuild(ctx *gcpbuildpack.Context) (*libcnb.Layer, error) {
	if !nodejs.WebAdapterActive() {
		return nil, nil
	}
	appDir, ok, err := nodejs.BuildableSubdir(ctx.ApplicationRoot())
	if err != nil {
		ctx.Warnf("[webnx] %v; building from root.", err)
		return nil, nil
	}
	if !ok {
		return nil, nil
	}

	projectJSON, err := nodejs.ReadNxProjectJSONIfExists(appDir)
	if err != nil {
		ctx.Warnf("[webnx] Could not parse project.json in %s (%v); building from root.", appDir, err)
		return nil, nil
	}

	projectName, err := resolveProjectName(appDir, projectJSON)
	if err != nil {
		return nil, err
	}
	if projectName == "" {
		ctx.Warnf("[webnx] Could not determine Nx project name in %s (checked project.json and package.json); building from root.", appDir)
		return nil, nil
	}
	if !nodejs.ValidMonorepoTargetName(projectName) {
		ctx.Warnf("[webnx] Nx project name %q in %s cannot be passed to nx as a command-line argument; building from root.", projectName, appDir)
		return nil, nil
	}

	nxVersion, hasVersion := resolveNxVersion(ctx, appDir)
	if hasVersion {
		if parsedVersion, err := semver.NewVersion(nxVersion); err == nil && parsedVersion.LessThan(minNxVersion) { // if NO error
			ctx.Warnf("[webnx] nx version %s is older than minimum supported version %s; building from root.", nxVersion, minNxVersion.String())
			return nil, nil
		}
	}

	nxLayer, err := ctx.Layer(layerName, gcpbuildpack.BuildLayer)
	if err != nil {
		return nil, fmt.Errorf("creating %s layer: %w", layerName, err)
	}

	nxLayer.BuildEnvironment.Override(nodejs.EnvMonorepoProject, projectName)
	nxLayer.BuildEnvironment.Override(nodejs.EnvMonorepoCommand, "nx")
	nxLayer.BuildEnvironment.Override(nodejs.EnvMonorepoBuildArgs, "--project="+projectName)
	nxLayer.BuildEnvironment.Override("NX_NO_CLOUD", "true")
	nxLayer.BuildEnvironment.Override("NX_SKIP_REMOTE_CACHE", "true")

	buildermetadata.GlobalBuilderMetadata().SetValue(buildermetadata.MonorepoName, "nx")
	if hasVersion {
		ctx.SetMetadata(nxLayer, versionKey, nxVersion)
	}

	return nxLayer, nil
}

func resolveProjectName(appDir string, projectJSON *nodejs.NxProjectJSON) (string, error) {
	if projectJSON != nil {
		if name := strings.TrimSpace(projectJSON.Name); name != "" {
			return name, nil
		}
	}

	pkgJSON, err := readNxPackageJSONIfExists(appDir)
	if err != nil {
		return "", err
	}
	if pkgJSON != nil {
		if name := strings.TrimSpace(pkgJSON.Nx.Name); name != "" {
			return name, nil
		}
		if name := strings.TrimSpace(pkgJSON.Name); name != "" {
			return name, nil
		}
	}

	if projectJSON != nil {
		if base := strings.ToLower(strings.TrimSpace(filepath.Base(appDir))); base != "" && base != "." && base != "/" {
			return base, nil
		}
	}

	return "", nil
}

func readNxPackageJSONIfExists(dir string) (*nxPackageJSON, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, gcpbuildpack.InternalErrorf("reading package.json: %v", err)
	}
	var pkgJSON nxPackageJSON
	if err := json.Unmarshal(raw, &pkgJSON); err != nil {
		return nil, gcpbuildpack.UserErrorf("unmarshalling package.json: %v", err)
	}
	return &pkgJSON, nil
}

func resolveNxVersion(ctx *gcpbuildpack.Context, appDir string) (string, bool) {
	rootDir := ctx.ApplicationRoot()
	if version, ok := lockfilePackageVersion(ctx, rootDir, "nx"); ok {
		return version, true
	}
	if appDir != "" && appDir != rootDir {
		return lockfilePackageVersion(ctx, appDir, "nx")
	}
	return "", false
}

func lockfilePackageVersion(ctx *gcpbuildpack.Context, dir, pkg string) (string, bool) {
	nodeDeps, err := nodejs.ReadNodeDependencies(ctx, dir)
	if err != nil || nodeDeps == nil || nodeDeps.LockfilePath == "" {
		return "", false
	}
	version, err := nodejs.Version(nodeDeps, pkg)
	if err != nil || version == "" {
		return "", false
	}
	return version, true
}
