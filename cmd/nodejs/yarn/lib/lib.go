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

// Implements nodejs/yarn buildpack.
// The npm buildpack installs dependencies using yarn and installs yarn itself if not present.
package lib

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/ar"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/cache"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/devmode"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/firebase/faherror"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
)

const (
	cacheTag  = "prod dependencies"
	yarnLayer = "yarn_engine"
)

type yarnModuleInstaller interface {
	InstallModules(ctx *gcp.Context, pjs *nodejs.PackageJSON) error
}

// DetectFn is the exported detect function.
func DetectFn(ctx *gcp.Context) (gcp.DetectResult, error) {
	pkgJSONExists, err := ctx.FileExists("package.json")
	if err != nil {
		return nil, err
	}
	if !pkgJSONExists {
		return gcp.OptOutFileNotFound("package.json"), nil
	}

	yarnLockExists, err := ctx.FileExists(nodejs.YarnLock)
	if err != nil {
		return nil, err
	}
	if yarnLockExists {
		return gcp.OptIn("found yarn.lock and package.json"), nil
	}
	if nodejs.IsPackageManagerConfigured("yarn") {
		return gcp.OptIn("package.json found and GOOGLE_PACKAGE_MANAGER=yarn"), nil
	}

	return gcp.OptOut("yarn.lock not found and GOOGLE_PACKAGE_MANAGER is not set to yarn"), nil
}

// BuildFn is the exported build function.
func BuildFn(ctx *gcp.Context) error {
	buildermetadata.GlobalBuilderMetadata().SetValue(buildermetadata.PackageManager, buildermetadata.MetadataValue("yarn"))
	pjs, err := nodejs.ReadPackageJSONIfExists(ctx.ApplicationRoot())
	if err != nil {
		return err
	}
	nodejs.RecordNextJSFrameworkMetadata(ctx, pjs)

	if err := installYarn(ctx, pjs); err != nil {
		return fmt.Errorf("installing Yarn: %w", err)
	}

	if yarn2, err := nodejs.IsYarn2(ctx.ApplicationRoot()); err != nil {
		return err
	} else if yarn2 {
		if err := yarn2InstallModules(ctx, pjs); err != nil {
			return err
		}
	} else {
		if err := yarn1InstallModules(ctx, pjs); err != nil {
			return err
		}
	}

	el, err := ctx.Layer("env", gcp.BuildLayer, gcp.LaunchLayer)
	if err != nil {
		return fmt.Errorf("creating layer: %w", err)
	}
	el.SharedEnvironment.Prepend("PATH", string(os.PathListSeparator), filepath.Join(ctx.ApplicationRoot(), "node_modules", ".bin"))
	el.SharedEnvironment.Default("NODE_ENV", nodejs.NodeEnv())

	// Check for React2Shell vulnerability in the lockfile.
	nodeDeps, err := nodejs.ReadNodeDependencies(ctx, ctx.ApplicationRoot())
	if err != nil {
		ctx.Warnf("Failed to read node dependencies: %v", err)
	} else {
		if err := nodejs.CheckVulnerabilities(ctx, nodeDeps); err != nil {
			return err
		}
	}

	// Configure the entrypoint for production.
	cmd, err := nodejs.Entrypoint(ctx, "yarn")
	if err != nil {
		return err
	}

	devSync, err := env.IsDevSync()
	if err != nil {
		ctx.Warnf("Unable to determine dev sync status: %v", err)
	} else if devSync {
		cmd, err = nodejs.DevSyncEntrypoint(ctx, pjs, "yarn")
		if err != nil {
			return gcp.InternalErrorf("getting dev sync entrypoint: %w", err)
		}
		ctx.AddWebProcess(cmd)
		return nil
	}

	if !devmode.Enabled(ctx) {
		ctx.AddWebProcess(cmd)
		return nil
	}

	// Configure the entrypoint and metadata for dev mode.
	if err := devmode.AddFileWatcherProcess(ctx, devmode.Config{
		RunCmd: cmd,
		Ext:    devmode.NodeWatchedExtensions,
	}); err != nil {
		return fmt.Errorf("adding devmode file watcher: %w", err)
	}

	return nil
}

