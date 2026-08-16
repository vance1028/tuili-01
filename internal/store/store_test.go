package store_test

import (
	"errors"
	"testing"

	"tuili/internal/errs"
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

func TestEmptyBooks(t *testing.T) {
	st := store.New(seed.Now())
	if got := len(st.ListModels()); got != 0 {
		t.Errorf("%d model(s) on fresh books", got)
	}
	if got := len(st.ListVersions(store.VersionFilter{})); got != 0 {
		t.Errorf("%d version(s) on fresh books", got)
	}
	if got := len(st.ListNodes(store.NodeFilter{})); got != 0 {
		t.Errorf("%d node(s) on fresh books", got)
	}
	if got := len(st.ListRequests(store.RequestFilter{})); got != 0 {
		t.Errorf("%d request(s) on fresh books", got)
	}
	if got := len(st.ListTenants()); got != 0 {
		t.Errorf("%d tenant(s) on fresh books", got)
	}
}

func TestNowAndSetNow(t *testing.T) {
	st := store.New(seed.Now())
	if !st.Now().Equal(seed.Now()) {
		t.Error("the books do not stand where they were started")
	}
	later := model.At(2026, 8, 16, 18, 45)
	st.SetNow(later)
	if !st.Now().Equal(later) {
		t.Errorf("the books stand at %s, want %s", model.Stamp(st.Now()), model.Stamp(later))
	}
}

func TestModelsAreSortedAndCopied(t *testing.T) {
	st := loaded(t)

	models := st.ListModels()
	if len(models) != 4 {
		t.Fatalf("%d model(s), want 4", len(models))
	}
	for i := 1; i < len(models); i++ {
		if models[i-1].ID >= models[i].ID {
			t.Errorf("the models came back out of order: %s before %s",
				models[i-1].ID, models[i].ID)
		}
	}
	models[0].Name = "meddled"
	if again := st.ListModels(); again[0].Name == "meddled" {
		t.Error("meddling with the returned slice changed the books")
	}
}

func TestModelRefusals(t *testing.T) {
	st := store.New(seed.Now())

	if err := st.PutModel(model.Model{Name: "no identifier"}); err == nil {
		t.Error("a model with no identifier went in the registry")
	}
	if _, err := st.Model("M-99"); !errors.Is(err, errs.ModelNotFound) {
		t.Errorf("a model nobody registered reported %v", err)
	}
}

func TestVersionFilters(t *testing.T) {
	st := loaded(t)

	cases := []struct {
		filter store.VersionFilter
		want   int
	}{
		{store.VersionFilter{}, 6},
		{store.VersionFilter{Serving: true}, 5},
		{store.VersionFilter{ModelID: "M-01"}, 3},
		{store.VersionFilter{ModelID: "M-04"}, 1},
		{store.VersionFilter{ModelID: "M-99"}, 0},
		{store.VersionFilter{State: model.VersionServing}, 4},
		{store.VersionFilter{State: model.VersionCanary}, 1},
		{store.VersionFilter{State: model.VersionRetired}, 1},
		{store.VersionFilter{Precision: model.PrecisionInt8}, 2},
		{store.VersionFilter{Precision: model.PrecisionBF16}, 2},
		{store.VersionFilter{Precision: model.PrecisionInt4}, 1},
		{store.VersionFilter{ModelID: "M-01", Serving: true}, 2},
	}
	for _, tc := range cases {
		if got := len(st.ListVersions(tc.filter)); got != tc.want {
			t.Errorf("%+v gave %d version(s), want %d", tc.filter, got, tc.want)
		}
	}
}

func TestVersionRefusals(t *testing.T) {
	st := loaded(t)

	if _, err := st.Version("V-9999"); !errors.Is(err, errs.VersionNotFound) {
		t.Errorf("a version nobody published reported %v", err)
	}
	bad := model.Version{ID: "V-0100", ModelID: "M-01", Precision: "fp8",
		ContextTokens: 1024, State: model.VersionServing}
	if err := st.PutVersion(bad); err == nil {
		t.Error("a version of a precision nobody knows went in the registry")
	}
	bad.Precision = model.PrecisionBF16
	bad.State = "shadow"
	if err := st.PutVersion(bad); err == nil {
		t.Error("a version in a state nobody knows went in the registry")
	}
	bad.State = model.VersionServing
	bad.ModelID = "M-99"
	if err := st.PutVersion(bad); !errors.Is(err, errs.ModelNotFound) {
		t.Errorf("a version of a model nobody registered reported %v", err)
	}
	bad.ID = ""
	if err := st.PutVersion(bad); err == nil {
		t.Error("a version with no identifier went in the registry")
	}
}

func TestSetVersionState(t *testing.T) {
	st := loaded(t)

	if err := st.SetVersionState("V-0001", model.VersionRetired); err != nil {
		t.Fatalf("retire V-0001: %v", err)
	}
	version, err := st.Version("V-0001")
	if err != nil {
		t.Fatalf("read V-0001: %v", err)
	}
	if version.State != model.VersionRetired || version.Serving() {
		t.Errorf("V-0001 = %+v after being retired", version)
	}
	if got := len(st.ListVersions(store.VersionFilter{Serving: true})); got != 4 {
		t.Errorf("%d version(s) take requests after retiring one, want 4", got)
	}
	if err := st.SetVersionState("V-9999", model.VersionServing); !errors.Is(err, errs.VersionNotFound) {
		t.Errorf("retiring a version nobody published reported %v", err)
	}
	if err := st.SetVersionState("V-0001", "shadow"); err == nil {
		t.Error("a version was moved to a state nobody knows")
	}
}

func TestNodeFilters(t *testing.T) {
	st := loaded(t)

	cases := []struct {
		filter store.NodeFilter
		want   int
	}{
		{store.NodeFilter{}, 6},
		{store.NodeFilter{Ready: true}, 4},
		{store.NodeFilter{State: model.NodeReady}, 4},
		{store.NodeFilter{State: model.NodeDraining}, 1},
		{store.NodeFilter{State: model.NodeDown}, 1},
		{store.NodeFilter{Zone: "华东一区"}, 2},
		{store.NodeFilter{Zone: "华北一区"}, 2},
		{store.NodeFilter{Zone: "nowhere"}, 0},
		{store.NodeFilter{Zone: "华东二区", Ready: true}, 1},
	}
	for _, tc := range cases {
		if got := len(st.ListNodes(tc.filter)); got != tc.want {
			t.Errorf("%+v gave %d node(s), want %d", tc.filter, got, tc.want)
		}
	}
}

func TestNodeRefusals(t *testing.T) {
	st := loaded(t)

	if _, err := st.Node("N-99"); !errors.Is(err, errs.NodeNotFound) {
		t.Errorf("a node nobody joined reported %v", err)
	}
	if err := st.PutNode(model.Node{ID: "N-10", MemoryGiB: 80, State: "warming"}); err == nil {
		t.Error("a node in a state nobody knows joined the fleet")
	}
	if err := st.PutNode(model.Node{MemoryGiB: 80, State: model.NodeReady}); err == nil {
		t.Error("a node with no identifier joined the fleet")
	}
	if err := st.SetNodeState("N-99", model.NodeReady); !errors.Is(err, errs.NodeNotFound) {
		t.Errorf("moving a node nobody joined reported %v", err)
	}
	if err := st.SetNodeState("N-01", "warming"); err == nil {
		t.Error("a node was moved to a state nobody knows")
	}
	if err := st.TakeMemory("N-99", 4); !errors.Is(err, errs.NodeNotFound) {
		t.Errorf("taking memory on a node nobody joined reported %v", err)
	}
}

func TestTakeAndGiveBackMemory(t *testing.T) {
	st := loaded(t)

	before, err := st.Node("N-01")
	if err != nil {
		t.Fatalf("read N-01: %v", err)
	}
	if err := st.TakeMemory("N-01", 8); err != nil {
		t.Fatalf("take 8 GiB on N-01: %v", err)
	}
	after, err := st.Node("N-01")
	if err != nil {
		t.Fatalf("read N-01: %v", err)
	}
	if after.UsedGiB != before.UsedGiB+8 {
		t.Errorf("N-01 uses %d GiB, want %d", after.UsedGiB, before.UsedGiB+8)
	}

	if err := st.FreeMemory("N-01", 8); err != nil {
		t.Fatalf("give 8 GiB back on N-01: %v", err)
	}
	back, err := st.Node("N-01")
	if err != nil {
		t.Fatalf("read N-01: %v", err)
	}
	if back.UsedGiB != before.UsedGiB {
		t.Errorf("N-01 uses %d GiB, want %d", back.UsedGiB, before.UsedGiB)
	}

	// More than the node has is refused.
	if err := st.TakeMemory("N-01", 1000); !errors.Is(err, errs.NoRoom) {
		t.Errorf("taking more memory than the node has reported %v", err)
	}
	// And so is nonsense.
	for _, gib := range []int{0, -8} {
		if err := st.TakeMemory("N-01", gib); !errors.Is(err, errs.BadRequest) {
			t.Errorf("taking %d GiB reported %v", gib, err)
		}
		if err := st.FreeMemory("N-01", gib); !errors.Is(err, errs.BadRequest) {
			t.Errorf("giving %d GiB back reported %v", gib, err)
		}
	}
	// Giving back more than was ever taken leaves the node empty rather than
	// negative.
	if err := st.FreeMemory("N-01", 1000); err != nil {
		t.Fatalf("give 1000 GiB back on N-01: %v", err)
	}
	empty, err := st.Node("N-01")
	if err != nil {
		t.Fatalf("read N-01: %v", err)
	}
	if empty.UsedGiB != 0 {
		t.Errorf("N-01 uses %d GiB after giving everything back, want 0", empty.UsedGiB)
	}
	if err := st.FreeMemory("N-99", 4); !errors.Is(err, errs.NodeNotFound) {
		t.Errorf("giving memory back on a node nobody joined reported %v", err)
	}
}

func TestTenants(t *testing.T) {
	st := loaded(t)

	tenants := st.ListTenants()
	if len(tenants) != 4 {
		t.Fatalf("%d tenant(s), want 4", len(tenants))
	}
	for i := 1; i < len(tenants); i++ {
		if tenants[i-1].ID >= tenants[i].ID {
			t.Errorf("the tenants came back out of order")
		}
	}
	if _, err := st.Tenant("T-999"); !errors.Is(err, errs.TenantNotFound) {
		t.Errorf("a tenant nobody signed up reported %v", err)
	}
	if err := st.PutTenant(model.Tenant{Name: "no identifier"}); err == nil {
		t.Error("a tenant with no identifier signed up")
	}
}

func TestRequestFilters(t *testing.T) {
	st := loaded(t)

	cases := []struct {
		filter store.RequestFilter
		want   int
	}{
		{store.RequestFilter{}, 10},
		{store.RequestFilter{Open: true}, 2},
		{store.RequestFilter{State: model.RequestServed}, 7},
		{store.RequestFilter{State: model.RequestRefused}, 1},
		{store.RequestFilter{State: model.RequestQueued}, 1},
		{store.RequestFilter{State: model.RequestRunning}, 1},
		{store.RequestFilter{TenantID: "T-001"}, 3},
		{store.RequestFilter{TenantID: "T-004"}, 2},
		{store.RequestFilter{TenantID: "T-999"}, 0},
		{store.RequestFilter{VersionID: "V-0001"}, 3},
		{store.RequestFilter{VersionID: "V-0005"}, 1},
		{store.RequestFilter{NodeID: "N-01"}, 3},
		{store.RequestFilter{NodeID: "N-06"}, 2},
		{store.RequestFilter{TenantID: "T-001", VersionID: "V-0003"}, 2},
	}
	for _, tc := range cases {
		if got := len(st.ListRequests(tc.filter)); got != tc.want {
			t.Errorf("%+v gave %d request(s), want %d", tc.filter, got, tc.want)
		}
	}
}

func TestRequestRefusals(t *testing.T) {
	st := loaded(t)

	if _, err := st.Request("Q-99999"); !errors.Is(err, errs.RequestNotFound) {
		t.Errorf("a request nobody filed reported %v", err)
	}
	base := model.Request{
		ID: st.NextRequestID(), TenantID: "T-001", VersionID: "V-0001",
		SentAt: st.Now(), PromptTokens: 10, NewTokens: 10, State: model.RequestQueued,
	}
	bad := base
	bad.TenantID = "T-999"
	if err := st.PutRequest(bad); !errors.Is(err, errs.TenantNotFound) {
		t.Errorf("a request from a tenant nobody signed up reported %v", err)
	}
	bad = base
	bad.VersionID = "V-9999"
	if err := st.PutRequest(bad); !errors.Is(err, errs.VersionNotFound) {
		t.Errorf("a request against a version nobody published reported %v", err)
	}
	bad = base
	bad.State = "streaming"
	if err := st.PutRequest(bad); err == nil {
		t.Error("a request in a state nobody knows went on the books")
	}
	bad = base
	bad.ID = ""
	if err := st.PutRequest(bad); err == nil {
		t.Error("a request with no identifier went on the books")
	}
	bad = base
	bad.NodeID = "N-99"
	if err := st.PutRequest(bad); !errors.Is(err, errs.NodeNotFound) {
		t.Errorf("a request answered by a node nobody joined reported %v", err)
	}
}

func TestRequestsAreCopied(t *testing.T) {
	st := loaded(t)

	requests := st.ListRequests(store.RequestFilter{})
	requests[0].ServedTokens = 99999
	again := st.ListRequests(store.RequestFilter{})
	if again[0].ServedTokens == 99999 {
		t.Error("meddling with the returned slice changed the books")
	}
}

func TestRunningNumbers(t *testing.T) {
	st := store.New(seed.Now())
	for _, want := range []string{"Q-00001", "Q-00002", "Q-00003"} {
		if got := st.NextRequestID(); got != want {
			t.Errorf("the next request is %q, want %q", got, want)
		}
	}
}

func TestRefusedRequestsCarryTheirCode(t *testing.T) {
	st := loaded(t)

	carrying := 0
	for _, request := range st.ListRequests(store.RequestFilter{}) {
		if request.Code == "" {
			continue
		}
		carrying++
		if request.State != model.RequestRefused {
			t.Errorf("%s is %s but carries the code %q",
				request.ID, request.State, request.Code)
		}
		if request.Code != string(errs.CodeQuotaSpent) {
			t.Errorf("%s carries the code %q, want %q",
				request.ID, request.Code, errs.CodeQuotaSpent)
		}
	}
	if carrying != 1 {
		t.Errorf("%d request(s) carry a code, want 1", carrying)
	}
}
