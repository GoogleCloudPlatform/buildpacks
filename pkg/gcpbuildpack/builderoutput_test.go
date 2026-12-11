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

package gcpbuildpack

import (
	"encoding/json"
	"errors"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildererror"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetadata"
	"github.com/GoogleCloudPlatform/buildpacks/pkg/buildermetrics"

	"github.com/GoogleCloudPlatform/buildpacks/pkg/builderoutput"
	"github.com/google/go-cmp/cmp"
	"github.com/buildpacks/libcnb/v2"
)

func TestSaveErrorOutput(t *testing.T) {
	t.Cleanup(buildermetrics.Reset)
	t.Cleanup(buildermetadata.Reset)
	tempDir, err := ioutil.TempDir("", "save-error-output-")
	if err != nil {
		t.Fatalf("creating temp dir: %v", err)
	}

	os.Setenv("BUILDER_OUTPUT", tempDir)
	defer func() {
		os.Unsetenv("BUILDER_OUTPUT")
	}()

	oldMax := maxMessageBytes
	maxMessageBytes = 8
	defer func() {
		maxMessageBytes = oldMax
	}()
	ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: "id", Version: "version"}))
	msg := "This is a long message that will be truncated."

	buildermetrics.GlobalBuilderMetrics().GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)
	buildermetadata.GlobalBuilderMetadata().SetValue(buildermetadata.IsUsingGenkit, "true")

	ctx.saveErrorOutput(buildererror.Errorf(buildererror.StatusInternal, "%s", msg))

	data, err := ioutil.ReadFile(filepath.Join(tempDir, "output"))
	if err != nil {
		t.Fatalf("TestSaveErrorOutput reading expected file $BUILDER_OUTPUT/output: %v", err)
	}
	var got builderoutput.BuilderOutput
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("TestSaveErrorOutput unmarshal json: %v", err)
	}

	bm := buildermetrics.NewBuilderMetrics()
	bm.GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)
	bmd := buildermetadata.NewBuilderMetadata()
	bmd.SetValue(buildermetadata.IsUsingGenkit, "true")
	want := builderoutput.BuilderOutput{
		Metrics: bm,
		Error: buildererror.Error{
			BuildpackID:      "id",
			BuildpackVersion: "version",
			Type:             buildererror.StatusInternal,
			Status:           buildererror.StatusInternal,
			ID:               buildererror.GenerateErrorID(msg),
			Message:          "...ated.",
		},
		Metadata: bmd,
	}

	if !cmp.Equal(got, want, cmp.AllowUnexported(buildermetrics.BuilderMetrics{}, buildermetrics.Counter{}, buildererror.Error{}, buildermetadata.BuilderMetadata{})) {
		t.Errorf("TestSaveErrorOutput expected output does not match\ngot:\n%#v\nwant:\n%#v", got, want)
	}
}

func TestSaveErrorOutputRuntimeSelection(t *testing.T) {
	selection := &builderoutput.RuntimeSelection{
		Runtime:  "nodejs24",
		Version:  "24.19.0",
		RunImage: "scratch/nodejs24",
		Mode:     builderoutput.RuntimeSelectionModeAutodetect,
	}
	testCases := []struct {
		name    string
		initial string // Initial content of the output file, or "" for no file.
		want    *builderoutput.RuntimeSelection
	}{
		{
			name: "no_file",
			want: nil,
		},
		{
			name:    "existing_file_without_selection",
			initial: `{"stats":[{"buildpackId":"bp1"}]}`,
			want:    nil,
		},
		{
			name:    "existing_file_with_selection",
			initial: `{"runtimeSelection":{"runtime":"nodejs24","version":"24.19.0","runImage":"scratch/nodejs24","mode":"autodetect"},"stats":[{"buildpackId":"bp1"}]}`,
			want:    selection,
		},
		{
			name:    "unparsable_file",
			initial: `not json`,
			want:    nil,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(buildermetrics.Reset)
			t.Cleanup(buildermetadata.Reset)
			tempDir := t.TempDir()
			t.Setenv("BUILDER_OUTPUT", tempDir)
			fname := filepath.Join(tempDir, builderOutputFilename)
			if tc.initial != "" {
				if err := os.WriteFile(fname, []byte(tc.initial), 0644); err != nil {
					t.Fatalf("Writing %s: %v", fname, err)
				}
			}
			ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: "id", Version: "version"}))
			msg := "build failed"

			ctx.saveErrorOutput(buildererror.Errorf(buildererror.StatusInternal, "%s", msg))

			content, err := os.ReadFile(fname)
			if err != nil {
				t.Fatalf("Reading %s: %v", fname, err)
			}
			got, err := builderoutput.FromJSON(content)
			if err != nil {
				t.Fatalf("FromJSON(%s) failed: %v", content, err)
			}
			want := builderoutput.BuilderOutput{
				RuntimeSelection: tc.want,
				Metrics:          buildermetrics.NewBuilderMetrics(),
				Error: buildererror.Error{
					BuildpackID:      "id",
					BuildpackVersion: "version",
					Type:             buildererror.StatusInternal,
					Status:           buildererror.StatusInternal,
					ID:               buildererror.GenerateErrorID(msg),
					Message:          msg,
				},
				Metadata: buildermetadata.NewBuilderMetadata(),
			}
			if diff := cmp.Diff(want, got, cmp.AllowUnexported(buildermetrics.BuilderMetrics{}, buildermetrics.Counter{}, buildererror.Error{}, buildermetadata.BuilderMetadata{})); diff != "" {
				t.Errorf("saveErrorOutput() wrote unexpected builder output (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSaveErrorOutputWebFramework(t *testing.T) {
	selection := &builderoutput.RuntimeSelection{
		Runtime:  "nodejs24",
		Version:  "24.19.0",
		RunImage: "scratch/nodejs24",
		Mode:     builderoutput.RuntimeSelectionModeAutodetect,
	}
	active := &builderoutput.WebFramework{
		Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
	}
	testCases := []struct {
		name          string
		initial       string
		ctxWF         *builderoutput.WebFramework
		wantSelection *builderoutput.RuntimeSelection
		wantWF        *builderoutput.WebFramework
	}{
		{
			name: "no_file_no_context",
		},
		{
			name:    "preserves_prior_buildpack_web_framework",
			initial: `{"webFramework":{"outcome":"adapter_active"},"stats":[{"buildpackId":"google.nodejs.webnextjs"}]}`,
			wantWF:  active,
		},
		{
			name:    "merges_context_web_framework_onto_existing",
			initial: `{"webFramework":{"outcome":"adapter_active"}}`,
			ctxWF: &builderoutput.WebFramework{
				AdapterVersion: "0.1.0",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
			wantWF: &builderoutput.WebFramework{
				Outcome:        builderoutput.WebFrameworkOutcomeAdapterActive,
				AdapterVersion: "0.1.0",
				ServeMode:      builderoutput.WebFrameworkServeModeUnchanged,
			},
		},
		{
			name:          "preserves_both_runtime_selection_and_web_framework",
			initial:       `{"runtimeSelection":{"runtime":"nodejs24","version":"24.19.0","runImage":"scratch/nodejs24","mode":"autodetect"},"webFramework":{"outcome":"adapter_active"}}`,
			wantSelection: selection,
			wantWF:        active,
		},
		{
			name:    "unparsable_file_keeps_context_web_framework",
			initial: `not json`,
			ctxWF:   active,
			wantWF:  active,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(buildermetrics.Reset)
			t.Cleanup(buildermetadata.Reset)
			tempDir := t.TempDir()
			t.Setenv("BUILDER_OUTPUT", tempDir)
			fname := filepath.Join(tempDir, builderOutputFilename)
			if tc.initial != "" {
				if err := os.WriteFile(fname, []byte(tc.initial), 0644); err != nil {
					t.Fatalf("os.WriteFile(%q) failed: %v", fname, err)
				}
			}
			ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: "id", Version: "version"}))
			if tc.ctxWF != nil {
				ctx.MergeWebFramework(tc.ctxWF)
			}
			msg := "next build failed"

			ctx.saveErrorOutput(buildererror.Errorf(buildererror.StatusUnknown, "%s", msg))

			content, err := os.ReadFile(fname)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", fname, err)
			}
			got, err := builderoutput.FromJSON(content)
			if err != nil {
				t.Fatalf("builderoutput.FromJSON(%s) failed: %v", content, err)
			}
			want := builderoutput.BuilderOutput{
				RuntimeSelection: tc.wantSelection,
				WebFramework:     tc.wantWF,
				Metrics:          buildermetrics.NewBuilderMetrics(),
				Error: buildererror.Error{
					BuildpackID:      "id",
					BuildpackVersion: "version",
					Type:             buildererror.StatusUnknown,
					Status:           buildererror.StatusUnknown,
					ID:               buildererror.GenerateErrorID(msg),
					Message:          msg,
				},
				Metadata: buildermetadata.NewBuilderMetadata(),
			}
			if diff := cmp.Diff(want, got, cmp.AllowUnexported(buildermetrics.BuilderMetrics{}, buildermetrics.Counter{}, buildererror.Error{}, buildermetadata.BuilderMetadata{})); diff != "" {
				t.Errorf("saveErrorOutput(initial=%q, ctxWF=%+v) diff (-want +got):\n%s", tc.initial, tc.ctxWF, diff)
			}
		})
	}
}

