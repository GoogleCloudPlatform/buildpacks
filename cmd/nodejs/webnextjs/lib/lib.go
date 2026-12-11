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

// Package lib implements the google.nodejs.webnextjs buildpack for Cloud Run.
package lib

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/ar"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/builderoutput"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/nodejs"
	"github.com/buildpacks/libcnb/v2"
	"github.com/Masterminds/semver"
)

const (
	adapterLayerName      = "web_nextjs_adapter"
	adapterPackageName    = "@google-cloud/adapter-nextjs"
	defaultAdapterVersion = "0.1.0"
	// supportedNextVersions is the Next.js range that the adapter supports,
	// >=16.3.5 <17.0.0. The "-0" upper bound makes the semver check accept 16.x
	// prereleases such as 16.5.0-canary.1, as the adapter's own version check
	// does. 16.3.5 and 17.0.0 prereleases stay outside the range.
	supportedNextVersions = ">=16.3.5 <17.0.0-0"
	// customVersion is recorded in build metadata in place of a Next.js or
	// adapter version that is not a bounded semver version, range, or dist-tag.
	customVersion = "custom"
	// maxRecordedVersionLen bounds the length of version specs recorded in build
	// metadata so an untrusted spec cannot bloat or drop BuilderOutput.
	maxRecordedVersionLen = 128
)

var (
	// supportedNextConfigFiles lists all Next.js config filenames checked
	// during detection.
	supportedNextConfigFiles = []string{
		"next.config.js",
		"next.config.mjs",
		"next.config.cjs",
		"next.config.ts",
		"next.config.mts",
	}
	semverTokenRegex = regexp.MustCompile(`(\d+)(?:\.(\d+|x|X|\*))?(?:\.(\d+|x|X|\*))?(?:-([0-9A-Za-z.-]+))?`)
	distTagRegex     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)
)

// DetectFn detects whether the application is a Next.js project eligible for
// Cloud Run framework-aware builds.
func DetectFn(ctx *gcp.Context) (gcp.DetectResult, error) {
	if !nodejs.WebFrameworksEnabled() {
		return gcp.OptOut(nodejs.WebFrameworksDisabledReason), nil
	}

	appDir, err := nodejs.BuildableAppDir(ctx.ApplicationRoot())
	if err != nil {
		return gcp.OptOut(err.Error()), nil
	}
	for _, cfg := range supportedNextConfigFiles {
		exists, err := ctx.FileExists(appDir, cfg)
		if err != nil {
			return nil, err
		}
		if exists {
			return gcp.OptInFileFound(cfg), nil
		}
	}

	appPJS, err := nodejs.ReadPackageJSONIfExists(appDir)
	if err != nil {
		return nil, err
	}
	if hasPackageDependency(appPJS, "next") {
		return gcp.OptIn("next dependency found in package.json"), nil
	}

	if appDir != ctx.ApplicationRoot() {
		nxExists, err := ctx.FileExists(ctx.ApplicationRoot(), "nx.json")
		if err != nil {
			return nil, err
		}
		if appPJS == nil || nxExists {
			rootPJS, err := nodejs.ReadPackageJSONIfExists(ctx.ApplicationRoot())
			if err != nil {
				return nil, err
			}
			if hasPackageDependency(rootPJS, "next") {
				return gcp.OptIn("next dependency found in root package.json"), nil
			}
		}
	}

	return gcp.OptOut("next.config.* and next dependency not found"), nil
}

