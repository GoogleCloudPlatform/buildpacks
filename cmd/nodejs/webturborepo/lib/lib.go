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

// Package lib implements the nodejs/webturborepo buildpack.
package lib

import (
	"fmt"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
	"github.com/buildpacks/libcnb/v2"
	"github.com/Masterminds/semver"
)

const (
	layerName  = "turbo_env_vars"
	versionKey = "version"
)

var (
	minTurboVersion = semver.MustParse("1.10.12")
)

// DetectFn is the exported detect function for google.nodejs.webturborepo.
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

	nxExists, err := ctx.FileExists(ctx.ApplicationRoot(), "nx.json")
	if err != nil {
		return nil, err
	}
	if nxExists {
		return gcpbuildpack.OptOut("nx.json found; deferring to google.nodejs.webnx"), nil
	}

	for _, configFile := range []string{"turbo.json", "turbo.jsonc"} {
		exists, err := ctx.FileExists(ctx.ApplicationRoot(), configFile)
		if err != nil {
			return nil, err
		}
		if exists {
			return gcpbuildpack.OptInFileFound(configFile), nil
		}
	}
	return gcpbuildpack.OptOutFileNotFound("turbo.json"), nil
}

// BuildFn is the exported build function for google.nodejs.webturborepo.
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
		ctx.Warnf("[webturborepo] %v; building from root without --filter.", err)
		return nil, nil
	}
	if !ok {
		return nil, nil
	}
	appPackageJSON, err := nodejs.ReadPackageJSONIfExists(appDir)
	if err != nil {
		return nil, err
	}

	if appPackageJSON == nil || strings.TrimSpace(appPackageJSON.Name) == "" {
		ctx.Warnf("[webturborepo] package.json at %s is missing a 'name' field; building from root without --filter.", appDir)
		return nil, nil
	}
	appName := strings.TrimSpace(appPackageJSON.Name)
	if !nodejs.ValidMonorepoTargetName(appName) {
		ctx.Warnf("[webturborepo] package.json name %q at %s cannot be passed to turbo as a --filter argument; building from root without --filter.", appName, appDir)
		return nil, nil
	}

	turboVersion, hasVersion := resolveTurboVersion(ctx, appDir)
	if hasVersion {
		if parsedVersion, err := semver.NewVersion(turboVersion); err == nil && parsedVersion.LessThan(minTurboVersion) { // if NO error
			ctx.Warnf("[webturborepo] turbo version %s is older than minimum supported version %s; building from root without --filter.", turboVersion, minTurboVersion.String())
			return nil, nil
		}
	}

	turboLayer, err := ctx.Layer(layerName, gcpbuildpack.BuildLayer)
	if err != nil {
		return nil, fmt.Errorf("creating %s layer: %w", layerName, err)
	}

	buildArgs := strings.Join([]string{"--filter=" + appName, "--env-mode=loose"}, ",")
	turboLayer.BuildEnvironment.Override(nodejs.EnvMonorepoProject, appName)
	turboLayer.BuildEnvironment.Override(nodejs.EnvMonorepoCommand, "turbo")
	turboLayer.BuildEnvironment.Override(nodejs.EnvMonorepoBuildArgs, buildArgs)

	buildermetadata.GlobalBuilderMetadata().SetValue(buildermetadata.MonorepoName, "turbo")
	if hasVersion {
		ctx.SetMetadata(turboLayer, versionKey, turboVersion)
	}

	return turboLayer, nil
}

func resolveTurboVersion(ctx *gcpbuildpack.Context, appDir string) (string, bool) {
	rootDir := ctx.ApplicationRoot()
	if version, ok := lockfilePackageVersion(ctx, rootDir, "turbo"); ok {
		return version, true
	}
	if appDir != "" && appDir != rootDir {
		return lockfilePackageVersion(ctx, appDir, "turbo")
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