func TestSaveErrorOutputTrimsToMaxMessageBytes(t *testing.T) {
	testCases := []struct {
		name string
		msg  string
		tail string
	}{
		{
			name: "plain_ascii_overflow",
			msg:  strings.Repeat("a", maxMessageBytes) + "TAIL_MARKER",
			tail: "TAIL_MARKER",
		},
		{
			name: "json_escaped_newlines_overflow",
			msg:  strings.Repeat("x\n", maxMessageBytes/2) + "TAIL_MARKER",
			tail: "TAIL_MARKER",
		},
		{
			name: "multibyte_3byte_utf8_within_msg_limit_overflow",
			msg:  strings.Repeat("世", (maxMessageBytes-20)/3) + "TAIL_MARKER",
			tail: "TAIL_MARKER",
		},
		{
			name: "multibyte_4byte_utf8_over_msg_limit_overflow",
			msg:  strings.Repeat("🚀", maxMessageBytes/2) + "TAIL_MARKER",
			tail: "TAIL_MARKER",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(buildermetrics.Reset)
			t.Cleanup(buildermetadata.Reset)
			tempDir := t.TempDir()
			t.Setenv("BUILDER_OUTPUT", tempDir)
			fname := filepath.Join(tempDir, builderOutputFilename)

			initial := &builderoutput.BuilderOutput{
				RuntimeSelection: &builderoutput.RuntimeSelection{
					Runtime:  "nodejs24",
					Version:  "24.19.0",
					RunImage: "us-docker.pkg.dev/serverless-runtimes/google-24/scratch/nodejs24:latest",
					Mode:     builderoutput.RuntimeSelectionModeAutodetect,
				},
				WebFramework: &builderoutput.WebFramework{
					Outcome:        builderoutput.WebFrameworkOutcomeAdapterActive,
					AdapterVersion: "0.1.0",
					ServeMode:      builderoutput.WebFrameworkServeModeProject,
					PruneMode:      builderoutput.WebFrameworkPruneModeReportOnly,
					PruneResult:    builderoutput.WebFrameworkPruneResultDone,
				},
			}
			initBytes, err := initial.JSON()
			if err != nil {
				t.Fatalf("initial.JSON() failed: %v", err)
			}
			if err := os.WriteFile(fname, initBytes, 0644); err != nil {
				t.Fatalf("os.WriteFile(%q) failed: %v", fname, err)
			}

			ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: "google.nodejs.npm", Version: "1.0.0"}))
			ctx.saveErrorOutput(buildererror.Errorf(buildererror.StatusUnknown, "%s", tc.msg))

			content, err := os.ReadFile(fname)
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", fname, err)
			}
			if len(content) > maxMessageBytes {
				t.Errorf("saveErrorOutput(%s) wrote %d bytes, want <= %d", tc.name, len(content), maxMessageBytes)
			}
			got, err := builderoutput.FromJSON(content)
			if err != nil {
				t.Fatalf("builderoutput.FromJSON() failed on %s: %v", tc.name, err)
			}
			if !utf8.ValidString(got.Error.Message) {
				t.Errorf("saveErrorOutput(%s) Error.Message is not valid UTF-8", tc.name)
			}
			if !strings.HasSuffix(got.Error.Message, tc.tail) {
				t.Errorf("saveErrorOutput(%s) Error.Message suffix mismatch: got len=%d, want suffix %q", tc.name, len(got.Error.Message), tc.tail)
			}
			if !strings.HasPrefix(got.Error.Message, "...") {
				t.Errorf("saveErrorOutput(%s) Error.Message prefix mismatch: got %q..., want prefix \"...\"", tc.name, got.Error.Message[:min(10, len(got.Error.Message))])
			}
			if diff := cmp.Diff(initial.RuntimeSelection, got.RuntimeSelection); diff != "" {
				t.Errorf("saveErrorOutput(%s) RuntimeSelection diff (-want +got):\n%s", tc.name, diff)
			}
			if diff := cmp.Diff(initial.WebFramework, got.WebFramework); diff != "" {
				t.Errorf("saveErrorOutput(%s) WebFramework diff (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}

func TestSaveErrorOutputNoTrimWithoutWebFramework(t *testing.T) {
	t.Cleanup(buildermetrics.Reset)
	t.Cleanup(buildermetadata.Reset)
	tempDir := t.TempDir()
	t.Setenv("BUILDER_OUTPUT", tempDir)
	fname := filepath.Join(tempDir, builderOutputFilename)

	selection := &builderoutput.RuntimeSelection{
		Runtime:  "nodejs24",
		Version:  "24.19.0",
		RunImage: "us-docker.pkg.dev/serverless-runtimes/google-24/scratch/nodejs24:latest",
		Mode:     builderoutput.RuntimeSelectionModeAutodetect,
	}
	initBytes, err := (&builderoutput.BuilderOutput{RuntimeSelection: selection}).JSON()
	if err != nil {
		t.Fatalf("initial.JSON() failed: %v", err)
	}
	if err := os.WriteFile(fname, initBytes, 0644); err != nil {
		t.Fatalf("os.WriteFile(%q) failed: %v", fname, err)
	}

	// Message fits within maxMessageBytes on its own, while serialized JSON exceeds maxMessageBytes.
	msg := strings.Repeat("a", maxMessageBytes)
	ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: "google.nodejs.npm", Version: "1.0.0"}))
	ctx.saveErrorOutput(buildererror.Errorf(buildererror.StatusUnknown, "%s", msg))

	content, err := os.ReadFile(fname)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) failed: %v", fname, err)
	}
	if len(content) <= maxMessageBytes {
		t.Errorf("saveErrorOutput() without WebFramework wrote %d bytes, want > %d (untrimmed)", len(content), maxMessageBytes)
	}
	got, err := builderoutput.FromJSON(content)
	if err != nil {
		t.Fatalf("builderoutput.FromJSON() failed: %v", err)
	}
	if got.Error.Message != msg {
		t.Errorf("saveErrorOutput() without WebFramework trimmed Error.Message: got len=%d, want len=%d", len(got.Error.Message), len(msg))
	}
	if got.WebFramework != nil {
		t.Errorf("saveErrorOutput() WebFramework = %+v, want nil", got.WebFramework)
	}
	if diff := cmp.Diff(selection, got.RuntimeSelection); diff != "" {
		t.Errorf("saveErrorOutput() RuntimeSelection diff (-want +got):\n%s", diff)
	}
}