func yarn1InstallModules(ctx *gcp.Context, pjs *nodejs.PackageJSON) error {
	if ctx.IsDisabled(nodejs.Yarn1ModuleInstallerCapability) {
		ctx.Logf("Yarn1ModuleInstaller capability is disabled. Skipping module installation.")
		return nil
	}

	if cap := ctx.Capability(nodejs.Yarn1ModuleInstallerCapability); cap != nil {
		return cap.(yarnModuleInstaller).InstallModules(ctx, pjs)
	}

	yarnLockExists, err := ctx.FileExists(nodejs.YarnLock)
	if err != nil {
		return err
	}

	freezeLockfile, err := nodejs.UseFrozenLockfile(ctx)
	if err != nil {
		return err
	}

	if nodejs.WebAdapterActive() {
		return yarn1InstallModulesWebAdapter(ctx, yarnLockExists, freezeLockfile)
	}

	ml, err := ctx.Layer("yarn_modules", gcp.BuildLayer, gcp.CacheLayer, gcp.LaunchLayer)
	if err != nil {
		return fmt.Errorf("creating layer: %w", err)
	}

	if err := ar.GenerateNPMConfig(ctx); err != nil {
		return fmt.Errorf("generating Artifact Registry credentials: %w", err)
	}

	if yarnLockExists {
		_, err = nodejs.CheckOrClearCache(ctx, ml, cache.WithFiles("package.json", nodejs.YarnLock))
		if err != nil {
			return fmt.Errorf("checking cache: %w", err)
		}
	}

	// Use Yarn's --modules-folder flag to install directly into the layer and then symlink them into
	// the app dir.
	layerModules := filepath.Join(ml.Path, "node_modules")
	appModules := filepath.Join(ctx.ApplicationRoot(), "node_modules")
	if err := ctx.MkdirAll(layerModules, 0755); err != nil {
		return err
	}
	if err := ctx.RemoveAll(appModules); err != nil {
		return err
	}
	if err := ctx.Symlink(layerModules, appModules); err != nil {
		return err
	}
	locationFlag := fmt.Sprintf("--modules-folder=%s", layerModules)

	runtimeconfigJSONExists, err := ctx.FileExists(".runtimeconfig.json")
	if err != nil {
		return err
	}
	// This is a hack to fix a bug in an old version of Firebase that loaded a config using a path
	// relative to node_modules: https://github.com/firebase/firebase-functions/issues/630.
	if runtimeconfigJSONExists {
		layerConfig := filepath.Join(ml.Path, ".runtimeconfig.json")
		if err := ctx.RemoveAll(layerConfig); err != nil {
			return err
		}
		if err := ctx.Symlink(filepath.Join(ctx.ApplicationRoot(), ".runtimeconfig.json"), layerConfig); err != nil {
			return err
		}
	}

	// Always run yarn install to execute customer's lifecycle hooks.
	cmd := []string{"yarn", "install", "--non-interactive", "--prefer-offline", locationFlag}

	// HACK: For backwards compatibility on App Engine Node.js 10 and older, skip using `--frozen-lockfile`.
	if freezeLockfile && yarnLockExists {
		cmd = append(cmd, "--frozen-lockfile")
	}
	gcpBuild := nodejs.HasGCPBuild(pjs)
	appHostingBuildEnv, appHostingBuildEnvPresent := os.LookupEnv(nodejs.AppHostingBuildEnv)
	if gcpBuild || appHostingBuildEnvPresent {
		// Setting --production=false causes the devDependencies to be installed regardless of the
		// NODE_ENV value. The allows the customer's lifecycle hooks to access to them. We purge the
		// devDependencies from the final app.
		cmd = append(cmd, "--production=false")
	}

	// Add the layer's node_modules/.bin to the path so it is available in postinstall scripts.
	nodeBin := filepath.Join(layerModules, ".bin")
	if _, err := ctx.Exec(cmd, gcp.WithUserAttribution, gcp.WithEnv(fmt.Sprintf("PATH=%s:%s", os.Getenv("PATH"), nodeBin))); err != nil {
		return err
	}
	pjs, err = nodejs.OverrideAppHostingBuildScript(ctx, nodejs.ApphostingPreprocessedPathForPack)
	if err != nil {
		return err
	}
	appHostingBuildScriptPresent := nodejs.HasApphostingPackageBuild(pjs)
	if gcpBuild || appHostingBuildEnvPresent || appHostingBuildScriptPresent {
		if appHostingBuildScriptPresent {
			if _, err := ctx.Exec([]string{"yarn", "run", "apphosting:build"}, gcp.WithUserAttribution); err != nil {
				return gcp.UserErrorf("%w", faherror.FailedFrameworkBuildError(pjs.Scripts[nodejs.ScriptApphostingBuild], err))
			}
		} else if appHostingBuildEnvPresent {
			if _, err := ctx.Exec(strings.Split(appHostingBuildEnv, " "), gcp.WithUserAttribution); err != nil {
				return gcp.UserErrorf("%w", faherror.FailedFrameworkBuildError(appHostingBuildEnv, err))
			}
		} else {
			if _, err := ctx.Exec([]string{"yarn", "run", "gcp-build"}, gcp.WithUserAttribution); err != nil {
				return err
			}
		}

		// If there was a gcp-build script we installed all the devDependencies above. We should try to
		// prune them from the final app image.
		if shouldPruneYarn1(ctx) {
			// For Yarn1, setting `--production=true` causes all `devDependencies` to be deleted.
			ctx.Logf("Pruning devDependencies")
			cmd := []string{"yarn", "install", "--ignore-scripts", "--prefer-offline", "--production=true", locationFlag}
			if freezeLockfile {
				cmd = append(cmd, "--frozen-lockfile")
			}
			if _, err := ctx.Exec(cmd, gcp.WithUserAttribution); err != nil {
				return err
			}
		}
	}

	return nil
}

