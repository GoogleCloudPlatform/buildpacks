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

// Package builderoutput provides an interface for serializing BuilderOutput.
package builderoutput

import (
	"encoding/json"
	"fmt"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildererror"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetrics"
)

// FromJSON parses json bytes to a BuilderOutput.
func FromJSON(bytes []byte) (BuilderOutput, error) {
	var bout BuilderOutput
	if err := json.Unmarshal(bytes, &bout); err != nil {
		return BuilderOutput{}, fmt.Errorf("unmarshalling json: %w", err)
	}
	return bout, nil
}

// JSON encodes a BuilderOutput as json
func (bo BuilderOutput) JSON() ([]byte, error) {
	bytes, err := json.Marshal(bo)
	if err != nil {
		return nil, fmt.Errorf("marshalling json: %w", err)
	}
	return bytes, nil
}

// BuilderOutput contains data about the outcome of a build
type BuilderOutput struct {
	Fetch                    *FetchOutput                    `json:"fetch,omitempty"`
	RuntimeSelection         *RuntimeSelection               `json:"runtimeSelection,omitempty"`
	WebFramework             *WebFramework                   `json:"webFramework,omitempty"`
	InstalledRuntimeVersions []string                        `json:"rtVersions,omitempty"`
	Metrics                  buildermetrics.BuilderMetrics   `json:"metrics"`
	Error                    buildererror.Error              `json:"error"`
	Metadata                 buildermetadata.BuilderMetadata `json:"metadata"`
	Stats                    []BuilderStat                   `json:"stats"`
	Warnings                 []string                        `json:"warnings"`
	CustomImage              bool                            `json:"customImage"`
}

// Values for RuntimeSelection.Mode.
const (
	// RuntimeSelectionModeAutodetect means the runtime was detected from the application source and
	// the application image was built on the runtime's run image.
	RuntimeSelectionModeAutodetect = "autodetect"
	// RuntimeSelectionModeFallback means no eligible runtime was detected and the application image
	// was built on the default run image.
	RuntimeSelectionModeFallback = "fallback"
)

// Values for RuntimeSelection.Reason, which say why a build used RuntimeSelectionModeFallback.
// They are short and stable so that they can be used as metric fields.
const (
	// RuntimeSelectionReasonNoRuntimeDetected means the buildpacks did not detect an eligible runtime,
	// for example because the application asks for a runtime version that is not eligible.
	RuntimeSelectionReasonNoRuntimeDetected = "no_runtime_detected"
	// RuntimeSelectionReasonUnusablePlan means the detected build plan could not be used, for example
	// because it names a runtime or version that the platform did not offer.
	RuntimeSelectionReasonUnusablePlan = "unusable_plan"
	// RuntimeSelectionReasonInvalidConfig means the platform passed an invalid configuration for
	// automatic runtime detection, such as an invalid list of eligible runtimes and versions. This is
	// a platform bug.
	RuntimeSelectionReasonInvalidConfig = "invalid_config"
)

// RuntimeSelection records which language runtime and run image the platform selected for a
// build. It is written by the platform, not by buildpacks.
type RuntimeSelection struct {
	// Runtime is the runtime ID, for example "nodejs24".
	Runtime string `json:"runtime"`
	// Version is the exact runtime version, for example "24.19.0".
	Version string `json:"version"`
	// RunImage is the URI of the run image the application image was built on.
	RunImage string `json:"runImage"`
	// Mode is how the runtime was selected, for example RuntimeSelectionModeAutodetect.
	Mode string `json:"mode"`
	// Reason is why the runtime was not detected when Mode is RuntimeSelectionModeFallback, for
	// example RuntimeSelectionReasonNoRuntimeDetected. It is empty otherwise.
	Reason string `json:"reason,omitempty"`
}

// Values for WebFramework.Outcome.
const (
	// WebFrameworkOutcomeAdapterActive means the framework adapter was installed and configured.
	WebFrameworkOutcomeAdapterActive = "adapter_active"
	// WebFrameworkOutcomeStoodDown means the web framework buildpack stood down and deferred to a
	// generic build.
	WebFrameworkOutcomeStoodDown = "stood_down"
)

// Values for WebFramework.StandDownReason, which explain why WebFramework.Outcome is
// WebFrameworkOutcomeStoodDown.
const (
	// WebFrameworkStandDownUnsupportedVersion means the detected framework version is outside the
	// supported range.
	WebFrameworkStandDownUnsupportedVersion = "unsupported_version"
	// WebFrameworkStandDownCustomServer means the app uses a custom server, custom entrypoint, or
	// Procfile.
	WebFrameworkStandDownCustomServer = "custom_server"
	// WebFrameworkStandDownLegacyAdapter means a conflicting legacy adapter (such as
	// @apphosting/adapter-nextjs) is present.
	WebFrameworkStandDownLegacyAdapter = "legacy_adapter"
	// WebFrameworkStandDownAdapterInstallFailed means installing the framework adapter failed.
	WebFrameworkStandDownAdapterInstallFailed = "adapter_install_failed"
)

// Values for WebFramework.ServeMode.
const (
	// WebFrameworkServeModeStandalone means the app starts from the pruned standalone bundle.
	WebFrameworkServeModeStandalone = "standalone"
	// WebFrameworkServeModeProject means the app starts from the unpruned project directory.
	WebFrameworkServeModeProject = "project"
	// WebFrameworkServeModeUnchanged means the web bundle buildpack left the default start command
	// unchanged.
	WebFrameworkServeModeUnchanged = "unchanged"
	// WebFrameworkServeModeExport means the app configured static export mode, which has no server
	// process.
	WebFrameworkServeModeExport = "export"
)

