package api

import (
	"fmt"

	"tuili/internal/model"
	"tuili/internal/store"
)

// ModelView is one model the way the API hands it out.
type ModelView struct {
	ID string `json:"id"`
	// Name is what the registry calls it.
	Name string `json:"name"`
	// Family is the line it belongs to.
	Family string `json:"family"`
	// ParamsB is how many parameters it has, in billions.
	ParamsB int `json:"params_b"`
	// Task is what it is for.
	Task string `json:"task"`
	// Label is the model the way the books print it.
	Label string `json:"label"`
	// Versions is how many versions were published of it.
	Versions int `json:"versions"`
	// ServingVersions is how many of those take requests.
	ServingVersions int `json:"serving_versions"`
}

// modelView renders one model.
func (s *Server) modelView(one model.Model) ModelView {
	view := ModelView{
		ID:      one.ID,
		Name:    one.Name,
		Family:  one.Family,
		ParamsB: one.ParamsB,
		Task:    one.Task,
		Label:   one.Label(),
	}
	for _, version := range s.deps.Store.ListVersions(store.VersionFilter{ModelID: one.ID}) {
		view.Versions++
		if version.Serving() {
			view.ServingVersions++
		}
	}
	return view
}

// VersionView is one published version the way the API hands it out.
type VersionView struct {
	ID string `json:"id"`
	// ModelID is the model it belongs to.
	ModelID string `json:"model_id"`
	// ModelName is what the registry calls that model.
	ModelName string `json:"model_name,omitempty"`
	// Tag is what the registry calls this version.
	Tag string `json:"tag"`
	// Precision is how its weights are stored.
	Precision model.Precision `json:"precision"`
	// PrecisionLabel is what the books call that precision.
	PrecisionLabel string `json:"precision_label"`
	// ContextTokens is the longest prompt it will take.
	ContextTokens int `json:"context_tokens"`
	// State is where it stands.
	State model.VersionState `json:"state"`
	// StateLabel is what the books call that state.
	StateLabel string `json:"state_label"`
	// Serving reports whether it takes requests.
	Serving bool `json:"serving"`
	// WeightsGiB is how much GPU memory its weights take.
	WeightsGiB int `json:"weights_gib"`
	// PublishedAt is when it went up, the way the books print it.
	PublishedAt string `json:"published_at"`
}

// versionView renders one published version.
func (s *Server) versionView(version model.Version) VersionView {
	view := VersionView{
		ID:             version.ID,
		ModelID:        version.ModelID,
		Tag:            version.Tag,
		Precision:      version.Precision,
		PrecisionLabel: model.PrecisionLabel(version.Precision),
		ContextTokens:  version.ContextTokens,
		State:          version.State,
		StateLabel:     model.VersionStateLabel(version.State),
		Serving:        version.Serving(),
		PublishedAt:    model.Stamp(version.PublishedAt),
	}
	if one, err := s.deps.Store.Model(version.ModelID); err == nil {
		view.ModelName = one.Name
		view.WeightsGiB = version.WeightsGiB(one.ParamsB)
	}
	return view
}

// NodeView is one serving node the way the API hands it out.
type NodeView struct {
	ID string `json:"id"`
	// Name is what the fleet calls it.
	Name string `json:"name"`
	// Accelerator is what is in it.
	Accelerator string `json:"accelerator"`
	// Zone is which hall it sits in.
	Zone string `json:"zone"`
	// MemoryGiB is how much GPU memory it has.
	MemoryGiB int `json:"memory_gib"`
	// UsedGiB is how much of that is taken.
	UsedGiB int `json:"used_gib"`
	// FreeGiB is how much is left.
	FreeGiB int `json:"free_gib"`
	// UsedPercent is how much of it is taken, in whole percent.
	UsedPercent int `json:"used_percent"`
	// Slots is how many more slots it could take.
	Slots int `json:"slots"`
	// State is where it stands.
	State model.NodeState `json:"state"`
	// StateLabel is what the books call that state.
	StateLabel string `json:"state_label"`
	// Ready reports whether it takes slots.
	Ready bool `json:"ready"`
	// Health is the node the way the books print it.
	Health string `json:"health"`
}

