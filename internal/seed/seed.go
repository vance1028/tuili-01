// Package seed loads the demo data set of one day at the inference service.
package seed

import (
	"time"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/store"
)

// The parts of the demo data set the tests name.
const (
	// RetiredVersionID is a version that was taken out of service.
	RetiredVersionID = "V-0006"
	// CanaryVersionID is a version taking a share of the traffic.
	CanaryVersionID = "V-0003"
	// ShortContextVersionID is the version with the shortest prompt window.
	ShortContextVersionID = "V-0005"
	// DrainingNodeID is a node being emptied out.
	DrainingNodeID = "N-03"
	// DownNodeID is a node that is not answering.
	DownNodeID = "N-05"
	// FullNodeID is a node with no room left for another slot.
	FullNodeID = "N-04"
	// SmallTenantID is the tenant with the smallest allowance.
	SmallTenantID = "T-004"
	// BigTenantID is the tenant with the largest allowance.
	BigTenantID = "T-001"
	// QueuedRequestID is a request still waiting for a slot.
	QueuedRequestID = "Q-00009"
	// RunningRequestID is a request being answered.
	RunningRequestID = "Q-00010"
	// RefusedRequestID is a request that was turned away.
	RefusedRequestID = "Q-00008"
)

// Now is the instant the demo data set stands on: 2026-08-16 14:30 Beijing.
func Now() time.Time {
	return model.At(2026, time.August, 16, 14, 30)
}

// day returns midnight of the day the demo data set stands on.
func day() time.Time {
	return model.At(2026, time.August, 16, 0, 0)
}

// models is the registry.
func models() []model.Model {
	return []model.Model{
		{ID: "M-01", Name: "长风", Family: "changfeng", ParamsB: 7, Task: "对话"},
		{ID: "M-02", Name: "长风-大", Family: "changfeng", ParamsB: 72, Task: "对话"},
		{ID: "M-03", Name: "墨笔", Family: "mobi", ParamsB: 14, Task: "代码"},
		{ID: "M-04", Name: "谛听", Family: "diting", ParamsB: 2, Task: "向量"},
	}
}

// versions is what the registry has published.
func versions() []model.Version {
	return []model.Version{
		{ID: "V-0001", ModelID: "M-01", Tag: "v1.4", Precision: model.PrecisionBF16,
			ContextTokens: 32768, State: model.VersionServing,
			PublishedAt: model.At(2026, time.July, 2, 10, 0)},
		{ID: "V-0002", ModelID: "M-01", Tag: "v1.4-int8", Precision: model.PrecisionInt8,
			ContextTokens: 32768, State: model.VersionServing,
			PublishedAt: model.At(2026, time.July, 18, 10, 0)},
		{ID: CanaryVersionID, ModelID: "M-02", Tag: "v2.0-rc3", Precision: model.PrecisionInt4,
			ContextTokens: 65536, State: model.VersionCanary,
			PublishedAt: model.At(2026, time.August, 9, 16, 0)},
		{ID: "V-0004", ModelID: "M-03", Tag: "v3.1", Precision: model.PrecisionFP16,
			ContextTokens: 16384, State: model.VersionServing,
			PublishedAt: model.At(2026, time.June, 24, 9, 0)},
		{ID: ShortContextVersionID, ModelID: "M-04", Tag: "v0.9", Precision: model.PrecisionInt8,
			ContextTokens: 512, State: model.VersionServing,
			PublishedAt: model.At(2026, time.May, 30, 9, 0)},
		{ID: RetiredVersionID, ModelID: "M-01", Tag: "v1.2", Precision: model.PrecisionBF16,
			ContextTokens: 8192, State: model.VersionRetired,
			PublishedAt: model.At(2026, time.April, 11, 9, 0)},
	}
}

// nodes is the serving fleet.
func nodes() []model.Node {
	return []model.Node{
		{ID: "N-01", Name: "甲一", Accelerator: "A800-80G", MemoryGiB: 80, UsedGiB: 32,
			State: model.NodeReady, Zone: "华东一区"},
		{ID: "N-02", Name: "甲二", Accelerator: "A800-80G", MemoryGiB: 80, UsedGiB: 48,
			State: model.NodeReady, Zone: "华东一区"},
		{ID: DrainingNodeID, Name: "乙一", Accelerator: "A800-40G", MemoryGiB: 40, UsedGiB: 16,
			State: model.NodeDraining, Zone: "华东二区"},
		{ID: FullNodeID, Name: "乙二", Accelerator: "A800-40G", MemoryGiB: 40, UsedGiB: 38,
			State: model.NodeReady, Zone: "华东二区"},
		{ID: DownNodeID, Name: "丙一", Accelerator: "H800-80G", MemoryGiB: 80, UsedGiB: 0,
			State: model.NodeDown, Zone: "华北一区"},
		{ID: "N-06", Name: "丙二", Accelerator: "H800-80G", MemoryGiB: 80, UsedGiB: 20,
			State: model.NodeReady, Zone: "华北一区"},
	}
}

