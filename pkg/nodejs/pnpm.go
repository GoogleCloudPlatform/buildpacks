package nodejs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/fetch"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/runtime"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/tooling"
	"github.com/buildpacks/libcnb/v2"
	"github.com/Masterminds/semver"
	"gopkg.in/yaml.v2"
)

const (
	// PNPMInstallerCapability is the capability key for the PNPMInstaller.
	PNPMInstallerCapability = "nodejs.PnpmInstaller"
	// PNPMWorkspace is the name of the pnpm workspace manifest file.
	PNPMWorkspace = "pnpm-workspace.yaml"
)

// PNPMInstaller is an interface for installing pnpm.
type PNPMInstaller interface {
	InstallPNPM(ctx *gcp.Context, pnpmLayer *libcnb.Layer, pjs *PackageJSON) error
}

var (
	// PNPMLock is the name of the pnpm lock file.
	PNPMLock = "pnpm-lock.yaml"
	// pnpmDownloadURL is the template used to generate a pnpm download URL.
	pnpmDownloadURL = "https://github.com/pnpm/pnpm/releases/download/v%s/pnpm-linux-x64"
	// pnpmVersionKey is the metadata key used to store the pnpm version in the pnpm layer.
	pnpmVersionKey = "version"
	// pnpmTarballConstraint is the semver constraint for pnpm versions distributed as tarballs (>= 11.0.0).
	pnpmTarballConstraint *semver.Constraints
	// pnpmV11Constraint is the semver constraint for pnpm v11 (>= 11.0.0, < 12.0.0).
	pnpmV11Constraint *semver.Constraints
)

func init() {
	var err error
	pnpmTarballConstraint, err = semver.NewConstraint(">= 11.0.0")
	if err != nil {
		panic(fmt.Sprintf("parsing hardcoded pnpm tarball constraint: %v", err))
	}
	pnpmV11Constraint, err = semver.NewConstraint(">= 11.0.0, < 12.0.0")
	if err != nil {
		panic(fmt.Sprintf("parsing hardcoded pnpm v11 constraint: %v", err))
	}
}

// InstallPNPM installs pnpm in the given layer if it is not already cached.
func InstallPNPM(ctx *gcp.Context, pnpmLayer *libcnb.Layer, pjs *PackageJSON) error {
	if ctx.IsDisabled(PNPMInstallerCapability) {
		ctx.Logf("PNPMInstaller capability is disabled. Skipping installation.")
		return nil
	}

	if cap := ctx.Capability(PNPMInstallerCapability); cap != nil {
		i, ok := cap.(PNPMInstaller)
		if !ok {
			return gcp.InternalErrorf("capability %q must implement PNPMInstaller", PNPMInstallerCapability)
		}
		return i.InstallPNPM(ctx, pnpmLayer, pjs)
	}

	layerName := pnpmLayer.Name
	installDir := filepath.Join(pnpmLayer.Path, "bin")
	stackID := runtime.OSForStack(ctx)
	version, err := detectPNPMVersion(ctx, pjs, stackID)
	if err != nil {
		return err
	}
	// Check the metadata in the cache layer to determine if we need to proceed.
	metaVersion := ctx.GetMetadata(pnpmLayer, pnpmVersionKey)
	if version == metaVersion {
		ctx.CacheHit(layerName)
		ctx.Logf("pnpm cache hit: %q, %q, skipping installation.", version, metaVersion)
	} else {
		ctx.CacheMiss(layerName)
		if err := ctx.ClearLayer(pnpmLayer); err != nil {
			return fmt.Errorf("clearing layer %q: %w", layerName, err)
		}
		// Download and install pnpm in layer.
		ctx.Logf("Installing pnpm v%s", version)
		if err := downloadPNPM(ctx, installDir, version); err != nil {
			return gcp.InternalErrorf("downloading pnpm: %w", err)
		}
		fp := filepath.Join(installDir, "pnpm")
		if err := os.Chmod(fp, 0777); err != nil {
			return gcp.InternalErrorf("chmoding %s: %w", fp, err)
		}
	}

	// Store layer flags and metadata.
	ctx.SetMetadata(pnpmLayer, pnpmVersionKey, version)
	// We need to update the path here to ensure the version we just installed take precedence over
	// anything pre-installed in the base image.
	if err := ctx.Setenv("PATH", installDir+":"+os.Getenv("PATH")); err != nil {
		return err
	}
	return nil
}

