// Package model holds the things an inference service keeps track of.
//
// A registry holds models, each with published versions; serving nodes hold slots
// of GPU memory; tenants send requests against a version and are billed for the
// tokens those requests move.
package model

import (
	"fmt"
	"time"
)

// Beijing is the zone the service's books are kept in.
//
// Timestamps that arrive as text are parsed with their own offset, so the value
// that comes out carries a zone of its own making rather than this one.
var Beijing = time.FixedZone("CST", 8*60*60)

// At builds an instant in the service's zone.
func At(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, Beijing)
}

// Stamp renders an instant the way the books print it.
func Stamp(t time.Time) string {
	return t.In(Beijing).Format("2006-01-02 15:04")
}

// ParseStamp reads an instant off the text a client sent.
func ParseStamp(text string) (time.Time, error) {
	return time.Parse(time.RFC3339, text)
}

// Precision is how a version's weights are stored.
type Precision string

// The precisions the registry knows.
const (
	// PrecisionBF16 is sixteen bit brain float.
	PrecisionBF16 Precision = "bf16"
	// PrecisionFP16 is sixteen bit float.
	PrecisionFP16 Precision = "fp16"
	// PrecisionInt8 is eight bit integer.
	PrecisionInt8 Precision = "int8"
	// PrecisionInt4 is four bit integer.
	PrecisionInt4 Precision = "int4"
)

// precisionLabels is what the books call each precision.
var precisionLabels = map[Precision]string{
	PrecisionBF16: "BF16",
	PrecisionFP16: "FP16",
	PrecisionInt8: "INT8 量化",
	PrecisionInt4: "INT4 量化",
}

// PrecisionLabel returns what the books call a precision.
func PrecisionLabel(precision Precision) string {
	if label, ok := precisionLabels[precision]; ok {
		return label
	}
	return string(precision)
}

// KnownPrecision reports whether a precision is one of ours.
func KnownPrecision(precision Precision) bool {
	_, ok := precisionLabels[precision]
	return ok
}

// BytesPerParam returns how many bytes one parameter takes at a precision,
// counted in eighths of a byte so integer arithmetic stays exact.
func BytesPerParam(precision Precision) int {
	switch precision {
	case PrecisionBF16, PrecisionFP16:
		return 16
	case PrecisionInt8:
		return 8
	case PrecisionInt4:
		return 4
	default:
		return 0
	}
}

// VersionState is where a published version stands.
type VersionState string

// The states a version can be in.
const (
	// VersionServing is a version that takes requests.
	VersionServing VersionState = "serving"
	// VersionCanary is a version that takes a share of requests.
	VersionCanary VersionState = "canary"
	// VersionRetired is a version that was taken out of service.
	VersionRetired VersionState = "retired"
)

// versionLabels is what the books call each version state.
var versionLabels = map[VersionState]string{
	VersionServing: "在线",
	VersionCanary:  "灰度",
	VersionRetired: "已下线",
}

// VersionStateLabel returns what the books call a version state.
func VersionStateLabel(state VersionState) string {
	if label, ok := versionLabels[state]; ok {
		return label
	}
	return string(state)
}

// KnownVersionState reports whether a version state is one of ours.
func KnownVersionState(state VersionState) bool {
	_, ok := versionLabels[state]
	return ok
}

// NodeState is where a serving node stands.
type NodeState string

// The states a node can be in.
const (
	// NodeReady is a node that takes slots.
	NodeReady NodeState = "ready"
	// NodeDraining is a node being emptied out.
	NodeDraining NodeState = "draining"
	// NodeDown is a node that is not answering.
	NodeDown NodeState = "down"
)

// nodeLabels is what the books call each node state.
var nodeLabels = map[NodeState]string{
	NodeReady:    "就绪",
	NodeDraining: "腾空中",
	NodeDown:     "离线",
}

// NodeStateLabel returns what the books call a node state.
func NodeStateLabel(state NodeState) string {
	if label, ok := nodeLabels[state]; ok {
		return label
	}
	return string(state)
}

// KnownNodeState reports whether a node state is one of ours.
func KnownNodeState(state NodeState) bool {
	_, ok := nodeLabels[state]
	return ok
}

// RequestState is where a request stands.
type RequestState string

// The states a request can be in.
const (
	// RequestQueued is a request waiting for a slot.
	RequestQueued RequestState = "queued"
	// RequestRunning is a request being answered.
	RequestRunning RequestState = "running"
	// RequestServed is a request that was answered.
	RequestServed RequestState = "served"
	// RequestRefused is a request that was turned away.
	RequestRefused RequestState = "refused"
)

// requestLabels is what the books call each request state.
var requestLabels = map[RequestState]string{
	RequestQueued:  "排队",
	RequestRunning: "推理中",
	RequestServed:  "已完成",
	RequestRefused: "已拒绝",
}

// RequestStateLabel returns what the books call a request state.
func RequestStateLabel(state RequestState) string {
	if label, ok := requestLabels[state]; ok {
		return label
	}
	return string(state)
}

// KnownRequestState reports whether a request state is one of ours.
func KnownRequestState(state RequestState) bool {
	_, ok := requestLabels[state]
	return ok
}

