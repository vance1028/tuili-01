package seed_test

import (
	"testing"

	"tuili/internal/model"
	"tuili/internal/seed"
	"tuili/internal/store"
)

// loaded builds books with the demo data set on them.
func loaded(t *testing.T) *store.Store {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	return st
}

func TestLoadRefusesNoStore(t *testing.T) {
	if err := seed.Load(nil); err == nil {
		t.Error("the demo data set loaded onto nothing at all")
	}
}

func TestLoadSetsTheInstant(t *testing.T) {
	st := loaded(t)
	if got := model.Stamp(st.Now()); got != "2026-08-16 14:30" {
		t.Errorf("the books stand at %q, want 2026-08-16 14:30", got)
	}
	if !st.Now().Equal(seed.Now()) {
		t.Error("the books do not stand on the demo instant")
	}
}

func TestLoadIsRepeatable(t *testing.T) {
	first := loaded(t)
	second := loaded(t)

	firstRequests := first.ListRequests(store.RequestFilter{})
	secondRequests := second.ListRequests(store.RequestFilter{})
	if len(firstRequests) != len(secondRequests) {
		t.Fatalf("two loads gave %d and %d request(s)",
			len(firstRequests), len(secondRequests))
	}
	for i := range firstRequests {
		if firstRequests[i].ID != secondRequests[i].ID {
			t.Errorf("request %d differs between loads: %s vs %s",
				i, firstRequests[i].ID, secondRequests[i].ID)
		}
		if !firstRequests[i].SentAt.Equal(secondRequests[i].SentAt) {
			t.Errorf("%s arrived at different instants between loads", firstRequests[i].ID)
		}
	}
}

func TestLoadModelsAndVersions(t *testing.T) {
	st := loaded(t)

	models := st.ListModels()
	if len(models) != 4 {
		t.Fatalf("%d model(s), want 4", len(models))
	}
	versions := st.ListVersions(store.VersionFilter{})
	if len(versions) != 6 {
		t.Fatalf("%d version(s), want 6", len(versions))
	}

	serving := st.ListVersions(store.VersionFilter{Serving: true})
	if len(serving) != 5 {
		t.Errorf("%d version(s) take requests, want 5", len(serving))
	}
	retired, err := st.Version(seed.RetiredVersionID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.RetiredVersionID, err)
	}
	if retired.State != model.VersionRetired || retired.Serving() {
		t.Errorf("%s = %+v, want a retired version", retired.ID, retired)
	}
	canary, err := st.Version(seed.CanaryVersionID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.CanaryVersionID, err)
	}
	if canary.State != model.VersionCanary || !canary.Serving() {
		t.Errorf("%s = %+v, want a canary version", canary.ID, canary)
	}
	short, err := st.Version(seed.ShortContextVersionID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.ShortContextVersionID, err)
	}
	if short.ContextTokens != 512 {
		t.Errorf("%s takes %d token(s), want 512", short.ID, short.ContextTokens)
	}
}

func TestLoadNodes(t *testing.T) {
	st := loaded(t)

	nodes := st.ListNodes(store.NodeFilter{})
	if len(nodes) != 6 {
		t.Fatalf("%d node(s), want 6", len(nodes))
	}
	ready := st.ListNodes(store.NodeFilter{Ready: true})
	if len(ready) != 4 {
		t.Errorf("%d node(s) take slots, want 4", len(ready))
	}

	draining, err := st.Node(seed.DrainingNodeID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.DrainingNodeID, err)
	}
	if draining.State != model.NodeDraining || draining.Ready() {
		t.Errorf("%s = %+v, want a node being emptied out", draining.ID, draining)
	}
	down, err := st.Node(seed.DownNodeID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.DownNodeID, err)
	}
	if down.State != model.NodeDown || down.Ready() {
		t.Errorf("%s = %+v, want a node that is not answering", down.ID, down)
	}
	full, err := st.Node(seed.FullNodeID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.FullNodeID, err)
	}
	if full.Slots() != 0 {
		t.Errorf("%s has %d slot(s) left, want none", full.ID, full.Slots())
	}
	if !full.Ready() {
		t.Errorf("%s is not ready, and the full node has to be", full.ID)
	}

	memory, used, slots := 0, 0, 0
	for _, node := range nodes {
		memory += node.MemoryGiB
		used += node.UsedGiB
		if node.Ready() {
			slots += node.Slots()
		}
	}
	if memory != 400 || used != 154 {
		t.Errorf("the fleet holds %d GiB with %d used, want 400 and 154", memory, used)
	}
	if slots != 35 {
		t.Errorf("the ready nodes have %d free slot(s), want 35", slots)
	}
}

