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

// Implements dart/compile buildpack.
// The compile buildpack runs `dart build cli` to produce a bundled executable.
package lib

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/dart"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/env"
	gcp "github.com/GoogleCloudPlatform/buildpacks/pkg/gcpbuildpack"
)

// DetectFn is the exported detect function.
func DetectFn(ctx *gcp.Context) (gcp.DetectResult, error) {
	pubspecExists, err := ctx.FileExists("pubspec.yaml")
	if err != nil {
		return nil, err
	}
	if !pubspecExists {
		return gcp.OptOutFileNotFound("pubspec.yaml"), nil
	}
	atLeastOne, err := ctx.HasAtLeastOne("*.dart")
	if err != nil {
		return nil, fmt.Errorf("finding *.dart files: %w", err)
	}
	if !atLeastOne {
		return gcp.OptOut("no .dart files found"), nil
	}
	return gcp.OptIn("found pubspec.yaml and .dart files"), nil
}

func maybeRunBuildRunner(ctx *gcp.Context, dir string) error {
	br, err := dart.HasBuildRunner(dir)
	if err != nil {
		return err
	}
	if br {
		// Run build runner.
		if _, err := ctx.Exec([]string{"dart", "run", "build_runner", "build", "--delete-conflicting-outputs"}, gcp.WithUserAttribution, gcp.WithWorkDir(dir)); err != nil {
			return err
		}
	}
	return nil
}

// defaultBuildable picks the entrypoint to compile when GOOGLE_BUILDABLE is
// unset: bin/server.dart, then bin/main.dart, then the only .dart file in bin/.
// Hidden files and non-regular files are ignored.
func defaultBuildable(dir string) (string, error) {
	for _, candidate := range []string{"bin/server.dart", "bin/main.dart"} {
		if fi, err := os.Stat(filepath.Join(dir, candidate)); err == nil && fi.Mode().IsRegular() {
			return candidate, nil
		}
	}
	binDir := filepath.Join(dir, "bin")
	entries, err := os.ReadDir(binDir)
	if err != nil && !os.IsNotExist(err) {
		return "", gcp.InternalErrorf("reading %s: %v", binDir, err)
	}
	var candidates []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || filepath.Ext(name) != ".dart" || !e.Type().IsRegular() {
			continue
		}
		candidates = append(candidates, name)
	}
	switch len(candidates) {
	case 1:
		return filepath.Join("bin", candidates[0]), nil
	case 0:
		return "", gcp.UserErrorf("could not find a Dart entrypoint: no bin/server.dart, bin/main.dart, or other .dart file in %s; set %s to the file to compile", binDir, env.Buildable)
	default:
		return "", gcp.UserErrorf("could not choose a Dart entrypoint: %s contains %s but no server.dart or main.dart; set %s to the file to compile", binDir, strings.Join(candidates, ", "), env.Buildable)
	}
}

// linkServer points outBin at the executable `dart build cli` produced under
// app/bundle/ for buildable. On recent SDKs the bundle executable finds its AOT
// snapshot (app/bundle/lib/libdartaot<name>.so) by its own name, so it can't be
// renamed; a relative symlink keeps the existing `server` path for the web
// process and postbuild scripts.
func linkServer(outBin, buildable string) error {
	name := strings.TrimSuffix(filepath.Base(buildable), ".dart")
	if err := os.Remove(outBin); err != nil && !os.IsNotExist(err) {
		return gcp.InternalErrorf("removing %s: %v", outBin, err)
	}
	if err := os.Symlink(filepath.Join("app", "bundle", "bin", name), outBin); err != nil {
		return gcp.InternalErrorf("linking %s: %v", outBin, err)
	}
	return nil
}

// BuildFn is the exported build function.
func BuildFn(ctx *gcp.Context) error {
	flutter, err := dart.IsFlutter(ctx.ApplicationRoot())
	if err != nil {
		return err
	}

	static := ""
	server := ""

	rootPubspec, err := dart.GetPubspec(ctx.ApplicationRoot())
	if err != nil {
		return err
	}
	hasBuildpack := rootPubspec.Buildpack != nil
	if hasBuildpack {
		if rootPubspec.Buildpack.Prebuild != nil {
			if _, err := ctx.Exec([]string{"sh", "-c", *rootPubspec.Buildpack.Prebuild}, gcp.WithUserAttribution, gcp.WithWorkDir(ctx.ApplicationRoot())); err != nil {
				return err
			}
		}

		static = filepath.Join(ctx.ApplicationRoot(), *rootPubspec.Buildpack.Static)
		server = filepath.Join(ctx.ApplicationRoot(), *rootPubspec.Buildpack.Server)

		if err := maybeRunBuildRunner(ctx, static); err != nil {
			return err
		}
		if err := maybeRunBuildRunner(ctx, server); err != nil {
			return err
		}
	} else {
		if err := maybeRunBuildRunner(ctx, ctx.ApplicationRoot()); err != nil {
			return err
		}
	}

	// Create a layer for the compiled binary.  Add it to PATH in case
	// users wish to invoke the binary manually.
	bl, err := ctx.Layer("bin", gcp.LaunchLayer)
	if err != nil {
		return fmt.Errorf("creating layer: %w", err)
	}
	bl.LaunchEnvironment.Prepend("PATH", string(os.PathListSeparator), bl.Path)
	outBin := filepath.Join(bl.Path, "server")

	// Build the server first
	buildable := os.Getenv(env.Buildable)
	if buildable == "" {
		serverDir := server
		if serverDir == "" {
			serverDir = ctx.ApplicationRoot()
		}
		buildable, err = defaultBuildable(serverDir)
		if err != nil {
			return err
		}
	}

	// Build the application. `dart build cli` runs build hooks and writes
	// bundle/bin/<name> plus bundle/lib/*.so (the AOT snapshot on recent SDKs,
	// and any native assets). Writing into a subdirectory avoids deleting and
	// recreating the CNB layer root.
	outDir := filepath.Join(bl.Path, "app")
	bld := []string{"dart", "build", "cli", "--target=" + buildable, "--output=" + outDir}
	if _, err := ctx.Exec(bld, gcp.WithUserAttribution, gcp.WithWorkDir(server)); err != nil {
		return err
	}
	if err := linkServer(outBin, buildable); err != nil {
		return err
	}
	ctx.AddWebProcess([]string{"/bin/bash", "-c", outBin})

	// Build the webapp
	if flutter && hasBuildpack {
		bld = []string{"flutter", "build", "web"} // output: /workspace/<static>/build/web
		bld = append(bld, rootPubspec.Buildpack.WebBuildFlags...)
		if _, err := ctx.Exec(bld, gcp.WithUserAttribution, gcp.WithWorkDir(static)); err != nil {
			return err
		}
	} else if hasBuildpack && len(rootPubspec.Buildpack.WebBuildFlags) > 0 {
		ctx.Warnf("Ignoring buildpack.web_build_flags: the root pubspec.yaml does not depend on Flutter, so no web app is built.")
	}

	if hasBuildpack {
		if rootPubspec.Buildpack.Postbuild != nil {
			if _, err := ctx.Exec([]string{"sh", "-c", *rootPubspec.Buildpack.Postbuild}, gcp.WithUserAttribution, gcp.WithWorkDir(bl.Path)); err != nil {
				return err
			}
		}
	}

	return nil
}