func TestMarshalErrorOutputEmptyDataFallback(t *testing.T) {
	newBaseOutput := func(msg string) builderoutput.BuilderOutput {
		bm := buildermetrics.NewBuilderMetrics()
		bm.GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)
		bmd := buildermetadata.NewBuilderMetadata()
		bmd.SetValue(buildermetadata.IsUsingGenkit, "true")
		return builderoutput.BuilderOutput{
			RuntimeSelection: &builderoutput.RuntimeSelection{
				Runtime:  "nodejs24",
				Version:  "24.19.0",
				RunImage: "us-docker.pkg.dev/serverless-runtimes/google-24/scratch/nodejs24:latest",
				Mode:     builderoutput.RuntimeSelectionModeAutodetect,
			},
			WebFramework: &builderoutput.WebFramework{
				Outcome:                builderoutput.WebFrameworkOutcomeAdapterActive,
				AdapterVersion:         "0.1.0",
				ServeMode:              builderoutput.WebFrameworkServeModeStandalone,
				PruneMode:              builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:            builderoutput.WebFrameworkPruneResultDone,
				PruneRemovedBytes:      2048,
				PruneKeptBytes:         1024,
				PruneUntracedDataFiles: true,
			},
			Metrics:  bm,
			Metadata: bmd,
			Error: buildererror.Error{
				BuildpackID:      "google.nodejs.npm",
				BuildpackVersion: "1.0.0",
				Type:             buildererror.StatusUnknown,
				Status:           buildererror.StatusUnknown,
				ID:               "err123",
				Message:          msg,
			},
		}
	}

	wfEmpty := newBaseOutput("")
	wfEmptyBytes, err := wfEmpty.JSON()
	if err != nil {
		t.Fatalf("wfEmpty.JSON() failed: %v", err)
	}
	baseEmpty := newBaseOutput("")
	baseEmpty.WebFramework = nil
	baseEmptyBytes, err := baseEmpty.JSON()
	if err != nil {
		t.Fatalf("baseEmpty.JSON() failed: %v", err)
	}
	shortMsg := "short error"
	baseShort := newBaseOutput(shortMsg)
	baseShort.WebFramework = nil
	baseShortBytes, err := baseShort.JSON()
	if err != nil {
		t.Fatalf("baseShort.JSON() failed: %v", err)
	}
	if len(baseShortBytes) >= len(wfEmptyBytes) {
		t.Fatalf("test setup invariant violated: len(baseShort)=%d >= len(wfEmpty)=%d", len(baseShortBytes), len(wfEmptyBytes))
	}

	testCases := []struct {
		name       string
		limit      int
		msg        string
		wantWithin bool
		wantMsg    string
		wantSuffix string
	}{
		{
			name:       "drops_web_framework_and_keeps_full_message",
			limit:      len(baseShortBytes),
			msg:        shortMsg,
			wantWithin: true,
			wantMsg:    shortMsg,
		},
		{
			name:       "drops_web_framework_and_trims_message_to_fit",
			limit:      len(baseEmptyBytes) + 20,
			msg:        strings.Repeat("世", 20) + "END",
			wantWithin: true,
			wantSuffix: "END",
		},
		{
			name:       "drops_web_framework_when_message_empty",
			limit:      len(baseEmptyBytes),
			msg:        "",
			wantWithin: true,
			wantMsg:    "",
		},
		{
			name:       "structured_fields_still_exceed_limit_without_web_framework",
			limit:      len(baseEmptyBytes) - 10,
			msg:        "keep original message",
			wantWithin: false,
			wantMsg:    "keep original message",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			oldMax := maxMessageBytes
			maxMessageBytes = tc.limit
			t.Cleanup(func() { maxMessageBytes = oldMax })

			bo := newBaseOutput(tc.msg)
			wantSelection := bo.RuntimeSelection
			wantMetrics := bo.Metrics
			wantMetadata := bo.Metadata

			data, err := marshalErrorOutput(&bo)
			if err != nil {
				t.Fatalf("marshalErrorOutput() failed: %v", err)
			}
			if bo.WebFramework != nil {
				t.Errorf("marshalErrorOutput() left bo.WebFramework = %+v, want nil", bo.WebFramework)
			}
			if tc.wantWithin && len(data) > tc.limit {
				t.Errorf("marshalErrorOutput() returned %d bytes, want <= %d", len(data), tc.limit)
			}
			got, err := builderoutput.FromJSON(data)
			if err != nil {
				t.Fatalf("builderoutput.FromJSON() failed: %v", err)
			}
			if got.WebFramework != nil {
				t.Errorf("parsed WebFramework = %+v, want nil", got.WebFramework)
			}
			if !utf8.ValidString(got.Error.Message) {
				t.Errorf("parsed Error.Message = %q is not valid UTF-8", got.Error.Message)
			}
			if tc.wantSuffix != "" {
				if !strings.HasSuffix(got.Error.Message, tc.wantSuffix) {
					t.Errorf("parsed Error.Message = %q, want suffix %q", got.Error.Message, tc.wantSuffix)
				}
			} else if got.Error.Message != tc.wantMsg {
				t.Errorf("parsed Error.Message = %q, want %q", got.Error.Message, tc.wantMsg)
			}
			if diff := cmp.Diff(wantSelection, got.RuntimeSelection); diff != "" {
				t.Errorf("RuntimeSelection diff (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantMetrics, got.Metrics, cmp.AllowUnexported(buildermetrics.BuilderMetrics{}, buildermetrics.Counter{})); diff != "" {
				t.Errorf("Metrics diff (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantMetadata, got.Metadata, cmp.AllowUnexported(buildermetadata.BuilderMetadata{})); diff != "" {
				t.Errorf("Metadata diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestKeepTailBytes(t *testing.T) {
	testCases := []struct {
		name    string
		message string
		limit   int
		want    string
	}{
		{
			name:    "fits_within_limit",
			message: "hello",
			limit:   5,
			want:    "hello",
		},
		{
			name:    "ascii_truncation",
			message: "123456789",
			limit:   8,
			want:    "...56789",
		},
		{
			name:    "limit_negative",
			message: "hello",
			limit:   -1,
			want:    "",
		},
		{
			name:    "limit_zero",
			message: "hello",
			limit:   0,
			want:    "",
		},
		{
			name:    "limit_one_ascii",
			message: "hello",
			limit:   1,
			want:    "o",
		},
		{
			name:    "limit_two_ascii",
			message: "hello",
			limit:   2,
			want:    "lo",
		},
		{
			name:    "limit_three_ascii",
			message: "hello",
			limit:   3,
			want:    "llo",
		},
		{
			name:    "limit_three_exact_3byte_rune",
			message: "a世",
			limit:   3,
			want:    "世",
		},
		{
			name:    "limit_two_splits_3byte_rune",
			message: "a世",
			limit:   2,
			want:    "",
		},
		{
			name:    "limit_three_splits_4byte_rune",
			message: "a🚀",
			limit:   3,
			want:    "",
		},
		{
			name:    "limit_three_3byte_rune_plus_ascii",
			message: "世ab",
			limit:   3,
			want:    "ab",
		},
		{
			name:    "multibyte_3byte_rune_crosses_boundary",
			message: "aaaa世b",
			limit:   6,
			want:    "...b",
		},
		{
			name:    "multibyte_3byte_rune_exact_boundary",
			message: "aaaa世b",
			limit:   7,
			want:    "...世b",
		},
		{
			name:    "multibyte_4byte_rune_crosses_boundary",
			message: "aaaa🚀b",
			limit:   7,
			want:    "...b",
		},
		{
			name:    "multibyte_4byte_rune_exact_boundary",
			message: "aaaa🚀b",
			limit:   8,
			want:    "...🚀b",
		},
		{
			name:    "limit_four_with_4byte_rune_tail",
			message: "a🚀",
			limit:   4,
			want:    "...",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := keepTailBytes(tc.message, tc.limit)
			if got != tc.want {
				t.Errorf("keepTailBytes(%q, %d) = %q, want %q", tc.message, tc.limit, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("keepTailBytes(%q, %d) = %q is not valid UTF-8", tc.message, tc.limit, got)
			}
			if tc.limit >= 0 && len(got) > tc.limit {
				t.Errorf("len(keepTailBytes(%q, %d)) = %d, want <= %d", tc.message, tc.limit, len(got), tc.limit)
			}
		})
	}
}

func TestContextWebFramework(t *testing.T) {
	t.Run("nil_when_unset", func(t *testing.T) {
		ctx := NewContext()
		if got := ctx.WebFramework(); got != nil {
			t.Errorf("ctx.WebFramework() = %+v, want nil", got)
		}
		ctx.MergeWebFramework(nil)
		if got := ctx.WebFramework(); got != nil {
			t.Errorf("ctx.WebFramework() after MergeWebFramework(nil) = %+v, want nil", got)
		}
	})

	t.Run("defensive_copy_isolation", func(t *testing.T) {
		ctx := NewContext()
		in := &builderoutput.WebFramework{
			Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
		}
		ctx.MergeWebFramework(in)

		// Mutating the input struct after MergeWebFramework must not mutate stored state.
		in.Outcome = builderoutput.WebFrameworkOutcomeStoodDown
		in.AdapterVersion = "mutated"

		want := &builderoutput.WebFramework{
			Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
		}
		got := ctx.WebFramework()
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("ctx.WebFramework() after mutating input diff (-want +got):\n%s", diff)
		}

		// Mutating the returned struct from WebFramework must not mutate stored state.
		got.ServeMode = builderoutput.WebFrameworkServeModeExport
		if diff := cmp.Diff(want, ctx.WebFramework()); diff != "" {
			t.Errorf("ctx.WebFramework() after mutating returned copy diff (-want +got):\n%s", diff)
		}
	})

	t.Run("merges_multiple_calls", func(t *testing.T) {
		ctx := NewContext()
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			Outcome:   builderoutput.WebFrameworkOutcomeAdapterActive,
			ServeMode: builderoutput.WebFrameworkServeModeUnchanged,
		})
		ctx.MergeWebFramework(nil)
		ctx.MergeWebFramework(&builderoutput.WebFramework{
			AdapterVersion:         "0.1.0",
			ServeMode:              builderoutput.WebFrameworkServeModeStandalone,
			PruneMode:              builderoutput.WebFrameworkPruneModeEnforced,
			PruneResult:            builderoutput.WebFrameworkPruneResultDone,
			PruneRemovedBytes:      2048,
			PruneKeptBytes:         1024,
			PruneUntracedDataFiles: true,
		})

		want := &builderoutput.WebFramework{
			Outcome:                builderoutput.WebFrameworkOutcomeAdapterActive,
			AdapterVersion:         "0.1.0",
			ServeMode:              builderoutput.WebFrameworkServeModeStandalone,
			PruneMode:              builderoutput.WebFrameworkPruneModeEnforced,
			PruneResult:            builderoutput.WebFrameworkPruneResultDone,
			PruneRemovedBytes:      2048,
			PruneKeptBytes:         1024,
			PruneUntracedDataFiles: true,
		}
		if diff := cmp.Diff(want, ctx.WebFramework()); diff != "" {
			t.Errorf("ctx.WebFramework() after multiple MergeWebFramework calls diff (-want +got):\n%s", diff)
		}
	})
}

func TestMessageProducers(t *testing.T) {
	testCases := []struct {
		name     string
		producer MessageProducer
		stdout   string
		stderr   string
		combined string
		want     string
	}{
		{
			name:     "KeepStdoutTail",
			producer: KeepStdoutTail,
			stdout:   "123456789stdout",
			want:     "...stdout",
		},
		{
			name:     "KeepStderrTail",
			producer: KeepStderrTail,
			stderr:   "123456789stderr",
			want:     "...stderr",
		},
		{
			name:     "KeepCombinedTail",
			producer: KeepCombinedTail,
			combined: "123456789combined",
			want:     "...mbined",
		},
		{
			name:     "KeepStdoutHead",
			producer: KeepStdoutHead,
			stdout:   "stdout123456789",
			want:     "stdout...",
		},
		{
			name:     "KeepStderrHead",
			producer: KeepStderrHead,
			stderr:   "stderr123456789",
			want:     "stderr...",
		},
		{
			name:     "KeepCombinedHead",
			producer: KeepCombinedHead,
			combined: "combined123456789",
			want:     "combin...",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			oldMax := maxMessageBytes
			maxMessageBytes = 9
			defer func() {
				maxMessageBytes = oldMax
			}()

			got := tc.producer(&ExecResult{Stdout: tc.stdout, Stderr: tc.stderr, Combined: tc.combined})

			if got != tc.want {
				t.Errorf("message got %q want %q", got, tc.want)
			}
		})
	}
}

func TestKeepTail(t *testing.T) {
	testCases := []struct {
		name            string
		message         string
		want            string
		maxMessageBytes int
	}{
		{
			name:            "empty message",
			message:         "",
			want:            "",
			maxMessageBytes: 8,
		},
		{
			name:            "short message",
			message:         "123",
			want:            "123",
			maxMessageBytes: 8,
		},
		{
			name:            "long message",
			message:         "12345678901234567890",
			want:            "...67890",
			maxMessageBytes: 8,
		},
		{
			name:            "boundary message 1",
			message:         "12345678",
			want:            "12345678",
			maxMessageBytes: 8,
		},
		{
			name:            "boundary message 2",
			message:         "123456789",
			want:            "...56789",
			maxMessageBytes: 8,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.maxMessageBytes != 0 {
				oldMax := maxMessageBytes
				maxMessageBytes = tc.maxMessageBytes
				defer func() {
					maxMessageBytes = oldMax
				}()
			}
			got := keepTail(tc.message)
			if got != tc.want {
				t.Errorf("keepTail() got=%q want=%q", got, tc.want)
			}
		})
	}
}