func TestLoadTenants(t *testing.T) {
	st := loaded(t)

	tenants := st.ListTenants()
	if len(tenants) != 4 {
		t.Fatalf("%d tenant(s), want 4", len(tenants))
	}
	allowance := 0
	for _, tenant := range tenants {
		allowance += tenant.TokenAllowance
	}
	if allowance != 334000 {
		t.Errorf("the tenants may move %d token(s), want 334000", allowance)
	}

	small, err := st.Tenant(seed.SmallTenantID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.SmallTenantID, err)
	}
	if small.TokenAllowance != 4000 {
		t.Errorf("%s may move %d token(s), want 4000", small.ID, small.TokenAllowance)
	}
	big, err := st.Tenant(seed.BigTenantID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.BigTenantID, err)
	}
	if big.TokenAllowance != 200000 {
		t.Errorf("%s may move %d token(s), want 200000", big.ID, big.TokenAllowance)
	}
}

func TestLoadRequests(t *testing.T) {
	st := loaded(t)

	requests := st.ListRequests(store.RequestFilter{})
	if len(requests) != 10 {
		t.Fatalf("%d request(s), want 10", len(requests))
	}
	if requests[0].ID != "Q-00001" || requests[9].ID != "Q-00010" {
		t.Errorf("the requests run %s..%s, want Q-00001..Q-00010",
			requests[0].ID, requests[9].ID)
	}

	served, open, refused := 0, 0, 0
	prompt, produced := 0, 0
	for _, request := range requests {
		prompt += request.PromptTokens
		produced += request.ServedTokens
		switch request.State {
		case model.RequestServed:
			served++
		case model.RequestRefused:
			refused++
		default:
			open++
		}
	}
	if served != 7 || open != 2 || refused != 1 {
		t.Errorf("%d served, %d open, %d refused; want 7, 2, 1", served, open, refused)
	}
	if prompt != 17264 || produced != 2904 {
		t.Errorf("the requests moved %d prompt and %d produced token(s), want 17264 and 2904",
			prompt, produced)
	}

	queued, err := st.Request(seed.QueuedRequestID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.QueuedRequestID, err)
	}
	if queued.State != model.RequestQueued || !queued.Open() {
		t.Errorf("%s = %+v, want a queued request", queued.ID, queued)
	}
	running, err := st.Request(seed.RunningRequestID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.RunningRequestID, err)
	}
	if running.State != model.RequestRunning || !running.Open() {
		t.Errorf("%s = %+v, want a running request", running.ID, running)
	}
	turned, err := st.Request(seed.RefusedRequestID)
	if err != nil {
		t.Fatalf("read %s: %v", seed.RefusedRequestID, err)
	}
	if turned.State != model.RequestRefused || turned.Code == "" {
		t.Errorf("%s = %+v, want a refused request with a code", turned.ID, turned)
	}
}

func TestLoadPutsSomeRequestsExactlyOnAWindowEdge(t *testing.T) {
	st := loaded(t)

	// These three arrived on the very instant a billing window opens, and their
	// stamps came in as text rather than being built here.
	edges := map[string]string{
		"Q-00001": "2026-08-16 09:00",
		"Q-00004": "2026-08-16 11:00",
		"Q-00007": "2026-08-16 13:00",
	}
	for id, stamp := range edges {
		request, err := st.Request(id)
		if err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		if got := model.Stamp(request.SentAt); got != stamp {
			t.Errorf("%s arrived at %q, want %q", id, got, stamp)
		}
		if request.SentAt.Minute() != 0 || request.SentAt.Second() != 0 {
			t.Errorf("%s did not arrive on the hour: %s", id, model.Stamp(request.SentAt))
		}
		built := model.At(2026, 8, 16, request.SentAt.In(model.Beijing).Hour(), 0)
		if !request.SentAt.Equal(built) {
			t.Errorf("%s does not stand for the same instant as the window edge", id)
		}
		if request.SentAt == built {
			t.Errorf("%s came out as the very same struct as the window edge, "+
				"so it would match even without Equal", id)
		}
	}
}

func TestSentAtText(t *testing.T) {
	got := seed.SentAtText(9, 0)
	if got != "2026-08-16T09:00:00+08:00" {
		t.Errorf("SentAtText(9, 0) = %q", got)
	}
	parsed, err := model.ParseStamp(got)
	if err != nil {
		t.Fatalf("parse %q: %v", got, err)
	}
	if !parsed.Equal(model.At(2026, 8, 16, 9, 0)) {
		t.Error("the text does not stand for the instant it says")
	}
}