// tenants is who the service bills.
func tenants() []model.Tenant {
	return []model.Tenant{
		{ID: BigTenantID, Name: "内部搜索", TokenAllowance: 200000, Tier: "内部"},
		{ID: "T-002", Name: "客服助手", TokenAllowance: 80000, Tier: "标准"},
		{ID: "T-003", Name: "代码补全", TokenAllowance: 50000, Tier: "标准"},
		{ID: SmallTenantID, Name: "试用租户", TokenAllowance: 4000, Tier: "试用"},
	}
}

// requestRow is one request of the demo data set.
type requestRow struct {
	tenant  string
	version string
	node    string
	hour    int
	minute  int
	prompt  int
	asked   int
	served  int
	state   model.RequestState
	code    string
}

// requests is the traffic of the day.
//
// The first eight are finished, Q-00009 is still queued and Q-00010 is running.
// Q-00001, Q-00004 and Q-00007 arrived exactly on the instant a billing window
// opens, which is the edge every window has to count.
func requests() []requestRow {
	return []requestRow{
		{tenant: BigTenantID, version: "V-0001", node: "N-01", hour: 9, minute: 0,
			prompt: 1200, asked: 400, served: 400, state: model.RequestServed},
		{tenant: "T-002", version: "V-0002", node: "N-02", hour: 9, minute: 24,
			prompt: 800, asked: 256, served: 256, state: model.RequestServed},
		{tenant: "T-003", version: "V-0004", node: "N-06", hour: 10, minute: 41,
			prompt: 2400, asked: 512, served: 512, state: model.RequestServed},
		{tenant: BigTenantID, version: CanaryVersionID, node: "N-01", hour: 11, minute: 0,
			prompt: 4096, asked: 1024, served: 1024, state: model.RequestServed},
		{tenant: "T-002", version: "V-0001", node: "N-02", hour: 11, minute: 52,
			prompt: 640, asked: 200, served: 200, state: model.RequestServed},
		{tenant: "T-003", version: "V-0004", node: "N-06", hour: 12, minute: 15,
			prompt: 3200, asked: 800, served: 320, state: model.RequestServed},
		{tenant: SmallTenantID, version: ShortContextVersionID, node: "N-01", hour: 13, minute: 0,
			prompt: 480, asked: 64, served: 64, state: model.RequestServed},
		{tenant: SmallTenantID, version: "V-0002", node: "", hour: 13, minute: 37,
			prompt: 900, asked: 512, served: 0, state: model.RequestRefused,
			code: string(errs.CodeQuotaSpent)},
		{tenant: "T-002", version: "V-0001", node: "", hour: 14, minute: 12,
			prompt: 1500, asked: 320, served: 0, state: model.RequestQueued},
		{tenant: BigTenantID, version: CanaryVersionID, node: "N-02", hour: 14, minute: 26,
			prompt: 2048, asked: 640, served: 128, state: model.RequestRunning},
	}
}

// Load puts the demo data set on the books.
func Load(st *store.Store) error {
	if st == nil {
		return errs.New(errs.CodeBadRequest, "seed: no store")
	}
	st.SetNow(Now())

	for _, one := range models() {
		if err := st.PutModel(one); err != nil {
			return errs.Wrap(errs.CodeBadRequest, err, "seed model %s", one.ID)
		}
	}
	for _, version := range versions() {
		if err := st.PutVersion(version); err != nil {
			return errs.Wrap(errs.CodeBadRequest, err, "seed version %s", version.ID)
		}
	}
	for _, node := range nodes() {
		if err := st.PutNode(node); err != nil {
			return errs.Wrap(errs.CodeBadRequest, err, "seed node %s", node.ID)
		}
	}
	for _, tenant := range tenants() {
		if err := st.PutTenant(tenant); err != nil {
			return errs.Wrap(errs.CodeBadRequest, err, "seed tenant %s", tenant.ID)
		}
	}

	for _, row := range requests() {
		// A request reaches the service as text, so its stamp is parsed the way a
		// client wrote it rather than built here.
		sentAt, err := model.ParseStamp(SentAtText(row.hour, row.minute))
		if err != nil {
			return errs.Wrap(errs.CodeBadRequest, err, "seed request stamp %02d:%02d",
				row.hour, row.minute)
		}
		request := model.Request{
			ID:           st.NextRequestID(),
			TenantID:     row.tenant,
			VersionID:    row.version,
			NodeID:       row.node,
			SentAt:       sentAt,
			PromptTokens: row.prompt,
			NewTokens:    row.asked,
			ServedTokens: row.served,
			State:        row.state,
			Code:         row.code,
		}
		if err := st.PutRequest(request); err != nil {
			return errs.Wrap(errs.CodeBadRequest, err, "seed request %s", request.ID)
		}
	}
	return nil
}

// SentAtText renders the instant a request arrived the way a client would have
// written it, offset and all.
//
// The value that comes back out of model.ParseStamp on this text stands for the
// same instant as the one on the books without being the same struct, which is what
// makes it worth testing with.
func SentAtText(hour, minute int) string {
	return day().Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute).
		Format(time.RFC3339)
}