func TestKeepHead(t *testing.T) {
	testCases := []struct {
		name            string
		message         string
		want            string
		maxMessageBytes int
	}{
		{
			name:            "empty message",
			message:         "",
			want:            "",
			maxMessageBytes: 8,
		},
		{
			name:            "short message",
			message:         "123",
			want:            "123",
			maxMessageBytes: 8,
		},
		{
			name:            "long message",
			message:         "12345678901234567890",
			want:            "12345...",
			maxMessageBytes: 8,
		},
		{
			name:            "boundary message 1",
			message:         "12345678",
			want:            "12345678",
			maxMessageBytes: 8,
		},
		{
			name:            "boundary message 2",
			message:         "123456789",
			want:            "12345...",
			maxMessageBytes: 8,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.maxMessageBytes != 0 {
				oldMax := maxMessageBytes
				maxMessageBytes = tc.maxMessageBytes
				defer func() {
					maxMessageBytes = oldMax
				}()
			}
			got := keepHead(tc.message)
			if got != tc.want {
				t.Errorf("keepHead() got=%q want=%q", got, tc.want)
			}
		})
	}
}

func TestSaveBuilderSuccessOutput(t *testing.T) {
	dur := 30 * time.Second
	userDur := 5 * time.Second
	buildpackID, buildpackVersion := "my-id", "my-version"
	metrics3 := buildermetrics.NewBuilderMetrics()
	metrics3.GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)

	metrics6 := buildermetrics.NewBuilderMetrics()
	metrics6.GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(6)

	metadataUsingGenkitTrue := buildermetadata.NewBuilderMetadata()
	metadataUsingGenkitTrue.SetValue(buildermetadata.IsUsingGenkit, "true")

	testCases := []struct {
		name                     string
		addMetrics               bool
		addMetadata              bool
		installedRuntimeVersions []string
		webFramework             *builderoutput.WebFramework
		initial                  *builderoutput.BuilderOutput
		warnings                 []string
		want                     builderoutput.BuilderOutput
	}{
		{
			name:       "no file",
			addMetrics: true, // adds 3
			want: builderoutput.BuilderOutput{
				Metrics:  metrics3,
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
			},
		},
		{
			name:     "no file warnings",
			warnings: []string{"Test warning about a conflicting file."},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings: []string{"Test warning about a conflicting file."},
			},
		},
		{
			name: "existing file",
			initial: &builderoutput.BuilderOutput{
				InstalledRuntimeVersions: []string{"1.0.0"},
				Metrics:                  metrics3,
				Metadata:                 metadataUsingGenkitTrue,
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: "bp1", BuildpackVersion: "v1", DurationMs: 1000, UserDurationMs: 100},
					{BuildpackID: "bp2", BuildpackVersion: "v2", DurationMs: 2000, UserDurationMs: 200},
				},
			},
			installedRuntimeVersions: []string{"3.2.1", "6.0.3"},
			addMetrics:               true, // adds 3
			addMetadata:              true, // Set isUsingGenkit to true
			want: builderoutput.BuilderOutput{
				InstalledRuntimeVersions: []string{"1.0.0", "3.2.1", "6.0.3"},
				Metrics:                  metrics6,
				Metadata:                 metadataUsingGenkitTrue,
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: "bp1", BuildpackVersion: "v1", DurationMs: 1000, UserDurationMs: 100},
					{BuildpackID: "bp2", BuildpackVersion: "v2", DurationMs: 2000, UserDurationMs: 200},
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				CustomImage: false,
			},
		},
		{
			name: "existing file with fetch",
			initial: &builderoutput.BuilderOutput{
				Fetch: &builderoutput.FetchOutput{
					Status:             "SUCCESS",
					SourceType:         "ZipArchive",
					Location:           "gs://my-bucket/src.zip#123",
					TotalDurationMs:    680,
					DownloadDurationMs: 460,
					UnzipDurationMs:    220,
					DownloadBytes:      1048576,
				},
			},
			want: builderoutput.BuilderOutput{
				Fetch: &builderoutput.FetchOutput{
					Status:             "SUCCESS",
					SourceType:         "ZipArchive",
					Location:           "gs://my-bucket/src.zip#123",
					TotalDurationMs:    680,
					DownloadDurationMs: 460,
					UnzipDurationMs:    220,
					DownloadBytes:      1048576,
				},
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				CustomImage: false,
			},
		},
		{
			name: "existing file with runtime selection",
			initial: &builderoutput.BuilderOutput{
				RuntimeSelection: &builderoutput.RuntimeSelection{
					Runtime:  "nodejs24",
					Version:  "24.19.0",
					RunImage: "scratch/nodejs24",
					Mode:     builderoutput.RuntimeSelectionModeAutodetect,
				},
			},
			want: builderoutput.BuilderOutput{
				RuntimeSelection: &builderoutput.RuntimeSelection{
					Runtime:  "nodejs24",
					Version:  "24.19.0",
					RunImage: "scratch/nodejs24",
					Mode:     builderoutput.RuntimeSelectionModeAutodetect,
				},
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
			},
		},
		{
			name: "web framework set on context",
			webFramework: &builderoutput.WebFramework{
				Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
			},
			want: builderoutput.BuilderOutput{
				WebFramework: &builderoutput.WebFramework{
					Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
				},
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
			},
		},
		{
			name: "existing file with web framework merged with context",
			initial: &builderoutput.BuilderOutput{
				WebFramework: &builderoutput.WebFramework{
					Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
				},
			},
			webFramework: &builderoutput.WebFramework{
				AdapterVersion:         "0.1.0",
				ServeMode:              builderoutput.WebFrameworkServeModeProject,
				PruneMode:              builderoutput.WebFrameworkPruneModeReportOnly,
				PruneResult:            builderoutput.WebFrameworkPruneResultDone,
				PruneRemovedBytes:      100,
				PruneKeptBytes:         200,
				PruneUntracedDataFiles: true,
			},
			want: builderoutput.BuilderOutput{
				WebFramework: &builderoutput.WebFramework{
					Outcome:                builderoutput.WebFrameworkOutcomeAdapterActive,
					AdapterVersion:         "0.1.0",
					ServeMode:              builderoutput.WebFrameworkServeModeProject,
					PruneMode:              builderoutput.WebFrameworkPruneModeReportOnly,
					PruneResult:            builderoutput.WebFrameworkPruneResultDone,
					PruneRemovedBytes:      100,
					PruneKeptBytes:         200,
					PruneUntracedDataFiles: true,
				},
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
			},
		},
		{
			name: "existing file with web framework preserved when context has none",
			initial: &builderoutput.BuilderOutput{
				WebFramework: &builderoutput.WebFramework{
					Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
				},
			},
			want: builderoutput.BuilderOutput{
				WebFramework: &builderoutput.WebFramework{
					Outcome: builderoutput.WebFrameworkOutcomeAdapterActive,
				},
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
			},
		},
		{
			name:        "propagates Metadata",
			addMetadata: true,
			want: builderoutput.BuilderOutput{
				Metadata: metadataUsingGenkitTrue,
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				CustomImage: false,
			},
		},
		{
			name:                     "propagates InstalledRuntimeVersions",
			installedRuntimeVersions: []string{"3.2.1", "6.0.3"},
			want: builderoutput.BuilderOutput{
				InstalledRuntimeVersions: []string{"3.2.1", "6.0.3"},
				Metrics:                  buildermetrics.NewBuilderMetrics(),
				Metadata:                 buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				CustomImage: false,
			},
		},
		{
			name: "existing file new warnings",
			initial: &builderoutput.BuilderOutput{
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: "bp1", BuildpackVersion: "v1", DurationMs: 1000, UserDurationMs: 100},
					{BuildpackID: "bp2", BuildpackVersion: "v2", DurationMs: 2000, UserDurationMs: 200},
				},
			},
			warnings: []string{"Test warning about a conflicting file."},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: "bp1", BuildpackVersion: "v1", DurationMs: 1000, UserDurationMs: 100},
					{BuildpackID: "bp2", BuildpackVersion: "v2", DurationMs: 2000, UserDurationMs: 200},
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings:    []string{"Test warning about a conflicting file."},
				CustomImage: false,
			},
		},
		{
			name: "existing file existing warnings",
			initial: &builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: "bp1", BuildpackVersion: "v1", DurationMs: 1000, UserDurationMs: 100},
					{BuildpackID: "bp2", BuildpackVersion: "v2", DurationMs: 2000, UserDurationMs: 200},
				},
				Warnings: []string{"Test warning from a previous buildpack."},
			},
			warnings: []string{"Test warning about a conflicting file."},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: "bp1", BuildpackVersion: "v1", DurationMs: 1000, UserDurationMs: 100},
					{BuildpackID: "bp2", BuildpackVersion: "v2", DurationMs: 2000, UserDurationMs: 200},
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings: []string{
					"Test warning from a previous buildpack.",
					"Test warning about a conflicting file.",
				},
				CustomImage: false,
			},
		},
		{
			name: "warnings trim last",
			warnings: []string{
				"Test warning about a conflicting file.",
				strings.Repeat("x", maxMessageBytes),
			},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings: []string{
					"Test warning about a conflicting file.",
					strings.Repeat("x", 48662) + "...",
				},
				CustomImage: false,
			},
		},
		{
			name: "warnings trim last short",
			warnings: []string{"Test warning about a conflicting file.",
				strings.Repeat("x", 48662-4), // Four bytes shorter than the maximum which should leave exactly one character for the second warning.
				strings.Repeat("y", maxMessageBytes),
			},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings: []string{
					"Test warning about a conflicting file.",
					strings.Repeat("x", 48658),
					"y...",
				},
				CustomImage: false,
			},
		},
		{
			name: "warnings drop last short",
			warnings: []string{"Test warning about a conflicting file.",
				strings.Repeat("x", 48662-3), // Three bytes shorter than the maximum, which would leave 3 characters for the last warning so we drop it.
				strings.Repeat("y", maxMessageBytes),
			},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings: []string{
					"Test warning about a conflicting file.",
					strings.Repeat("x", 48659),
				},
				CustomImage: false,
			},
		},
		{
			name: "warnings drop last and trim",
			warnings: []string{"Test warning about a conflicting file.",
				strings.Repeat("x", maxMessageBytes),
				strings.Repeat("y", maxMessageBytes),
			},
			want: builderoutput.BuilderOutput{
				Metrics:  buildermetrics.NewBuilderMetrics(),
				Metadata: buildermetadata.NewBuilderMetadata(),
				Stats: []builderoutput.BuilderStat{
					{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
				},
				Warnings: []string{
					"Test warning about a conflicting file.",
					strings.Repeat("x", 48662) + "...",
				},
				CustomImage: false,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(buildermetrics.Reset)
			t.Cleanup(buildermetadata.Reset)
			tempDir, err := ioutil.TempDir("", "save-success-output-")
			if err != nil {
				t.Fatalf("TestSaveBuilderSuccessOutput creating temp dir: %v", err)
			}

			os.Setenv("BUILDER_OUTPUT", tempDir)
			defer func() {
				os.Unsetenv("BUILDER_OUTPUT")
			}()

			fname := filepath.Join(tempDir, builderOutputFilename)
			if tc.initial != nil {
				content, err := json.Marshal(tc.initial)
				if err != nil {
					t.Fatalf("Failed to marshal stats: %v", err)
				}
				if err := ioutil.WriteFile(fname, content, 0644); err != nil {
					t.Fatalf("TestSaveBuilderSuccessOutput writing %s: %v", fname, err)
				}
			}
			ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: buildpackID, Version: buildpackVersion}))

			if tc.addMetrics {
				buildermetrics.GlobalBuilderMetrics().GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)
			}
			ctx.stats.user = userDur
			ctx.warnings = tc.warnings
			if tc.addMetadata {
				buildermetadata.GlobalBuilderMetadata().SetValue(buildermetadata.IsUsingGenkit, "true")
			}
			for _, version := range tc.installedRuntimeVersions {
				ctx.AddInstalledRuntimeVersion(version)
			}
			if tc.webFramework != nil {
				ctx.MergeWebFramework(tc.webFramework)
			}

			ctx.saveSuccessOutput(dur)

			content, err := ioutil.ReadFile(fname)
			if err != nil {
				t.Fatalf("Failed to read %s: %v", fname, err)
			}
			got, err := builderoutput.FromJSON(content)
			if err != nil {
				t.Fatalf("Failed to unmarshal: %v", err)
			}

			if !cmp.Equal(got, tc.want, cmp.AllowUnexported(buildermetrics.BuilderMetrics{}, buildermetrics.Counter{}, buildererror.Error{}, buildermetadata.BuilderMetadata{})) {
				t.Errorf("%v: Expected stats do not match got %#v, want %#v", tc.name, got, tc.want)
				t.Errorf("saveBuilderSuccessOutput metrics proto: got: %v, want: %v", got.Metrics, tc.want.Metrics)
				t.Errorf("saveBuilderSuccessOutput firebase metadata proto: got: %v, want: %v", got.Metadata, tc.want.Metadata)
			}
		})
	}
}