// downloadPNPM downloads a given version of pnpm into the provided directory.
func downloadPNPM(ctx *gcp.Context, dir, version string) error {
	if err := ctx.MkdirAll(dir, 0755); err != nil {
		return err
	}
	fp := filepath.Join(dir, "pnpm")
	url := fmt.Sprintf(pnpmDownloadURL, version)

	v, err := semver.NewVersion(version)
	if err != nil {
		return gcp.InternalErrorf("parsing pnpm version %q: %w", version, err)
	}

	// Starting from v11, pnpm is distributed as a .tar.gz archive containing the executable,
	// rather than a naked binary. We check the version to determine the appropriate download format.
	if pnpmTarballConstraint.Check(v) {
		ctx.Logf("pnpm v%s detected (>= 11.0.0), downloading tarball.", version)
		tarURL := url + ".tar.gz"
		// pnpm v11+ tarballs are flat and contain the "pnpm" executable at the root.
		// Thus, we set stripComponents to 0.
		if err := fetch.Tarball(tarURL, dir, 0); err != nil {
			return gcp.InternalErrorf("downloading pnpm tarball: %w", err)
		}

		// The extracted file is expected to be named "pnpm" directly in the tarball,
		// so it will be extracted to `dir/pnpm` (which is `fp`).
		if _, statErr := os.Stat(fp); os.IsNotExist(statErr) {
			return gcp.InternalErrorf("expected extracted file %s not found after tarball extraction", fp)
		}

		// In pnpm v11, the native compiled binary had a runtime dynamic linker (libatomic)
		// dependency on minimal run images. Replace it with a pure JS shell wrapper targeting
		// dist/pnpm.mjs. Starting from pnpm v12, pnpm is a native binary rewritten in Rust without
		// this dependency, and does not provide dist/pnpm.mjs.
		if pnpmV11Constraint.Check(v) {
			wrapperTarget := filepath.Join(dir, "dist", "pnpm.mjs")
			if _, statErr := os.Stat(wrapperTarget); os.IsNotExist(statErr) {
				return gcp.InternalErrorf("expected wrapper target %s not found for pnpm v11", wrapperTarget)
			}
			wrapperContent := "#!/usr/bin/env bash\nexec node \"$(dirname \"$0\")/dist/pnpm.mjs\" \"$@\"\n"
			if err := os.WriteFile(fp, []byte(wrapperContent), 0777); err != nil {
				return gcp.InternalErrorf("writing pnpm shell wrapper: %w", err)
			}
		}
		return nil
	}

	// Legacy behavior for v10 and older (naked binary).
	ctx.Logf("pnpm v%s detected (< 11.0.0), downloading naked binary.", version)
	return fetch.File(url, fp)
}

// detectPnpmVersion determines the version of pnpm that should be installed in a Node.js project
// by examining the "engines.pnpm" and "packageManager" constraints specified in package.json and comparing them against all
// published versions in the NPM registry, if both exist "engines.pnpm" will take precedence.
// If the package.json does not include "engines.pnpm" or "packageManager" it
// returns the latest stable version available.
// TODO(b/338411091) create a shared packagejson util library and refactor out a generic detect
// package manager version function.
func detectPNPMVersion(ctx *gcp.Context, pjs *PackageJSON, stackID string) (string, error) {
	if pjs == nil || (pjs.Engines.PNPM == "" && pjs.PackageManager == "") {
		version, err := tooling.ResolveToolVersion("nodejs", "pnpm", os.Getenv(env.RuntimeVersion), stackID)
		if err == nil && version != "" {
			return version, nil
		}
		ctx.Warnf("Could not resolve pinned pnpm version, falling back to latest: %v", err)

		version, err = latestPackageVersion("pnpm")
		if err != nil {
			return "", gcp.InternalErrorf("fetching available pnpm versions: %w", err)
		}
		return version, nil
	}
	var requestedVersion string
	if pjs.Engines.PNPM != "" {
		requestedVersion = pjs.Engines.PNPM
	} else {
		packageManagerName, packageManagerVersion, err := parsePackageManager(pjs.PackageManager)
		if err != nil {
			return "", err
		}
		if packageManagerName != "pnpm" {
			return "", gcp.UserErrorf("pnpm was detected but %s is set in the packageManager package.json field.", packageManagerName)
		}
		requestedVersion = packageManagerVersion
	}
	version, err := resolvePackageVersion("pnpm", requestedVersion)
	if err != nil {
		return "", gcp.UserErrorf("finding pnpm version that matched %q: %w", requestedVersion, err)
	}
	return version, nil
}

type pnpmWorkspaceManifest struct {
	Packages []string `yaml:"packages"`
}

// HasPNPMWorkspacePackages reports whether rootDir contains a
// pnpm-workspace.yaml declaring at least one subpackage workspace pattern.
// Patterns that are empty, exclusions ("!..."), or point only to the workspace
// root ("." / "./") are ignored, so single-package pnpm v10+ projects that use
// pnpm-workspace.yaml solely for configuration settings return false.
func HasPNPMWorkspacePackages(rootDir string) (bool, error) {
	if rootDir == "" {
		return false, nil
	}
	manifestPath := filepath.Join(rootDir, PNPMWorkspace)
	data, err := os.ReadFile(manifestPath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", PNPMWorkspace, err)
	}
	var manifest pnpmWorkspaceManifest
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return false, fmt.Errorf("parsing %s: %w", PNPMWorkspace, err)
	}
	for _, pattern := range manifest.Packages {
		p := strings.TrimSpace(pattern)
		if p == "" || strings.HasPrefix(p, "!") {
			continue
		}
		if filepath.ToSlash(filepath.Clean(p)) == "." {
			continue
		}
		return true, nil
	}
	return false, nil
}
