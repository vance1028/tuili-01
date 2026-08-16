package model_test

import (
	"testing"
	"time"

	"tuili/internal/model"
)

func TestAtAndStamp(t *testing.T) {
	at := model.At(2026, 8, 16, 9, 30)
	if got := model.Stamp(at); got != "2026-08-16 09:30" {
		t.Errorf("Stamp = %q, want 2026-08-16 09:30", got)
	}
	if got := at.Hour(); got != 9 {
		t.Errorf("the hour is %d, want 9", got)
	}
	if _, offset := at.Zone(); offset != 8*60*60 {
		t.Errorf("the offset is %d seconds, want %d", offset, 8*60*60)
	}
}

func TestParseStampStandsForTheSameInstant(t *testing.T) {
	built := model.At(2026, 8, 16, 9, 0)
	parsed, err := model.ParseStamp("2026-08-16T09:00:00+08:00")
	if err != nil {
		t.Fatalf("parse the stamp: %v", err)
	}

	// The same instant, written two ways.
	if !parsed.Equal(built) {
		t.Fatalf("%s does not stand for the same instant as %s",
			parsed.Format(time.RFC3339), built.Format(time.RFC3339))
	}
	// And still not the same struct.
	if parsed == built {
		t.Error("a parsed stamp came out as the very same struct as a built one")
	}
	if parsed.Location() == built.Location() {
		t.Error("a parsed stamp came out in the very same location as a built one")
	}
	if got := model.Stamp(parsed); got != "2026-08-16 09:00" {
		t.Errorf("the parsed stamp prints as %q", got)
	}
}

func TestParseStampRefusesNonsense(t *testing.T) {
	for _, text := range []string{"", "nonsense", "2026-08-16 09:00", "2026-13-40T00:00:00Z"} {
		if _, err := model.ParseStamp(text); err == nil {
			t.Errorf("%q was parsed as a stamp", text)
		}
	}
}

func TestPrecisions(t *testing.T) {
	want := []struct {
		precision model.Precision
		label     string
		bits      int
	}{
		{model.PrecisionBF16, "BF16", 16},
		{model.PrecisionFP16, "FP16", 16},
		{model.PrecisionInt8, "INT8 量化", 8},
		{model.PrecisionInt4, "INT4 量化", 4},
	}
	for _, tc := range want {
		if got := model.PrecisionLabel(tc.precision); got != tc.label {
			t.Errorf("PrecisionLabel(%q) = %q, want %q", tc.precision, got, tc.label)
		}
		if got := model.BytesPerParam(tc.precision); got != tc.bits {
			t.Errorf("BytesPerParam(%q) = %d, want %d", tc.precision, got, tc.bits)
		}
		if !model.KnownPrecision(tc.precision) {
			t.Errorf("%q is not a known precision", tc.precision)
		}
	}
	if model.KnownPrecision("fp8") {
		t.Error("fp8 passed as a precision")
	}
	if got := model.BytesPerParam("fp8"); got != 0 {
		t.Errorf("BytesPerParam of something unknown = %d", got)
	}
	if got := model.PrecisionLabel("fp8"); got != "fp8" {
		t.Errorf("PrecisionLabel of something unknown = %q", got)
	}
}

func TestVersionStatesAndLabels(t *testing.T) {
	want := map[model.VersionState]string{
		model.VersionServing: "在线",
		model.VersionCanary:  "灰度",
		model.VersionRetired: "已下线",
	}
	for state, label := range want {
		if got := model.VersionStateLabel(state); got != label {
			t.Errorf("VersionStateLabel(%q) = %q, want %q", state, got, label)
		}
		if !model.KnownVersionState(state) {
			t.Errorf("%q is not a known version state", state)
		}
	}
	if model.KnownVersionState("shadow") {
		t.Error("shadow passed as a version state")
	}

	serving := map[model.VersionState]bool{
		model.VersionServing: true,
		model.VersionCanary:  true,
		model.VersionRetired: false,
	}
	for state, takes := range serving {
		if got := (model.Version{State: state}).Serving(); got != takes {
			t.Errorf("a %q version Serving = %v, want %v", state, got, takes)
		}
	}
}

func TestNodeStatesAndLabels(t *testing.T) {
	want := map[model.NodeState]string{
		model.NodeReady:    "就绪",
		model.NodeDraining: "腾空中",
		model.NodeDown:     "离线",
	}
	for state, label := range want {
		if got := model.NodeStateLabel(state); got != label {
			t.Errorf("NodeStateLabel(%q) = %q, want %q", state, got, label)
		}
		if !model.KnownNodeState(state) {
			t.Errorf("%q is not a known node state", state)
		}
	}
	if model.KnownNodeState("warming") {
		t.Error("warming passed as a node state")
	}
}

func TestRequestStatesAndLabels(t *testing.T) {
	want := map[model.RequestState]string{
		model.RequestQueued:  "排队",
		model.RequestRunning: "推理中",
		model.RequestServed:  "已完成",
		model.RequestRefused: "已拒绝",
	}
	for state, label := range want {
		if got := model.RequestStateLabel(state); got != label {
			t.Errorf("RequestStateLabel(%q) = %q, want %q", state, got, label)
		}
		if !model.KnownRequestState(state) {
			t.Errorf("%q is not a known request state", state)
		}
	}
	if model.KnownRequestState("streaming") {
		t.Error("streaming passed as a request state")
	}
}

