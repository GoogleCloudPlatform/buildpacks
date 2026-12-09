// Copyright 2020 Google LLC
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

package nodejs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetrics"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/Masterminds/semver"
)

const (
	// PackageLock is the name of the npm lock file.
	PackageLock = "package-lock.json"
	// NPMShrinkwrap is the name of the npm shrinkwrap file.
	NPMShrinkwrap = "npm-shrinkwrap.json"
	// GoogleNodeRunScriptsEnv is the env var that can be used to configure a list of package.json
	// scripts that should be run during the build process.
	GoogleNodeRunScriptsEnv = "GOOGLE_NODE_RUN_SCRIPTS"
	// VendorNpmDeps for vendoring npm dependencies
	VendorNpmDeps = "GOOGLE_VENDOR_NPM_DEPENDENCIES"
	// AppHostingBuildEnv is the env var that contains the build command to run for Firebase backends.
	AppHostingBuildEnv = "APPHOSTING_BUILD"
	// NPMCacheCopierCapability is the capability key for the NPMCacheCopier.
	NPMCacheCopierCapability = "npm.CacheCopier"
)

var (
	// minPruneVersion is the first npm version that supports the prune command.
	minPruneVersion = semver.MustParse("5.7.0")
	// minNpmCIVersion is the first npm version that suports the ci command.
	minNpmCIVersion = semver.MustParse("6.14.0")
	// safeMonorepoCommandRegex restricts node_modules/.bin/ executable names
	// to a single path-safe, non-flag token.
	safeMonorepoCommandRegex = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// watchEntrypointFile returns the entrypoint file to be used with node --watch.
// The entrypoint file is determined in the following order of preference:
// 1. The value of the `main` field in package.json, if present.
// 2. `server.js`, if it exists.
// 3. `index.js`, as the final default if none of the above are found.
func watchEntrypointFile(ctx *gcp.Context, pjs *PackageJSON) (string, error) {
	if pjs != nil && pjs.Main != "" {
		return pjs.Main, nil
	}
	serverExists, err := ctx.FileExists(ctx.ApplicationRoot(), "server.js")
	if err != nil {
		return "", err
	}
	if serverExists {
		return "server.js", nil
	}
	return "index.js", nil
}

// DevSyncEntrypoint returns the entrypoint command for dev sync mode.
func DevSyncEntrypoint(ctx *gcp.Context, pjs *PackageJSON, packageManager string) ([]string, error) {
	if pjs != nil {
		if devScript, ok := pjs.Scripts["dev"]; ok && devScript != "" {
			ctx.Logf("Dev script found in package.json, using %q for dev sync.", packageManager+" run dev")
			return []string{packageManager, "run", "dev"}, nil
		}
	}

	// If no dev script, use node --watch.
	entryFile, err := watchEntrypointFile(ctx, pjs)
	if err != nil {
		return nil, err
	}
	ctx.Logf("No dev script found in package.json, using %q for dev sync.", "node --watch "+entryFile)
	return []string{"node", "--watch", entryFile}, nil
}

// RequestedNPMVersion returns any customer provided NPM version constraint configured in the
// "engines" section of the package.json file in the given application dir.
func RequestedNPMVersion(pjs *PackageJSON) (string, error) {
	if pjs == nil || pjs.Engines.NPM == "" {
		return "", nil
	}
	version, err := resolvePackageVersion("npm", pjs.Engines.NPM)
	if err != nil {
		gcp.InternalErrorf("fetching npm metadata: %v", err)
	}
	return version, nil
}

// EnsureLockfile returns the name of the lockfile, generating a package-lock.json if necessary.
// It records the lockfile the app committed, or none, in the LockFile builder metadata and the
// lockfile_present or lockfile_missing counter.
func EnsureLockfile(ctx *gcp.Context) (string, error) {
	npmShrinkwrapExists, err := ctx.FileExists(NPMShrinkwrap)
	if err != nil {
		return "", err
	}
	// npm prefers npm-shrinkwrap.json, see https://docs.npmjs.com/cli/shrinkwrap.
	if npmShrinkwrapExists {
		recordLockfileUsage(NPMShrinkwrap)
		return NPMShrinkwrap, nil
	}
	pkgLockExists, err := ctx.FileExists(PackageLock)
	if err != nil {
		return "", err
	}
	if pkgLockExists {
		recordLockfileUsage(PackageLock)
	} else {
		recordLockfileUsage("")
		ctx.Logf("Generating %s.", PackageLock)
		ctx.Warnf("*** Improve build performance by generating and committing %s.", PackageLock)
		if _, err := ctx.Exec([]string{"npm", "install", "--package-lock-only", "--quiet"}, gcp.WithUserAttribution); err != nil {
			return "", err
		}
	}
	return PackageLock, nil
}

// recordLockfileUsage records the lockfile the app committed, or an empty name if it has none.
func recordLockfileUsage(lockfile string) {
	buildermetadata.RecordLockFile(lockfile)
	counterID := buildermetrics.LockfileMissingCounterID
	if lockfile != "" {
		counterID = buildermetrics.LockfilePresentCounterID
	}
	buildermetrics.GlobalBuilderMetrics().GetCounter(counterID).Increment(1)
}

// NPMInstallCommand returns the correct install command based on the version of Node.js. By default
// we prefer "npm ci" because it handles transitive dependencies determinstically. See the NPM docs:
// https://docs.npmjs.com/cli/v6/commands/npm-ci
func NPMInstallCommand(ctx *gcp.Context) (string, error) {
	// b/236758688: For backwards compatibility on GAE & GCF Node.js 10 and older, always use `npm install`.
	if env.IsGAE() || env.IsGCF() {
		isOldNode, err := isPreNode11(ctx)
		if err != nil {
			return "", err
		}
		if isOldNode {
			return "install", nil
		}
	}
	npmVer, err := npmVersion(ctx)
	if err != nil {
		return "", err
	}
	version, err := semver.NewVersion(npmVer)
	if err != nil {
		return "", gcp.InternalErrorf("parsing npm version: %v", err)
	}
	// HACK: For backwards compatibility with old versions of npm always use `npm install`.
	if version.LessThan(minNpmCIVersion) {
		return "install", nil
	}
	if devSync, _ := env.IsDevSync(); devSync {
		return "install", nil
	}
	return "ci", nil
}

// npmVersion returns the version of NPM installed in the system.
var npmVersion = func(ctx *gcp.Context) (string, error) {
	result, err := ctx.Exec([]string{"npm", "--version"})
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(result.Stdout), nil
}

// SupportsNPMPrune returns true if the version of npm installed in the system supports the prune
// command.
func SupportsNPMPrune(ctx *gcp.Context) (bool, error) {
	npmVer, err := npmVersion(ctx)
	if err != nil {
		return false, err
	}
	version, err := semver.NewVersion(npmVer)
	if err != nil {
		return false, gcp.InternalErrorf("parsing npm version: %v", err)
	}
	return !version.LessThan(minPruneVersion), nil
}

// DetermineBuildCommands returns a list of "npm run" commands to be executed during the build
// and a bool representing whether this is a "custom build" (user-specified build scripts)
// or a system build step (default build behavior).
//
// Users can specify npm scripts with the following order of precedence:
// 1. "apphosting:build" script in package.json
// 2. APPHOSTING_BUILD env var
// 3. GOOGLE_NODE_RUN_SCRIPTS env var
// 4. "gcp-build" script in package.json
// 5. "build" script in package.json
func DetermineBuildCommands(pjs *PackageJSON, pkgTool string) (cmds []string, isCustomBuild bool) {
	if HasApphostingPackageBuild(pjs) {
		return []string{runCommand(pkgTool, "apphosting:build")}, true
	}
	appHostingBuildScript, appHostingBuildScriptPresent := os.LookupEnv(AppHostingBuildEnv)
	if appHostingBuildScriptPresent {
		return []string{appHostingBuildScript}, true
	}

	envScript, envScriptPresent := os.LookupEnv(GoogleNodeRunScriptsEnv)
	if envScriptPresent {
		buildermetrics.GlobalBuilderMetrics().GetCounter(buildermetrics.NpmGoogleNodeRunScriptsUsageCounterID).Increment(1)
		// Setting `GOOGLE_NODE_RUN_SCRIPTS=` preserves legacy behavior where "npm run build" was NOT
		// run, even though "build" was provided.
		if strings.TrimSpace(envScript) == "" {
			return []string{}, true
		}

		scripts := strings.Split(envScript, ",")
		for _, s := range scripts {
			cmds = append(cmds, runCommand(pkgTool, s))
		}

		return cmds, true
	}

	if HasGCPBuild(pjs) {
		buildermetrics.GlobalBuilderMetrics().GetCounter(buildermetrics.NpmGcpBuildUsageCounterID).Increment(1)
		if gcpBuild := pjs.Scripts[ScriptGCPBuild]; strings.TrimSpace(gcpBuild) == "" {
			return []string{}, true
		}
		return []string{runCommand(pkgTool, "gcp-build")}, true
	}

	if WebAdapterActive() {
		if cmds, ok := determineWebFrameworkBuildCommands(pkgTool); ok {
			return cmds, false
		}
	}

	return rootBuildCommands(pjs, pkgTool), false
}

func rootBuildCommands(pjs *PackageJSON, pkgTool string) []string {
	if !HasScript(pjs, ScriptBuild) {
		return []string{}
	}
	buildermetrics.GlobalBuilderMetrics().GetCounter(buildermetrics.NpmBuildUsageCounterID).Increment(1)
	if build := pjs.Scripts[ScriptBuild]; strings.TrimSpace(build) == "" {
		return []string{}
	}
	return []string{runCommand(pkgTool, ScriptBuild)}
}

// ResolveMonorepoBuildCommands verifies that a monorepo build command selected
// by DetermineBuildCommands (such as node_modules/.bin/turbo or
// node_modules/.bin/nx) is present in the application root after dependencies
// are installed. If the binary is missing, it logs a warning and falls back to
// the root package.json "build" script, or an empty slice if none is defined.
//
// Call this after dependency installation and before executing buildCmds. Yarn
// Plug'n'Play commands ("yarn turbo ...", "yarn nx ..."), custom builds, and
// non-monorepo commands are returned unchanged.
func ResolveMonorepoBuildCommands(ctx *gcp.Context, pjs *PackageJSON, pkgTool string, buildCmds []string) []string {
	if !WebAdapterActive() || len(buildCmds) != 1 {
		return buildCmds
	}
	if _, ok := os.LookupEnv(AppHostingBuildEnv); ok {
		return buildCmds
	}
	monorepoCmd := strings.TrimSpace(os.Getenv(EnvMonorepoCommand))
	if monorepoCmd == "" {
		return buildCmds
	}

	const binDirPrefix = "node_modules/.bin/"
	expectedBin := binDirPrefix + monorepoCmd
	matchesBinCmd := buildCmds[0] == expectedBin || strings.HasPrefix(buildCmds[0], expectedBin+" ")
	matchesYarnCmd := pkgTool == "yarn" && strings.HasPrefix(buildCmds[0], "yarn "+monorepoCmd+" run ")
	if !matchesBinCmd && !matchesYarnCmd {
		return buildCmds
	}

	if !isSafeMonorepoCommand(monorepoCmd) {
		return fallbackToRootBuild(ctx, pjs, pkgTool, fmt.Sprintf("Monorepo command %q is not a safe binary name", monorepoCmd))
	}
	if matchesYarnCmd {
		return buildCmds
	}

	rootDir := ctx.ApplicationRoot()
	if pkgTool == "yarn" && hasYarnPnP(rootDir) {
		return []string{"yarn " + strings.TrimPrefix(buildCmds[0], binDirPrefix)}
	}

	binPath := filepath.Join(rootDir, "node_modules", ".bin", monorepoCmd)
	if fileExistsOnDisk(binPath) {
		return buildCmds
	}

	return fallbackToRootBuild(ctx, pjs, pkgTool, fmt.Sprintf("Monorepo command %q was not found at %s after dependency installation", monorepoCmd, expectedBin))
}

func fallbackToRootBuild(ctx *gcp.Context, pjs *PackageJSON, pkgTool, reason string) []string {
	fallbackCmds := rootBuildCommands(pjs, pkgTool)
	if len(fallbackCmds) > 0 {
		ctx.Warnf("%s; falling back to root build script %q.", reason, fallbackCmds[0])
	} else {
		ctx.Warnf("%s and root package.json has no build script; skipping build.", reason)
	}
	return fallbackCmds
}

func isSafeMonorepoCommand(cmd string) bool {
	return filepath.IsLocal(cmd) && safeMonorepoCommandRegex.MatchString(cmd)
}

func determineWebFrameworkBuildCommands(pkgTool string) ([]string, bool) {
	if monorepoCmd := strings.TrimSpace(os.Getenv(EnvMonorepoCommand)); monorepoCmd != "" {
		return monorepoCommandBuild(monorepoCmd, pkgTool)
	}

	rootDir, err := os.Getwd()
	if err != nil {
		return nil, false
	}
	appDir, ok, err := BuildableSubdir(rootDir)
	if err != nil || !ok {
		return nil, false
	}
	relDir, err := filepath.Rel(rootDir, appDir)
	if err != nil {
		return nil, false
	}
	cleanDir := filepath.ToSlash(relDir)
	if cleanDir == "" || cleanDir == "." || strings.HasPrefix(cleanDir, "-") || strings.ContainsAny(cleanDir, " \t\r\n") {
		return nil, false
	}

	// If a monorepo orchestrator config exists at the root but MONOREPO_COMMAND
	// was not set (e.g. webturborepo/webnx stood down due to a missing project
	// name), fall back to root build.
	if fileExistsOnDisk(filepath.Join(rootDir, "turbo.json")) || fileExistsOnDisk(filepath.Join(rootDir, "turbo.jsonc")) || fileExistsOnDisk(filepath.Join(rootDir, "nx.json")) {
		return nil, false
	}

	appPkgJSON, err := ReadPackageJSONIfExists(appDir)
	if err != nil {
		// Ignoring the error is safe: this code only runs when WebAdapterActive()
		// is true, and webnextjs sets GOOGLE_WEB_ADAPTER_ACTIVE only after it has
		// parsed this same package.json and failed the build on any error. If the
		// file cannot be read here anyway, keep the root build that runs without
		// the adapter.
		return nil, false
	}
	if !HasScript(appPkgJSON, ScriptBuild) {
		return nil, false
	}

	switch pkgTool {
	case "npm":
		return []string{fmt.Sprintf("npm run build -w %s", cleanDir)}, true
	case "pnpm":
		return []string{fmt.Sprintf("pnpm --filter ./%s run build", cleanDir)}, true
	case "yarn":
		if appName := strings.TrimSpace(appPkgJSON.Name); appName != "" && ValidMonorepoTargetName(appName) {
			return []string{fmt.Sprintf("yarn workspace %s run build", appName)}, true
		}
		return []string{fmt.Sprintf("yarn --cwd %s run build", cleanDir)}, true
	case "bun":
		return []string{fmt.Sprintf("bun run --filter ./%s build", cleanDir)}, true
	default:
		return nil, false
	}
}

func monorepoCommandBuild(monorepoCmd, pkgTool string) ([]string, bool) {
	if !isSafeMonorepoCommand(monorepoCmd) {
		return nil, false
	}

	var args []string
	if rawArgs := strings.TrimSpace(os.Getenv(EnvMonorepoBuildArgs)); rawArgs != "" {
		for _, arg := range strings.Split(rawArgs, ",") {
			if trimmed := strings.TrimSpace(arg); trimmed != "" {
				args = append(args, trimmed)
			}
		}
	}
	project := strings.TrimSpace(os.Getenv(EnvMonorepoProject))

	binPrefix := "node_modules/.bin/"
	if pkgTool == "yarn" && hasYarnPnP("") {
		binPrefix = "yarn "
	}

	switch monorepoCmd {
	case "turbo":
		if len(args) == 0 && project != "" {
			args = []string{"--filter=" + project, "--env-mode=loose"}
		}
		cmd := binPrefix + "turbo run build"
		if len(args) > 0 {
			cmd += " " + strings.Join(args, " ")
		}
		return []string{cmd}, true
	case "nx":
		if project == "" {
			for _, arg := range args {
				if proj, ok := strings.CutPrefix(arg, "--project="); ok {
					project = proj
					break
				}
			}
		}
		if project != "" {
			return []string{fmt.Sprintf("%snx run %s:build", binPrefix, project)}, true
		}
		cmd := binPrefix + "nx run build"
		if len(args) > 0 {
			cmd += " " + strings.Join(args, " ")
		}
		return []string{cmd}, true
	default:
		cmd := binPrefix + monorepoCmd + " run build"
		if len(args) > 0 {
			cmd += " " + strings.Join(args, " ")
		}
		return []string{cmd}, true
	}
}

func hasYarnPnP(rootDir string) bool {
	return fileExistsOnDisk(filepath.Join(rootDir, ".pnp.cjs")) || fileExistsOnDisk(filepath.Join(rootDir, ".pnp.js"))
}

// fileExistsOnDisk reports whether path exists and is not a directory.
// DetermineBuildCommands has no gcp.Context, so its helpers can't use
// ctx.FileExists.
func fileExistsOnDisk(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// IsUsingVendoredDependencies returns true if the builder should be using the vendored dependencies.
func IsUsingVendoredDependencies() bool {
	val, _ := env.IsPresentAndTrue(VendorNpmDeps)
	return val
}

func runCommand(pkgTool, command string) string {
	return fmt.Sprintf("%s run %s", pkgTool, strings.TrimSpace(command))
}

// DefaultStartCommand returns the default command that should be used to configure the application
// web process if the user has not explicitly configured one. The algorithm follows the conventions
// of Nodejs package.json files: https://docs.npmjs.com/cli/v10/configuring-npm/package-json#main
// 1. if script.start is specified return `npm run start`
// 2. if the project contains server.js `npm run start`
// 3. if main is specified `node ${pjs.main}`
// 4. otherwise `node index.js“
func DefaultStartCommand(ctx *gcp.Context, pjs *PackageJSON) ([]string, error) {
	if pjs == nil {
		return []string{"node", "index.js"}, nil
	}
	if angularStart := ExtractAngularStartCommand(pjs); angularStart != "" {
		return strings.Fields(angularStart), nil
	}
	if _, ok := pjs.Scripts["start"]; ok {
		return []string{"npm", "run", "start"}, nil
	}
	if nuxt, err := NuxtStartCommand(ctx); err != nil || nuxt != nil {
		return nuxt, err
	}
	if svelteKit, err := SvelteKitStartCommand(ctx); err != nil || svelteKit != nil {
		return svelteKit, err
	}
	exists, err := ctx.FileExists(ctx.ApplicationRoot(), "server.js")
	if err != nil {
		return nil, err
	}
	if exists {
		return []string{"npm", "run", "start"}, nil
	}
	if pjs.Main != "" {
		return []string{"node", pjs.Main}, nil
	}
	return []string{"node", "index.js"}, nil
}

// npmCacheCopier defines the interface for copying node_modules to and from the cache layer.
type npmCacheCopier interface {
	Restore(ctx *gcp.Context, src, dst string) error
	Save(ctx *gcp.Context, src, dst string) error
}

// RestoreModules restores node_modules from the cache layer.
func RestoreModules(ctx *gcp.Context, src, dst string) error {
	c := resolveCacheCopier(ctx)
	return c.Restore(ctx, src, dst)
}

// SaveModules saves node_modules to the cache layer.
func SaveModules(ctx *gcp.Context, src, dst string) error {
	c := resolveCacheCopier(ctx)
	return c.Save(ctx, src, dst)
}

func resolveCacheCopier(ctx *gcp.Context) npmCacheCopier {
	if capability := ctx.Capability(NPMCacheCopierCapability); capability != nil {
		if c, ok := capability.(npmCacheCopier); ok {
			return c
		}
	}
	return defaultNPMCacheCopier{}
}

// defaultNPMCacheCopier is the default implementation that copies files.
type defaultNPMCacheCopier struct{}

// Restore copies files from the src path to the dst path.
func (d defaultNPMCacheCopier) Restore(ctx *gcp.Context, src, dst string) error {
	_, err := ctx.Exec([]string{"cp", "--archive", src, dst}, gcp.WithUserTimingAttribution)
	return err
}

// Save copies files from the src path to the dst path.
func (d defaultNPMCacheCopier) Save(ctx *gcp.Context, src, dst string) error {
	// Ensure node_modules exists even if no dependencies were installed.
	if err := ctx.MkdirAll(src, 0755); err != nil {
		return err
	}
	_, err := ctx.Exec([]string{"cp", "--archive", src, dst}, gcp.WithUserTimingAttribution)
	return err
}

// MakerNPMCacheCopier is the implementation for the maker tool that does nothing.
type MakerNPMCacheCopier struct{}

// Restore is a no-op.
func (m MakerNPMCacheCopier) Restore(ctx *gcp.Context, src, dst string) error {
	return nil
}

// Save is a no-op.
func (m MakerNPMCacheCopier) Save(ctx *gcp.Context, src, dst string) error {
	return nil
}