func TestSaveSuccessOutputWebFrameworkFallback(t *testing.T) {
	dur := 30 * time.Second
	userDur := 5 * time.Second
	buildpackID, buildpackVersion := "my-id", "my-version"

	newWF := func() *builderoutput.WebFramework {
		return &builderoutput.WebFramework{
			Outcome:                builderoutput.WebFrameworkOutcomeAdapterActive,
			AdapterVersion:         "0.1.0",
			ServeMode:              builderoutput.WebFrameworkServeModeStandalone,
			PruneMode:              builderoutput.WebFrameworkPruneModeReportOnly,
			PruneResult:            builderoutput.WebFrameworkPruneResultDone,
			PruneRemovedBytes:      2048,
			PruneKeptBytes:         1024,
			PruneUntracedDataFiles: true,
		}
	}
	newBaseOutput := func(wf *builderoutput.WebFramework, warnings []string) builderoutput.BuilderOutput {
		bm := buildermetrics.NewBuilderMetrics()
		bm.GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)
		bmd := buildermetadata.NewBuilderMetadata()
		bmd.SetValue(buildermetadata.IsUsingGenkit, "true")
		return builderoutput.BuilderOutput{
			WebFramework: wf,
			Metrics:      bm,
			Metadata:     bmd,
			Stats: []builderoutput.BuilderStat{
				{BuildpackID: buildpackID, BuildpackVersion: buildpackVersion, DurationMs: dur.Milliseconds(), UserDurationMs: userDur.Milliseconds()},
			},
			Warnings: warnings,
		}
	}

	baseNoWarnings := newBaseOutput(nil, nil)
	baseNoWarningsBytes, err := baseNoWarnings.JSON()
	if err != nil {
		t.Fatalf("baseNoWarnings.JSON() failed: %v", err)
	}
	withWF := newBaseOutput(newWF(), nil)
	withWFBytes, err := withWF.JSON()
	if err != nil {
		t.Fatalf("withWF.JSON() failed: %v", err)
	}
	withWFEmptyWarnings := newBaseOutput(newWF(), []string{})
	withWFEmptyWarningsBytes, err := withWFEmptyWarnings.JSON()
	if err != nil {
		t.Fatalf("withWFEmptyWarnings.JSON() failed: %v", err)
	}
	if len(baseNoWarningsBytes) >= len(withWFEmptyWarningsBytes) {
		t.Fatalf("test setup invariant violated: len(baseNoWarnings)=%d >= len(withWFEmptyWarnings)=%d", len(baseNoWarningsBytes), len(withWFEmptyWarningsBytes))
	}

	testCases := []struct {
		name         string
		limit        int
		warnings     []string
		webFramework *builderoutput.WebFramework
		wantWritten  bool
		want         builderoutput.BuilderOutput
	}{
		{
			name:         "drops_web_framework_when_no_warnings",
			limit:        len(baseNoWarningsBytes),
			webFramework: newWF(),
			wantWritten:  true,
			want:         newBaseOutput(nil, nil),
		},
		{
			name:         "drops_warnings_then_drops_web_framework",
			limit:        len(baseNoWarningsBytes),
			warnings:     []string{"warning 1", "warning 2"},
			webFramework: newWF(),
			wantWritten:  true,
			want:         newBaseOutput(nil, []string{}),
		},
		{
			name:         "drops_warnings_and_keeps_web_framework_when_it_fits",
			limit:        len(withWFBytes),
			warnings:     []string{strings.Repeat("w", 100)},
			webFramework: newWF(),
			wantWritten:  true,
			want:         newBaseOutput(newWF(), []string{}),
		},
		{
			name:         "skips_write_when_still_over_limit_after_dropping_web_framework",
			limit:        len(baseNoWarningsBytes) - 10,
			webFramework: newWF(),
			wantWritten:  false,
		},
		{
			name:        "skips_write_when_over_limit_without_web_framework",
			limit:       len(baseNoWarningsBytes) - 10,
			wantWritten: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(buildermetrics.Reset)
			t.Cleanup(buildermetadata.Reset)
			oldMax := maxMessageBytes
			maxMessageBytes = tc.limit
			t.Cleanup(func() { maxMessageBytes = oldMax })

			tempDir := t.TempDir()
			t.Setenv("BUILDER_OUTPUT", tempDir)
			fname := filepath.Join(tempDir, builderOutputFilename)

			ctx := NewContext(WithBuildpackInfo(libcnb.BuildpackInfo{ID: buildpackID, Version: buildpackVersion}))
			ctx.stats.user = userDur
			ctx.warnings = append([]string(nil), tc.warnings...)
			buildermetrics.GlobalBuilderMetrics().GetCounter(buildermetrics.ArNpmCredsGenCounterID).Increment(3)
			buildermetadata.GlobalBuilderMetadata().SetValue(buildermetadata.IsUsingGenkit, "true")
			if tc.webFramework != nil {
				ctx.MergeWebFramework(tc.webFramework)
			}

			ctx.saveSuccessOutput(dur)

			content, err := os.ReadFile(fname)
			if !tc.wantWritten {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("os.ReadFile(%q) err = %v, want os.ErrNotExist (content=%q)", fname, err, content)
				}
				return
			}
			if err != nil {
				t.Fatalf("os.ReadFile(%q) failed: %v", fname, err)
			}
			if len(content) > tc.limit {
				t.Errorf("saveSuccessOutput() wrote %d bytes, want <= %d", len(content), tc.limit)
			}
			got, err := builderoutput.FromJSON(content)
			if err != nil {
				t.Fatalf("builderoutput.FromJSON(%s) failed: %v", content, err)
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(buildermetrics.BuilderMetrics{}, buildermetrics.Counter{}, buildererror.Error{}, buildermetadata.BuilderMetadata{})); diff != "" {
				t.Errorf("saveSuccessOutput() diff (-want +got):\n%s", diff)
			}
		})
	}
}