// BuildFn validates stand-down conditions, installs
// @google-cloud/adapter-nextjs in a build-only layer, and configures
// build-time environment variables for Next.js adapter integration.
//
// Framework metadata is recorded before the stand-down checks so that a
// stood-down build is still identifiable as Next.js, while adapter metadata is
// recorded only when the adapter is active.
func BuildFn(ctx *gcp.Context) error {
	rootDir := ctx.ApplicationRoot()
	metadata := buildermetadata.GlobalBuilderMetadata()

	metadata.SetValue(buildermetadata.FrameworkName, "nextjs")

	// Remove any stale or accidentally committed /workspace/.cloudrun
	// directory before build.
	if err := ctx.RemoveAll(filepath.Join(rootDir, ".cloudrun")); err != nil {
		return err
	}

	appDir, err := nodejs.BuildableAppDir(rootDir)
	if err != nil {
		ctx.Warnf("[webnextjs] Standing down: %v; continuing with generic Node.js build.", err)
		return nil
	}

	// Stand-down 1: GOOGLE_FUNCTION_TARGET set.
	if strings.TrimSpace(os.Getenv(env.FunctionTarget)) != "" {
		ctx.Warnf("[webnextjs] Standing down: %s is set; deferring to Functions Framework buildpacks.", env.FunctionTarget)
		return nil
	}

	appPJS, err := nodejs.ReadPackageJSONIfExists(appDir)
	if err != nil {
		return err
	}
	var rootPJS *nodejs.PackageJSON
	if appDir != rootDir {
		rootPJS, err = nodejs.ReadPackageJSONIfExists(rootDir)
		if err != nil {
			return err
		}
	}
	nextVer, recordedNextVer := resolveNextVersion(ctx, appDir, rootDir, appPJS, rootPJS)
	if recordedNextVer != "" {
		metadata.SetValue(buildermetadata.FrameworkVersion, buildermetadata.MetadataValue(recordedNextVer))
	}

	// Stand-down 2: @apphosting/adapter-nextjs present in dependencies or
	// devDependencies.
	if hasPackageDependency(appPJS, "@apphosting/adapter-nextjs") || hasPackageDependency(rootPJS, "@apphosting/adapter-nextjs") {
		ctx.Warnf("[webnextjs] Standing down: @apphosting/adapter-nextjs is listed in package.json; skipping Cloud Run Next.js adapter to avoid conflicting adapter hooks.")
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
			StandDownReason: builderoutput.WebFrameworkStandDownLegacyAdapter,
		})
		return nil
	}

	// Stand-down 3: Next.js version outside >= 16.3.5 and < 17.0.0.
	if nextVer != "" {
		// A version that doesn't parse, such as a "canary" dist-tag, isn't a
		// stand-down: the adapter checks the installed Next.js version again
		// during `next build`.
		if supported, err := nodejs.VersionMatchesSemver(ctx, supportedNextVersions, nextVer); err == nil && !supported {
			ctx.Warnf("[webnextjs] Standing down: resolved Next.js version %q is outside the supported range (>=16.3.5 <17.0.0); continuing with generic Node.js build.", nextVer)
			ctx.MergeWebFramework(&builderoutput.WebFramework{
				Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
				StandDownReason: builderoutput.WebFrameworkStandDownUnsupportedVersion,
			})
			return nil
		}
	}

	// Stand-down 4: Custom server / entrypoint / Procfile check.
	standDownReason, err := nodejs.WebStandDownReason(ctx, appDir)
	if err != nil {
		return err
	}
	if standDownReason != "" {
		ctx.Warnf("[webnextjs] Standing down: %s; continuing with generic Node.js build.", standDownReason)
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
			StandDownReason: builderoutput.WebFrameworkStandDownCustomServer,
		})
		return nil
	}

	// Install @google-cloud/adapter-nextjs into a build-only layer (never a
	// launch or cache layer).
	adapterLayer, err := ctx.Layer(adapterLayerName, gcp.BuildLayer)
	if err != nil {
		return err
	}

	adapterSpec, recordedAdapterVersion := resolveAdapterSpec()
	if err := ar.GenerateNPMConfig(ctx); err != nil {
		ctx.Warnf("[webnextjs] Standing down: failed to generate Artifact Registry credentials (%v); continuing with generic Node.js build.", err)
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
			StandDownReason: builderoutput.WebFrameworkStandDownAdapterInstallFailed,
		})
		return nil
	}
	if err := copyProjectNPMRC(ctx, rootDir, adapterLayer.Path); err != nil {
		ctx.Warnf("[webnextjs] Standing down: failed to copy .npmrc into the adapter layer (%v); continuing with generic Node.js build.", err)
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
			StandDownReason: builderoutput.WebFrameworkStandDownAdapterInstallFailed,
		})
		return nil
	}
	if _, err := ctx.Exec([]string{"npm", "install", "--prefix", adapterLayer.Path, adapterSpec}, gcp.WithUserAttribution); err != nil {
		ctx.Warnf("[webnextjs] Standing down: failed to install %s (%v); continuing with generic Node.js build.", adapterSpec, err)
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			Outcome:         builderoutput.WebFrameworkOutcomeStoodDown,
			StandDownReason: builderoutput.WebFrameworkStandDownAdapterInstallFailed,
		})
		return nil
	}

	configureAdapterLayerEnv(adapterLayer, rootDir)

	metadata.SetValue(buildermetadata.AdapterName, adapterPackageName)
	metadata.SetValue(buildermetadata.AdapterVersion, buildermetadata.MetadataValue(recordedAdapterVersion))
	ctx.MergeWebFramework(&builderoutput.WebFramework{
		Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
	})

	return nil
}

