// Package report pulls the inference service's day together.
package report

import (
	"sort"

	"tuili/internal/model"
	"tuili/internal/quota"
	"tuili/internal/store"
	"tuili/internal/window"
)

// Service pulls the day together.
type Service struct {
	store  *store.Store
	quota  *quota.Service
	window *window.Service
}

// New builds a report service.
func New(st *store.Store, quotas *quota.Service, windows *window.Service) *Service {
	return &Service{store: st, quota: quotas, window: windows}
}

// Overview is the whole service in one line.
type Overview struct {
	// Now is the instant the books stand on, the way they print it.
	Now string `json:"now"`
	// Models is how many models are in the registry.
	Models int `json:"models"`
	// Versions is how many versions were published.
	Versions int `json:"versions"`
	// ServingVersions is how many of those take requests.
	ServingVersions int `json:"serving_versions"`
	// RetiredVersions is how many were taken out of service.
	RetiredVersions int `json:"retired_versions"`
	// Nodes is how many serving nodes joined the fleet.
	Nodes int `json:"nodes"`
	// ReadyNodes is how many of those take slots.
	ReadyNodes int `json:"ready_nodes"`
	// MemoryGiB is how much GPU memory the fleet has.
	MemoryGiB int `json:"memory_gib"`
	// UsedGiB is how much of that is taken.
	UsedGiB int `json:"used_gib"`
	// FreeSlots is how many more slots the ready nodes could take.
	FreeSlots int `json:"free_slots"`
	// Tenants is how many tenants are signed up.
	Tenants int `json:"tenants"`
	// Requests is how many requests are on the books.
	Requests int `json:"requests"`
	// OpenRequests is how many are still waiting on something.
	OpenRequests int `json:"open_requests"`
	// ServedRequests is how many were answered.
	ServedRequests int `json:"served_requests"`
	// RefusedRequests is how many were turned away.
	RefusedRequests int `json:"refused_requests"`
	// PromptTokens is how many prompt tokens the requests moved.
	PromptTokens int `json:"prompt_tokens"`
	// ServedTokens is how many produced tokens they moved.
	ServedTokens int `json:"served_tokens"`
	// Allowance is how many tokens the tenants may move between them.
	Allowance int `json:"allowance"`
	// Spent is how many they have moved.
	Spent int `json:"spent"`
	// BusyWindows is how many billing windows of the day had requests in them.
	BusyWindows int `json:"busy_windows"`
	// UncoveredRequests is how many requests fall outside every window of the day.
	UncoveredRequests int `json:"uncovered_requests"`
}

// TotalTokens returns how many tokens the service moved altogether.
func (o Overview) TotalTokens() int {
	return o.PromptTokens + o.ServedTokens
}

// UsedPercent returns how much of the fleet's memory is taken.
func (o Overview) UsedPercent() int {
	if o.MemoryGiB <= 0 {
		return 0
	}
	return o.UsedGiB * 100 / o.MemoryGiB
}

// Overview pulls the whole service together.
func (s *Service) Overview() Overview {
	overview := Overview{Now: model.Stamp(s.store.Now())}

	overview.Models = len(s.store.ListModels())
	for _, version := range s.store.ListVersions(store.VersionFilter{}) {
		overview.Versions++
		if version.Serving() {
			overview.ServingVersions++
		}
		if version.State == model.VersionRetired {
			overview.RetiredVersions++
		}
	}
	for _, node := range s.store.ListNodes(store.NodeFilter{}) {
		overview.Nodes++
		overview.MemoryGiB += node.MemoryGiB
		overview.UsedGiB += node.UsedGiB
		if node.Ready() {
			overview.ReadyNodes++
			overview.FreeSlots += node.Slots()
		}
	}
	overview.Tenants = len(s.store.ListTenants())

	for _, request := range s.store.ListRequests(store.RequestFilter{}) {
		overview.Requests++
		overview.PromptTokens += request.PromptTokens
		overview.ServedTokens += request.ServedTokens
		switch {
		case request.Open():
			overview.OpenRequests++
		case request.State == model.RequestServed:
			overview.ServedRequests++
		case request.State == model.RequestRefused:
			overview.RefusedRequests++
		}
	}

	totals := s.quota.Totals()
	overview.Allowance = totals.Allowance
	overview.Spent = totals.Spent

	day := s.window.Totals()
	overview.BusyWindows = day.Busy
	overview.UncoveredRequests = day.Uncovered
	return overview
}

// VersionRow is how much traffic one published version took.
type VersionRow struct {
	VersionID string `json:"version_id"`
	// ModelID is the model it belongs to.
	ModelID string `json:"model_id"`
	// ModelName is what the registry calls that model.
	ModelName string `json:"model_name"`
	// Tag is what the registry calls this version.
	Tag string `json:"tag"`
	// PrecisionLabel is what the books call its precision.
	PrecisionLabel string `json:"precision_label"`
	// StateLabel is what the books call its state.
	StateLabel string `json:"state_label"`
	// ContextTokens is the longest prompt it will take.
	ContextTokens int `json:"context_tokens"`
	// WeightsGiB is how much GPU memory its weights take.
	WeightsGiB int `json:"weights_gib"`
	// Requests is how many requests went to it.
	Requests int `json:"requests"`
	// Served is how many of those were answered.
	Served int `json:"served"`
	// PromptTokens is how many prompt tokens it took.
	PromptTokens int `json:"prompt_tokens"`
	// ServedTokens is how many it produced.
	ServedTokens int `json:"served_tokens"`
}