// The limits the service holds every request to.
const (
	// SlotGiB is how much GPU memory one serving slot takes.
	SlotGiB = 4
	// MaxNewTokens is the most tokens one request may be answered with.
	MaxNewTokens = 4096
	// QueueDepth is the most requests one node may have waiting.
	QueueDepth = 8
)

// Model is one model in the registry.
type Model struct {
	ID string `json:"id"`
	// Name is what the registry calls it.
	Name string `json:"name"`
	// Family is the line it belongs to.
	Family string `json:"family"`
	// ParamsB is how many parameters it has, in billions.
	ParamsB int `json:"params_b"`
	// Task is what it is for.
	Task string `json:"task"`
}

// Label returns the model the way the books print it.
func (m Model) Label() string {
	return fmt.Sprintf("%s %dB", m.Name, m.ParamsB)
}

// Version is one published version of a model.
type Version struct {
	ID string `json:"id"`
	// ModelID is the model it belongs to.
	ModelID string `json:"model_id"`
	// Tag is what the registry calls this version.
	Tag string `json:"tag"`
	// Precision is how its weights are stored.
	Precision Precision `json:"precision"`
	// ContextTokens is the longest prompt it will take.
	ContextTokens int `json:"context_tokens"`
	// State is where it stands.
	State VersionState `json:"state"`
	// PublishedAt is when it went up.
	PublishedAt time.Time `json:"published_at"`
}

// Serving reports whether the version takes requests.
func (v Version) Serving() bool {
	return v.State == VersionServing || v.State == VersionCanary
}

// WeightsGiB returns how much GPU memory the weights take, in whole gibibytes
// rounded up.
func (v Version) WeightsGiB(paramsB int) int {
	bits := BytesPerParam(v.Precision)
	if bits == 0 || paramsB <= 0 {
		return 0
	}
	// paramsB billions of parameters at bits/8 bytes each, in gibibytes.
	gib := paramsB * bits / 8
	if paramsB*bits%8 != 0 {
		gib++
	}
	return gib
}

// Node is one serving node.
type Node struct {
	ID string `json:"id"`
	// Name is what the fleet calls it.
	Name string `json:"name"`
	// Accelerator is what is in it.
	Accelerator string `json:"accelerator"`
	// MemoryGiB is how much GPU memory it has.
	MemoryGiB int `json:"memory_gib"`
	// UsedGiB is how much of that is taken.
	UsedGiB int `json:"used_gib"`
	// State is where it stands.
	State NodeState `json:"state"`
	// Zone is which hall it sits in.
	Zone string `json:"zone"`
}

// Ready reports whether the node takes slots.
func (n Node) Ready() bool {
	return n.State == NodeReady
}

// FreeGiB returns how much GPU memory is left on the node.
func (n Node) FreeGiB() int {
	free := n.MemoryGiB - n.UsedGiB
	if free < 0 {
		return 0
	}
	return free
}

// Slots returns how many more slots the node could take.
func (n Node) Slots() int {
	return n.FreeGiB() / SlotGiB
}

// UsedPercent returns how much of the node is taken, in whole percent.
func (n Node) UsedPercent() int {
	if n.MemoryGiB <= 0 {
		return 0
	}
	return n.UsedGiB * 100 / n.MemoryGiB
}

// Tenant is one caller the service bills.
type Tenant struct {
	ID string `json:"id"`
	// Name is what the books call it.
	Name string `json:"name"`
	// TokenAllowance is how many tokens it may move in a window.
	TokenAllowance int `json:"token_allowance"`
	// Tier is what it pays for.
	Tier string `json:"tier"`
}

// Request is one inference request.
type Request struct {
	ID string `json:"id"`
	// TenantID is who sent it.
	TenantID string `json:"tenant_id"`
	// VersionID is what it was sent against.
	VersionID string `json:"version_id"`
	// NodeID is the node that answered it, empty while nothing has.
	NodeID string `json:"node_id,omitempty"`
	// SentAt is when it arrived.
	SentAt time.Time `json:"sent_at"`
	// PromptTokens is how long the prompt is.
	PromptTokens int `json:"prompt_tokens"`
	// NewTokens is how many tokens were asked for.
	NewTokens int `json:"new_tokens"`
	// ServedTokens is how many were really produced.
	ServedTokens int `json:"served_tokens"`
	// State is where it stands.
	State RequestState `json:"state"`
	// Code is the code of the failure that turned it away, empty otherwise.
	Code string `json:"code,omitempty"`
}

// Open reports whether the request is still waiting on something.
func (r Request) Open() bool {
	return r.State == RequestQueued || r.State == RequestRunning
}

// TotalTokens returns how many tokens the request moved altogether.
func (r Request) TotalTokens() int {
	return r.PromptTokens + r.ServedTokens
}

// Complete reports whether the request produced everything it asked for.
func (r Request) Complete() bool {
	return r.State == RequestServed && r.ServedTokens >= r.NewTokens
}

// Clone hands back a copy of the request.
func (r Request) Clone() Request {
	return r
}