func yarn1InstallModulesWebAdapter(ctx *gcp.Context, yarnLockExists, freezeLockfile bool) error {
	if err := ar.GenerateNPMConfig(ctx); err != nil {
		return fmt.Errorf("generating Artifact Registry credentials: %w", err)
	}

	// Install directly into /workspace/node_modules instead of a yarn_modules
	// launch layer so webbundle can prune /workspace cleanly without leaving a
	// duplicate launch layer.
	appModules := filepath.Join(ctx.ApplicationRoot(), "node_modules")
	if err := ctx.RemoveAll(appModules); err != nil {
		return err
	}
	if err := ctx.MkdirAll(appModules, 0755); err != nil {
		return err
	}
	locationFlag := fmt.Sprintf("--modules-folder=%s", appModules)

	pkgJSON, err := nodejs.OverrideAppHostingBuildScript(ctx, nodejs.ApphostingPreprocessedPathForPack)
	if err != nil {
		return err
	}
	buildCmds, isCustomBuild := nodejs.DetermineBuildCommands(pkgJSON, "yarn")

	cmd := []string{"yarn", "install", "--non-interactive", "--prefer-offline", locationFlag}
	if freezeLockfile && yarnLockExists {
		cmd = append(cmd, "--frozen-lockfile")
	}
	if len(buildCmds) > 0 {
		cmd = append(cmd, "--production=false")
	}

	nodeBin := filepath.Join(appModules, ".bin")
	pathEnv := gcp.WithEnv(fmt.Sprintf("PATH=%s:%s", os.Getenv("PATH"), nodeBin))
	if _, err := ctx.Exec(cmd, gcp.WithUserAttribution, pathEnv); err != nil {
		return err
	}
	if len(buildCmds) == 0 {
		return nil
	}
	buildCmds = nodejs.ResolveMonorepoBuildCommands(ctx, pkgJSON, "yarn", buildCmds)
	if err := runBuildCommands(ctx, buildCmds, isCustomBuild, pathEnv); err != nil {
		return err
	}

	if shouldPruneYarn1(ctx) {
		ctx.Logf("Pruning devDependencies")
		pruneCmd := []string{"yarn", "install", "--ignore-scripts", "--prefer-offline", "--production=true", locationFlag}
		if freezeLockfile && yarnLockExists {
			pruneCmd = append(pruneCmd, "--frozen-lockfile")
		}
		if _, err := ctx.Exec(pruneCmd, gcp.WithUserAttribution); err != nil {
			return err
		}
	}

	return nil
}

func runBuildCommands(ctx *gcp.Context, buildCmds []string, isCustomBuild bool, pathEnv gcp.ExecOption) error {
	for _, buildCmd := range buildCmds {
		if _, err := ctx.Exec(strings.Split(buildCmd, " "), gcp.WithUserAttribution, pathEnv); err != nil {
			if !isCustomBuild {
				return fmt.Errorf(`%w
NOTE: Running the default build script can be skipped by passing the empty environment variable "%s=" to the build`, err, nodejs.GoogleNodeRunScriptsEnv)
			}
			return err
		}
	}
	return nil
}