func TestVersionWeights(t *testing.T) {
	cases := []struct {
		precision model.Precision
		paramsB   int
		want      int
	}{
		{model.PrecisionBF16, 7, 14},
		{model.PrecisionFP16, 14, 28},
		{model.PrecisionInt8, 7, 7},
		{model.PrecisionInt4, 72, 36},
		{model.PrecisionInt8, 2, 2},
		{model.PrecisionBF16, 0, 0},
		{"fp8", 7, 0},
	}
	for _, tc := range cases {
		version := model.Version{Precision: tc.precision}
		if got := version.WeightsGiB(tc.paramsB); got != tc.want {
			t.Errorf("a %q %dB model takes %d GiB, want %d",
				tc.precision, tc.paramsB, got, tc.want)
		}
	}
}

func TestModelLabel(t *testing.T) {
	one := model.Model{ID: "M-01", Name: "长风", ParamsB: 7}
	if got, want := one.Label(), "长风 7B"; got != want {
		t.Errorf("Label = %q, want %q", got, want)
	}
}

func TestNodeMemory(t *testing.T) {
	cases := []struct {
		name    string
		node    model.Node
		ready   bool
		free    int
		slots   int
		percent int
	}{
		{"a node with room",
			model.Node{MemoryGiB: 80, UsedGiB: 32, State: model.NodeReady}, true, 48, 12, 40},
		{"a full node",
			model.Node{MemoryGiB: 40, UsedGiB: 38, State: model.NodeReady}, true, 2, 0, 95},
		{"an empty node",
			model.Node{MemoryGiB: 80, UsedGiB: 0, State: model.NodeDown}, false, 80, 20, 0},
		{"a node being emptied out",
			model.Node{MemoryGiB: 40, UsedGiB: 16, State: model.NodeDraining}, false, 24, 6, 40},
		{"a node the books over counted",
			model.Node{MemoryGiB: 40, UsedGiB: 48, State: model.NodeReady}, true, 0, 0, 120},
		{"a node with no memory at all",
			model.Node{State: model.NodeReady}, true, 0, 0, 0},
	}
	for _, tc := range cases {
		if got := tc.node.Ready(); got != tc.ready {
			t.Errorf("%s: Ready = %v, want %v", tc.name, got, tc.ready)
		}
		if got := tc.node.FreeGiB(); got != tc.free {
			t.Errorf("%s: FreeGiB = %d, want %d", tc.name, got, tc.free)
		}
		if got := tc.node.Slots(); got != tc.slots {
			t.Errorf("%s: Slots = %d, want %d", tc.name, got, tc.slots)
		}
		if got := tc.node.UsedPercent(); got != tc.percent {
			t.Errorf("%s: UsedPercent = %d, want %d", tc.name, got, tc.percent)
		}
	}
}

func TestRequestArithmetic(t *testing.T) {
	cases := []struct {
		name     string
		request  model.Request
		open     bool
		total    int
		complete bool
	}{
		{"a queued request",
			model.Request{PromptTokens: 100, NewTokens: 50, State: model.RequestQueued},
			true, 100, false},
		{"a running request",
			model.Request{PromptTokens: 100, NewTokens: 50, ServedTokens: 20, State: model.RequestRunning},
			true, 120, false},
		{"a request answered in full",
			model.Request{PromptTokens: 100, NewTokens: 50, ServedTokens: 50, State: model.RequestServed},
			false, 150, true},
		{"a request answered in part",
			model.Request{PromptTokens: 100, NewTokens: 50, ServedTokens: 20, State: model.RequestServed},
			false, 120, false},
		{"a refused request",
			model.Request{PromptTokens: 100, NewTokens: 50, State: model.RequestRefused},
			false, 100, false},
	}
	for _, tc := range cases {
		if got := tc.request.Open(); got != tc.open {
			t.Errorf("%s: Open = %v, want %v", tc.name, got, tc.open)
		}
		if got := tc.request.TotalTokens(); got != tc.total {
			t.Errorf("%s: TotalTokens = %d, want %d", tc.name, got, tc.total)
		}
		if got := tc.request.Complete(); got != tc.complete {
			t.Errorf("%s: Complete = %v, want %v", tc.name, got, tc.complete)
		}
	}
}

func TestRequestClone(t *testing.T) {
	original := model.Request{ID: "Q-00001", ServedTokens: 10}
	copied := original.Clone()
	copied.ServedTokens = 99
	if original.ServedTokens != 10 {
		t.Error("changing the copy changed the original")
	}
}

func TestLimits(t *testing.T) {
	if model.SlotGiB != 4 {
		t.Errorf("SlotGiB = %d, want 4", model.SlotGiB)
	}
	if model.MaxNewTokens != 4096 {
		t.Errorf("MaxNewTokens = %d, want 4096", model.MaxNewTokens)
	}
	if model.QueueDepth != 8 {
		t.Errorf("QueueDepth = %d, want 8", model.QueueDepth)
	}
}