// copyProjectNPMRC copies <rootDir>/.npmrc, if present, to <layerDir>/.npmrc.
// `npm install --prefix <layerDir>` reads the project config from
// <layerDir>/.npmrc rather than the app's, so without this copy the app's
// registry settings (for example an Artifact Registry repository or a
// corporate mirror) would not apply to the adapter install. Artifact Registry
// tokens stay in the user-level ~/.npmrc that ar.GenerateNPMConfig writes.
func copyProjectNPMRC(ctx *gcp.Context, rootDir, layerDir string) error {
	src := filepath.Join(rootDir, ".npmrc")
	exists, err := ctx.FileExists(src)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	data, err := ctx.ReadFile(src)
	if err != nil {
		return err
	}
	return ctx.WriteFile(filepath.Join(layerDir, ".npmrc"), data, 0644)
}

func configureAdapterLayerEnv(adapterLayer *libcnb.Layer, rootDir string) {
	if adapterLayer.BuildEnvironment == nil {
		adapterLayer.BuildEnvironment = make(libcnb.Environment)
	}
	adapterEntryPath := filepath.Join(adapterLayer.Path, "node_modules", "@google-cloud", "adapter-nextjs")
	adapterLayer.BuildEnvironment.Default("NEXT_ADAPTER_PATH", adapterEntryPath)
	adapterLayer.BuildEnvironment.Default("NEXT_PRIVATE_OUTPUT_TRACE_ROOT", rootDir)
	adapterLayer.BuildEnvironment.Default("NEXT_TELEMETRY_DISABLED", "1")
	adapterLayer.BuildEnvironment.Override(nodejs.EnvWebAdapterActive, "true")
}

func hasPackageDependency(pjs *nodejs.PackageJSON, pkg string) bool {
	return pjs != nil && (pjs.Dependencies[pkg] != "" || pjs.DevDependencies[pkg] != "")
}

func packageDependencySpec(pjs *nodejs.PackageJSON, pkg string) string {
	if pjs == nil {
		return ""
	}
	if v := strings.TrimSpace(pjs.Dependencies[pkg]); v != "" {
		return v
	}
	return strings.TrimSpace(pjs.DevDependencies[pkg])
}

// resolveNextVersion returns the Next.js version to check against
// supportedNextVersions and the version to record in build metadata. They
// differ when a spec does not pass the metadata allowlist (such as a local
// path, tarball, URL, or oversized string): the range check still reads a
// version out of the spec, as it always has, while recorded is customVersion.
func resolveNextVersion(ctx *gcp.Context, appDir, rootDir string, appPJS, rootPJS *nodejs.PackageJSON) (version, recorded string) {
	dirs := []string{appDir}
	if filepath.Clean(appDir) != filepath.Clean(rootDir) {
		dirs = append(dirs, rootDir)
		if ver, err := nodejs.WorkspaceLockfileVersion(rootDir, appDir, "next"); err == nil && ver != "" { // if NO error
			if _, err := semver.NewVersion(ver); err == nil { // if NO error
				return ver, recordedVersionSpec(ver)
			}
		}
	}

	// 1. Check npm/pnpm/yarn/bun lockfile via ReadNodeDependencies + nodejs.Version.
	for _, dir := range dirs {
		nodeDeps, err := nodejs.ReadNodeDependencies(ctx, dir)
		if err != nil || nodeDeps == nil || nodeDeps.LockfilePath == "" {
			continue
		}
		ver, err := nodejs.Version(nodeDeps, "next")
		if err != nil || ver == "" {
			continue
		}
		if _, err := semver.NewVersion(ver); err == nil { // if NO error
			return ver, recordedVersionSpec(ver)
		}
	}

	// 2. Fall back to the lowest version allowed by the package.json range.
	rawSpec := packageDependencySpec(appPJS, "next")
	if rawSpec == "" {
		rawSpec = packageDependencySpec(rootPJS, "next")
	}
	if rawSpec == "" {
		return "", ""
	}
	version = lowestVersionFromRange(rawSpec)
	if isSafeSemverSpec(rawSpec) {
		return version, recordedVersionSpec(version)
	}
	if isSafeDistTag(rawSpec) {
		return version, rawSpec
	}
	return version, customVersion
}