func shouldPruneYarn1(ctx *gcp.Context) bool {
	nodeEnv := nodejs.NodeEnv()
	if nodeEnv != nodejs.EnvProduction {
		ctx.Logf("Retaining devDependencies because NODE_ENV=%q.", nodeEnv)
		return false
	}
	if nodejs.SkipPruningDevSync(ctx) {
		return false
	}
	if env.IsFAH() {
		// We don't prune if the user is using App Hosting since App Hosting builds don't
		// rely on the node_modules folder at this point.
		return false
	}
	return true
}

func yarn2InstallModules(ctx *gcp.Context, pjs *nodejs.PackageJSON) error {
	if err := ar.GenerateYarnConfig(ctx); err != nil {
		return fmt.Errorf("generating Artifact Registry credentials: %w", err)
	}

	cmd := []string{"yarn", "install"}
	devSync, _ := env.IsDevSync()
	if !devSync {
		cmd = append(cmd, "--immutable")
	}
	yarnCacheExists, err := ctx.FileExists(ctx.ApplicationRoot(), ".yarn", "cache")
	if err != nil {
		return err
	}
	// In Plug'n'Play mode (https://yarnpkg.com/features/pnp) all dependencies must be included in
	// the Yarn cache. The --immutable-cache option will abort the install with an error if anything
	// is missing or out of date.
	if yarnCacheExists && !devSync {
		cmd = append(cmd, "--immutable-cache")
	}
	if _, err := ctx.Exec(cmd, gcp.WithUserAttribution); err != nil {
		return err
	}

	if nodejs.WebAdapterActive() {
		pjs, err = nodejs.OverrideAppHostingBuildScript(ctx, nodejs.ApphostingPreprocessedPathForPack)
		if err != nil {
			return err
		}
		buildCmds, isCustomBuild := nodejs.DetermineBuildCommands(pjs, "yarn")
		buildCmds = nodejs.ResolveMonorepoBuildCommands(ctx, pjs, "yarn", buildCmds)
		nodeBin := filepath.Join(ctx.ApplicationRoot(), "node_modules", ".bin")
		pathEnv := gcp.WithEnv(fmt.Sprintf("PATH=%s:%s", os.Getenv("PATH"), nodeBin))
		if err := runBuildCommands(ctx, buildCmds, isCustomBuild, pathEnv); err != nil {
			return err
		}
	} else {
		if gcpBuild := nodejs.HasGCPBuild(pjs); gcpBuild {
			if _, err := ctx.Exec([]string{"yarn", "run", "gcp-build"}, gcp.WithUserAttribution); err != nil {
				return err
			}
		}
		if appHostingBuildScript, ok := os.LookupEnv(nodejs.AppHostingBuildEnv); ok {
			if _, err := ctx.Exec(strings.Split(appHostingBuildScript, " "), gcp.WithUserAttribution); err != nil {
				return err
			}
		}
	}

	if shouldPruneYarn2(ctx, pjs) {
		// For Yarn2, dependency pruning is via the workspaces plugin.
		ctx.Logf("Pruning devDependencies")
		if _, err := ctx.Exec([]string{"yarn", "workspaces", "focus", "--all", "--production"}, gcp.WithUserAttribution); err != nil {
			return err
		}
	}
	return nil
}

func shouldPruneYarn2(ctx *gcp.Context, pjs *nodejs.PackageJSON) bool {
	if !nodejs.HasDevDependencies(pjs) {
		return false
	}
	nodeEnv := nodejs.NodeEnv()
	if nodeEnv != nodejs.EnvProduction {
		ctx.Logf("Retaining devDependencies because NODE_ENV=%q.", nodeEnv)
		return false
	}
	if nodejs.SkipPruningDevSync(ctx) {
		return false
	}
	hasWorkPlugin, err := nodejs.HasYarnWorkspacePlugin(ctx)
	if err != nil {
		ctx.Warnf("Unable to determine if Yarn workspace-tools plugin is installed, skipping devDependencies pruning: %v", err)
		return false
	}
	if !hasWorkPlugin {
		ctx.Warnf("Keeping devDependencies because the Yarn workspace-tools plugin is not installed. You can add it to your project by running 'yarn plugin import workspace-tools'")
		return false
	}
	return true
}

func installYarn(ctx *gcp.Context, pjs *nodejs.PackageJSON) error {
	yrl, err := ctx.Layer(yarnLayer, gcp.BuildLayer, gcp.CacheLayer, gcp.LaunchLayer)
	if err != nil {
		return fmt.Errorf("creating %v layer: %w", yarnLayer, err)
	}
	return nodejs.InstallYarnLayer(ctx, yrl, pjs)
}