// Values for WebFramework.PruneMode.
const (
	// WebFrameworkPruneModeEnforced means image pruning deleted files outside the keep-set.
	WebFrameworkPruneModeEnforced = "enforced"
	// WebFrameworkPruneModeReportOnly means image pruning computed keep-set stats without deleting
	// project files.
	WebFrameworkPruneModeReportOnly = "report_only"
	// WebFrameworkPruneModeOff means image pruning was disabled.
	WebFrameworkPruneModeOff = "off"
)

// Values for WebFramework.PruneResult.
const (
	// WebFrameworkPruneResultDone means image pruning completed without error.
	WebFrameworkPruneResultDone = "done"
	// WebFrameworkPruneResultFailed means standalone check, asset copy, or image pruning failed.
	WebFrameworkPruneResultFailed = "failed"
)

// WebFramework records structured telemetry from the Cloud Run framework-aware web buildpacks.
type WebFramework struct {
	// Outcome is WebFrameworkOutcomeAdapterActive or WebFrameworkOutcomeStoodDown.
	Outcome string `json:"outcome,omitempty"`
	// StandDownReason explains why Outcome is WebFrameworkOutcomeStoodDown.
	StandDownReason string `json:"standDownReason,omitempty"`
	// AdapterVersion is the version reported by the adapter in bundle.yaml.
	AdapterVersion string `json:"adapterVersion,omitempty"`
	// ServeMode is how the app is started (standalone, project, unchanged, or export).
	ServeMode string `json:"serveMode,omitempty"`
	// PruneMode is the normalized pruning mode (enforced, report_only, or off).
	PruneMode string `json:"pruneMode,omitempty"`
	// PruneResult is WebFrameworkPruneResultDone or WebFrameworkPruneResultFailed.
	PruneResult string `json:"pruneResult,omitempty"`
	// PruneRemovedBytes is the number of bytes removed (or that would be removed in report_only mode).
	PruneRemovedBytes int64 `json:"pruneRemovedBytes,omitempty"`
	// PruneKeptBytes is the number of bytes kept (or that would be kept in report_only mode).
	PruneKeptBytes int64 `json:"pruneKeptBytes,omitempty"`
	// PruneUntracedDataFiles is whether report_only pruning detected data-like files outside the trace.
	PruneUntracedDataFiles bool `json:"pruneUntracedDataFiles,omitempty"`
}

// Merge returns a new WebFramework combining w and other, with non-zero fields in other taking
// precedence. Either receiver or argument may be nil; returns nil if both are nil.
func (w *WebFramework) Merge(other *WebFramework) *WebFramework {
	if w == nil && other == nil {
		return nil
	}
	var merged WebFramework
	if w != nil {
		merged = *w
	}
	if other == nil {
		return &merged
	}
	if other.Outcome != "" {
		merged.Outcome = other.Outcome
	}
	if other.StandDownReason != "" {
		merged.StandDownReason = other.StandDownReason
	}
	if other.AdapterVersion != "" {
		merged.AdapterVersion = other.AdapterVersion
	}
	if other.ServeMode != "" {
		merged.ServeMode = other.ServeMode
	}
	if other.PruneMode != "" {
		merged.PruneMode = other.PruneMode
	}
	if other.PruneResult != "" {
		merged.PruneResult = other.PruneResult
	}
	if other.PruneRemovedBytes != 0 {
		merged.PruneRemovedBytes = other.PruneRemovedBytes
	}
	if other.PruneKeptBytes != 0 {
		merged.PruneKeptBytes = other.PruneKeptBytes
	}
	if other.PruneUntracedDataFiles {
		merged.PruneUntracedDataFiles = true
	}
	return &merged
}

// FetchOutput captures detailed metrics and status of the source fetch step.
type FetchOutput struct {
	Status             string              `json:"status"`
	SourceType         string              `json:"sourceType"`
	Location           string              `json:"location"`
	TotalDurationMs    int64               `json:"totalDurationMs"`
	DownloadDurationMs int64               `json:"downloadDurationMs"`
	UnzipDurationMs    int64               `json:"unzipDurationMs"`
	DownloadBytes      int64               `json:"downloadBytes"`
	FilesCount         int                 `json:"filesCount"`
	Error              *buildererror.Error `json:"error,omitempty"`
}

// New constructs a BuilderOutput and returns a pointer.
func New() *BuilderOutput {
	return &BuilderOutput{
		Metrics:  buildermetrics.NewBuilderMetrics(),
		Metadata: buildermetadata.NewBuilderMetadata(),
	}
}

// IsSystemError determines if the error type is a SYSTEM-attributed error
func (bo BuilderOutput) IsSystemError() bool {
	if bo.Fetch != nil && bo.Fetch.Error != nil && bo.Fetch.Error.Type == buildererror.StatusInternal {
		return true
	}
	return bo.Error.Type == buildererror.StatusInternal
}

// BuilderStat contains statistics about a build step
type BuilderStat struct {
	BuildpackID      string `json:"buildpackId"`
	BuildpackVersion string `json:"buildpackVersion"`
	DurationMs       int64  `json:"totalDurationMs"`
	UserDurationMs   int64  `json:"userDurationMs"`
}