// lowestVersionFromRange extracts the lowest semver version from a
// package.json dependency range.
func lowestVersionFromRange(spec string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	// If it already parses directly as an exact version, return it.
	if v, err := semver.NewVersion(spec); err == nil && !strings.ContainsAny(spec, "^~><=|*xX ") { // if NO error
		return v.String()
	}

	var lowest *semver.Version
	for _, orBranch := range strings.Split(spec, "||") {
		orBranch = strings.TrimSpace(orBranch)
		if orBranch == "" {
			continue
		}
		// In a hyphen range "A - B", only consider the lower bound "A".
		if idx := strings.Index(orBranch, " - "); idx != -1 {
			orBranch = orBranch[:idx]
		}
		// Find tokens in this comparator set; ignore upper bounds starting with '<'.
		for _, token := range strings.Fields(orBranch) {
			if strings.HasPrefix(token, "<") {
				continue
			}
			m := semverTokenRegex.FindStringSubmatch(token)
			if m == nil {
				continue
			}
			major := m[1]
			minor := normalizeRangePart(m[2])
			patch := normalizeRangePart(m[3])
			candidateStr := major + "." + minor + "." + patch
			if m[4] != "" {
				candidateStr += "-" + m[4]
			}
			v, err := semver.NewVersion(candidateStr)
			if err != nil {
				continue
			}
			if lowest == nil || v.LessThan(lowest) {
				lowest = v
			}
			break
		}
	}
	if lowest != nil {
		return lowest.String()
	}
	return spec
}

func normalizeRangePart(part string) string {
	if part == "" || part == "x" || part == "X" || part == "*" {
		return "0"
	}
	return part
}

// resolveAdapterSpec returns the npm install spec of the adapter and the
// adapter version to record in build metadata.
func resolveAdapterSpec() (spec, version string) {
	raw := strings.TrimSpace(os.Getenv(nodejs.EnvNextJSAdapterVersion))
	if raw == "" {
		raw = defaultAdapterVersion
	}
	spec = adapterPackageName + "@" + raw
	if isLocalTarballOrFileSpec(raw) || strings.HasPrefix(raw, adapterPackageName+"@") {
		spec = raw
	}
	version = recordedVersionSpec(strings.TrimPrefix(raw, adapterPackageName+"@"))
	return spec, version
}

// recordedVersionSpec returns spec if it passes the metadata allowlist, or
// customVersion otherwise.
func recordedVersionSpec(spec string) string {
	if !isSafeRecordedVersionSpec(spec) {
		return customVersion
	}
	return spec
}

// isSafeRecordedVersionSpec reports whether spec is a non-empty, bounded
// semver version, semver range, or dist-tag that is safe to record in build
// metadata. All other specs (local paths, tarballs, URLs, empty strings,
// control characters, or oversized values) are replaced with customVersion.
func isSafeRecordedVersionSpec(spec string) bool {
	return isSafeSemverSpec(spec) || isSafeDistTag(spec)
}

func isSafeSemverSpec(spec string) bool {
	if !isBoundedPrintableASCII(spec) || hasTarballSuffix(spec) {
		return false
	}
	if _, err := semver.NewVersion(spec); err == nil { // if NO error
		return true
	}
	_, err := semver.NewConstraint(spec)
	return err == nil
}

func isSafeDistTag(spec string) bool {
	if !isBoundedPrintableASCII(spec) || hasTarballSuffix(spec) {
		return false
	}
	return distTagRegex.MatchString(spec)
}

func isBoundedPrintableASCII(s string) bool {
	if s == "" || len(s) > maxRecordedVersionLen || strings.TrimSpace(s) != s {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}

func isLocalTarballOrFileSpec(s string) bool {
	return strings.HasPrefix(s, "/") ||
		strings.HasPrefix(s, "./") ||
		strings.HasPrefix(s, "../") ||
		hasPrefixFold(s, "file:") ||
		hasTarballSuffix(s)
}

func hasTarballSuffix(s string) bool {
	return hasSuffixFold(s, ".tgz") ||
		hasSuffixFold(s, ".tar.gz") ||
		hasSuffixFold(s, ".tar")
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func hasSuffixFold(s, suffix string) bool {
	return len(s) >= len(suffix) && strings.EqualFold(s[len(s)-len(suffix):], suffix)
}