// Versions works out the traffic of every published version, by identifier.
func (s *Service) Versions() []VersionRow {
	versions := s.store.ListVersions(store.VersionFilter{})
	out := make([]VersionRow, 0, len(versions))
	for _, version := range versions {
		row := VersionRow{
			VersionID:      version.ID,
			ModelID:        version.ModelID,
			Tag:            version.Tag,
			PrecisionLabel: model.PrecisionLabel(version.Precision),
			StateLabel:     model.VersionStateLabel(version.State),
			ContextTokens:  version.ContextTokens,
		}
		if one, err := s.store.Model(version.ModelID); err == nil {
			row.ModelName = one.Name
			row.WeightsGiB = version.WeightsGiB(one.ParamsB)
		}
		for _, request := range s.store.ListRequests(store.RequestFilter{VersionID: version.ID}) {
			row.Requests++
			row.PromptTokens += request.PromptTokens
			row.ServedTokens += request.ServedTokens
			if request.State == model.RequestServed {
				row.Served++
			}
		}
		out = append(out, row)
	}
	return out
}

// NodeRow is how much work one serving node took.
type NodeRow struct {
	NodeID string `json:"node_id"`
	// Name is what the fleet calls it.
	Name string `json:"name"`
	// Zone is which hall it sits in.
	Zone string `json:"zone"`
	// StateLabel is what the books call its state.
	StateLabel string `json:"state_label"`
	// MemoryGiB is how much GPU memory it has.
	MemoryGiB int `json:"memory_gib"`
	// UsedGiB is how much of that is taken.
	UsedGiB int `json:"used_gib"`
	// UsedPercent is how much of it is taken, in whole percent.
	UsedPercent int `json:"used_percent"`
	// Slots is how many more slots it could take.
	Slots int `json:"slots"`
	// Requests is how many requests it answered.
	Requests int `json:"requests"`
	// ServedTokens is how many tokens it produced.
	ServedTokens int `json:"served_tokens"`
}

// Nodes works out the work of every serving node, by identifier.
func (s *Service) Nodes() []NodeRow {
	nodes := s.store.ListNodes(store.NodeFilter{})
	out := make([]NodeRow, 0, len(nodes))
	for _, node := range nodes {
		row := NodeRow{
			NodeID:      node.ID,
			Name:        node.Name,
			Zone:        node.Zone,
			StateLabel:  model.NodeStateLabel(node.State),
			MemoryGiB:   node.MemoryGiB,
			UsedGiB:     node.UsedGiB,
			UsedPercent: node.UsedPercent(),
			Slots:       node.Slots(),
		}
		for _, request := range s.store.ListRequests(store.RequestFilter{NodeID: node.ID}) {
			row.Requests++
			row.ServedTokens += request.ServedTokens
		}
		out = append(out, row)
	}
	return out
}

// ZoneRow is how much of the fleet sits in one hall.
type ZoneRow struct {
	Zone string `json:"zone"`
	// Nodes is how many nodes sit in it.
	Nodes int `json:"nodes"`
	// ReadyNodes is how many of those take slots.
	ReadyNodes int `json:"ready_nodes"`
	// MemoryGiB is how much GPU memory they have between them.
	MemoryGiB int `json:"memory_gib"`
	// UsedGiB is how much of that is taken.
	UsedGiB int `json:"used_gib"`
	// Slots is how many more slots the ready ones could take.
	Slots int `json:"slots"`
}

// Zones works out the fleet per hall, by name.
func (s *Service) Zones() []ZoneRow {
	rows := map[string]*ZoneRow{}
	for _, node := range s.store.ListNodes(store.NodeFilter{}) {
		row, ok := rows[node.Zone]
		if !ok {
			row = &ZoneRow{Zone: node.Zone}
			rows[node.Zone] = row
		}
		row.Nodes++
		row.MemoryGiB += node.MemoryGiB
		row.UsedGiB += node.UsedGiB
		if node.Ready() {
			row.ReadyNodes++
			row.Slots += node.Slots()
		}
	}
	out := make([]ZoneRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Zone < out[j].Zone })
	return out
}

// CodeRow is how often one failure code turned a request away.
type CodeRow struct {
	Code string `json:"code"`
	// Requests is how many requests carry it.
	Requests int `json:"requests"`
}

// Codes counts the refusals up per code, most often first then by code.
func (s *Service) Codes() []CodeRow {
	counts := map[string]int{}
	for _, request := range s.store.ListRequests(store.RequestFilter{State: model.RequestRefused}) {
		code := request.Code
		if code == "" {
			code = "UNSPECIFIED"
		}
		counts[code]++
	}
	out := make([]CodeRow, 0, len(counts))
	for code, requests := range counts {
		out = append(out, CodeRow{Code: code, Requests: requests})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests > out[j].Requests
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// Tenants hands on what every tenant has used.
func (s *Service) Tenants() []quota.Row {
	return s.quota.Rows()
}

// Windows hands on what every busy billing window moved.
func (s *Service) Windows() []window.Bucket {
	return s.window.Buckets()
}

// Day hands on the whole day's billing totals.
func (s *Service) Day() window.Totals {
	return s.window.Totals()
}