// nodeView renders one serving node.
func nodeView(node model.Node) NodeView {
	return NodeView{
		ID:          node.ID,
		Name:        node.Name,
		Accelerator: node.Accelerator,
		Zone:        node.Zone,
		MemoryGiB:   node.MemoryGiB,
		UsedGiB:     node.UsedGiB,
		FreeGiB:     node.FreeGiB(),
		UsedPercent: node.UsedPercent(),
		Slots:       node.Slots(),
		State:       node.State,
		StateLabel:  model.NodeStateLabel(node.State),
		Ready:       node.Ready(),
		Health: fmt.Sprintf("%d/%dGiB %d%% %s",
			node.UsedGiB, node.MemoryGiB, node.UsedPercent(), model.NodeStateLabel(node.State)),
	}
}

// RequestView is one request the way the API hands it out.
type RequestView struct {
	ID string `json:"id"`
	// TenantID is who sent it.
	TenantID string `json:"tenant_id"`
	// TenantName is what the books call that tenant.
	TenantName string `json:"tenant_name,omitempty"`
	// VersionID is what it was sent against.
	VersionID string `json:"version_id"`
	// VersionTag is what the registry calls that version.
	VersionTag string `json:"version_tag,omitempty"`
	// NodeID is the node that answered it, empty while nothing has.
	NodeID string `json:"node_id,omitempty"`
	// SentAt is when it arrived, the way the books print it.
	SentAt string `json:"sent_at"`
	// PromptTokens is how long the prompt is.
	PromptTokens int `json:"prompt_tokens"`
	// NewTokens is how many tokens were asked for.
	NewTokens int `json:"new_tokens"`
	// ServedTokens is how many were really produced.
	ServedTokens int `json:"served_tokens"`
	// TotalTokens is how many it moved altogether.
	TotalTokens int `json:"total_tokens"`
	// State is where it stands.
	State model.RequestState `json:"state"`
	// StateLabel is what the books call that state.
	StateLabel string `json:"state_label"`
	// Open reports whether it is still waiting on something.
	Open bool `json:"open"`
	// Complete reports whether it produced everything it asked for.
	Complete bool `json:"complete"`
	// Code is the code of the failure that turned it away, empty otherwise.
	Code string `json:"code,omitempty"`
	// WindowLabel is the billing window it falls in, empty when none does.
	WindowLabel string `json:"window_label,omitempty"`
}

// requestView renders one request.
func (s *Server) requestView(request model.Request) RequestView {
	view := RequestView{
		ID:           request.ID,
		TenantID:     request.TenantID,
		VersionID:    request.VersionID,
		NodeID:       request.NodeID,
		SentAt:       model.Stamp(request.SentAt),
		PromptTokens: request.PromptTokens,
		NewTokens:    request.NewTokens,
		ServedTokens: request.ServedTokens,
		TotalTokens:  request.TotalTokens(),
		State:        request.State,
		StateLabel:   model.RequestStateLabel(request.State),
		Open:         request.Open(),
		Complete:     request.Complete(),
		Code:         request.Code,
	}
	if tenant, err := s.deps.Store.Tenant(request.TenantID); err == nil {
		view.TenantName = tenant.Name
	}
	if version, err := s.deps.Store.Version(request.VersionID); err == nil {
		view.VersionTag = version.Tag
	}

	// The billing window a request falls in is worked out the same way the books
	// do it, so a request that no window covers is left without one here too.
	day := s.deps.Window.Day()
	for _, w := range day {
		if w.Contains(request.SentAt) {
			view.WindowLabel = w.Label()
			break
		}
	}
	return view
}
