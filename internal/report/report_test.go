package report_test

import (
	"testing"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/quota"
	"tuili/internal/report"
	"tuili/internal/seed"
	"tuili/internal/store"
	"tuili/internal/window"
)

// newReport builds a report service on the demo data set.
func newReport(t *testing.T) (*report.Service, *store.Store) {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	quotas := quota.New(st)
	quotas.LoadFromBooks()
	return report.New(st, quotas, window.NewService(st)), st
}

func TestOverviewOfTheDemoDataSet(t *testing.T) {
	service, _ := newReport(t)

	o := service.Overview()
	want := map[string][2]int{
		"models":           {o.Models, 4},
		"versions":         {o.Versions, 6},
		"serving_versions": {o.ServingVersions, 5},
		"retired_versions": {o.RetiredVersions, 1},
		"nodes":            {o.Nodes, 6},
		"ready_nodes":      {o.ReadyNodes, 4},
		"memory_gib":       {o.MemoryGiB, 400},
		"used_gib":         {o.UsedGiB, 154},
		"free_slots":       {o.FreeSlots, 35},
		"tenants":          {o.Tenants, 4},
		"requests":         {o.Requests, 10},
		"open_requests":    {o.OpenRequests, 2},
		"served_requests":  {o.ServedRequests, 7},
		"refused_requests": {o.RefusedRequests, 1},
		"prompt_tokens":    {o.PromptTokens, 17264},
		"served_tokens":    {o.ServedTokens, 2904},
		"total_tokens":     {o.TotalTokens(), 20168},
		"allowance":        {o.Allowance, 334000},
		"spent":            {o.Spent, 20168},
		"memory_percent":   {o.UsedPercent(), 38},
		"busy_windows":     {o.BusyWindows, 6},
		"uncovered":        {o.UncoveredRequests, 0},
	}
	for name, pair := range want {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
	if o.Now != model.Stamp(seed.Now()) {
		t.Errorf("the overview stands at %q, want %q", o.Now, model.Stamp(seed.Now()))
	}
}

func TestOverviewOfEmptyBooks(t *testing.T) {
	st := store.New(seed.Now())
	service := report.New(st, quota.New(st), window.NewService(st))

	o := service.Overview()
	if o.Models != 0 || o.Nodes != 0 || o.Requests != 0 || o.Tenants != 0 {
		t.Errorf("empty books came back with %+v", o)
	}
	if got := o.UsedPercent(); got != 0 {
		t.Errorf("UsedPercent of nothing = %d", got)
	}
	if got := o.TotalTokens(); got != 0 {
		t.Errorf("TotalTokens of nothing = %d", got)
	}
	if got := len(service.Versions()); got != 0 {
		t.Errorf("%d version row(s) on empty books", got)
	}
	if got := len(service.Nodes()); got != 0 {
		t.Errorf("%d node row(s) on empty books", got)
	}
	if got := len(service.Zones()); got != 0 {
		t.Errorf("%d zone row(s) on empty books", got)
	}
	if got := len(service.Tenants()); got != 0 {
		t.Errorf("%d tenant row(s) on empty books", got)
	}
}

func TestVersionRows(t *testing.T) {
	service, _ := newReport(t)

	rows := service.Versions()
	if len(rows) != 6 {
		t.Fatalf("%d version row(s), want 6", len(rows))
	}

	want := []struct {
		id        string
		precision string
		context   int
		state     string
		weights   int
		requests  int
		served    int
		tokens    int
	}{
		{"V-0001", "BF16", 32768, "在线", 14, 3, 2, 600},
		{"V-0002", "INT8 量化", 32768, "在线", 7, 2, 1, 256},
		{"V-0003", "INT4 量化", 65536, "灰度", 36, 2, 1, 1152},
		{"V-0004", "FP16", 16384, "在线", 28, 2, 2, 832},
		{"V-0005", "INT8 量化", 512, "在线", 2, 1, 1, 64},
		{"V-0006", "BF16", 8192, "已下线", 14, 0, 0, 0},
	}
	for i, tc := range want {
		row := rows[i]
		if row.VersionID != tc.id {
			t.Errorf("row %d is about %s, want %s", i, row.VersionID, tc.id)
			continue
		}
		if row.PrecisionLabel != tc.precision || row.StateLabel != tc.state {
			t.Errorf("%s = %q / %q, want %q / %q",
				tc.id, row.PrecisionLabel, row.StateLabel, tc.precision, tc.state)
		}
		if row.ContextTokens != tc.context || row.WeightsGiB != tc.weights {
			t.Errorf("%s = %d context / %d GiB, want %d / %d",
				tc.id, row.ContextTokens, row.WeightsGiB, tc.context, tc.weights)
		}
		if row.Requests != tc.requests || row.Served != tc.served || row.ServedTokens != tc.tokens {
			t.Errorf("%s = %d request(s) / %d served / %d token(s), want %d / %d / %d",
				tc.id, row.Requests, row.Served, row.ServedTokens,
				tc.requests, tc.served, tc.tokens)
		}
		if row.ModelName == "" {
			t.Errorf("%s names no model", tc.id)
		}
	}
}

func TestNodeRows(t *testing.T) {
	service, _ := newReport(t)

	rows := service.Nodes()
	if len(rows) != 6 {
		t.Fatalf("%d node row(s), want 6", len(rows))
	}

	want := []struct {
		id       string
		state    string
		memory   int
		used     int
		percent  int
		slots    int
		requests int
		tokens   int
	}{
		{"N-01", "就绪", 80, 32, 40, 12, 3, 1488},
		{"N-02", "就绪", 80, 48, 60, 8, 3, 584},
		{"N-03", "腾空中", 40, 16, 40, 6, 0, 0},
		{"N-04", "就绪", 40, 38, 95, 0, 0, 0},
		{"N-05", "离线", 80, 0, 0, 20, 0, 0},
		{"N-06", "就绪", 80, 20, 25, 15, 2, 832},
	}
	for i, tc := range want {
		row := rows[i]
		if row.NodeID != tc.id {
			t.Errorf("row %d is about %s, want %s", i, row.NodeID, tc.id)
			continue
		}
		if row.StateLabel != tc.state {
			t.Errorf("%s is %q, want %q", tc.id, row.StateLabel, tc.state)
		}
		if row.MemoryGiB != tc.memory || row.UsedGiB != tc.used || row.UsedPercent != tc.percent {
			t.Errorf("%s = %d GiB / %d used / %d%%, want %d / %d / %d",
				tc.id, row.MemoryGiB, row.UsedGiB, row.UsedPercent,
				tc.memory, tc.used, tc.percent)
		}
		if row.Slots != tc.slots {
			t.Errorf("%s has %d free slot(s), want %d", tc.id, row.Slots, tc.slots)
		}
		if row.Requests != tc.requests || row.ServedTokens != tc.tokens {
			t.Errorf("%s = %d request(s) / %d token(s), want %d / %d",
				tc.id, row.Requests, row.ServedTokens, tc.requests, tc.tokens)
		}
		if row.Zone == "" || row.Name == "" {
			t.Errorf("%s has no name or zone: %+v", tc.id, row)
		}
	}
}

func TestZoneRows(t *testing.T) {
	service, _ := newReport(t)

	rows := service.Zones()
	if len(rows) != 3 {
		t.Fatalf("%d zone row(s), want 3", len(rows))
	}
	want := []struct {
		zone   string
		nodes  int
		ready  int
		memory int
		used   int
		slots  int
	}{
		{"华东一区", 2, 2, 160, 80, 20},
		{"华东二区", 2, 1, 80, 54, 0},
		{"华北一区", 2, 1, 160, 20, 15},
	}
	for i, tc := range want {
		row := rows[i]
		if row.Zone != tc.zone {
			t.Errorf("row %d is about %q, want %q", i, row.Zone, tc.zone)
			continue
		}
		if row.Nodes != tc.nodes || row.ReadyNodes != tc.ready {
			t.Errorf("%s = %d node(s) / %d ready, want %d / %d",
				tc.zone, row.Nodes, row.ReadyNodes, tc.nodes, tc.ready)
		}
		if row.MemoryGiB != tc.memory || row.UsedGiB != tc.used || row.Slots != tc.slots {
			t.Errorf("%s = %d GiB / %d used / %d slot(s), want %d / %d / %d",
				tc.zone, row.MemoryGiB, row.UsedGiB, row.Slots, tc.memory, tc.used, tc.slots)
		}
	}

	nodes, memory := 0, 0
	for _, row := range rows {
		nodes += row.Nodes
		memory += row.MemoryGiB
	}
	if nodes != 6 || memory != 400 {
		t.Errorf("the zones add up to %d node(s) and %d GiB, want 6 and 400", nodes, memory)
	}
}

func TestCodeRows(t *testing.T) {
	service, _ := newReport(t)

	rows := service.Codes()
	if len(rows) != 1 {
		t.Fatalf("%d code row(s), want 1: %+v", len(rows), rows)
	}
	if rows[0].Code != string(errs.CodeQuotaSpent) {
		t.Errorf("the code is %q, want %q", rows[0].Code, errs.CodeQuotaSpent)
	}
	if rows[0].Requests != 1 {
		t.Errorf("%d request(s) were turned away for it, want 1", rows[0].Requests)
	}
}

func TestTenantRowsAreHandedOn(t *testing.T) {
	service, _ := newReport(t)

	rows := service.Tenants()
	if len(rows) != 4 {
		t.Fatalf("%d tenant row(s), want 4", len(rows))
	}
	if rows[0].TenantID != "T-001" || rows[3].TenantID != "T-004" {
		t.Errorf("the rows run %s..%s", rows[0].TenantID, rows[3].TenantID)
	}
	spent := 0
	for _, row := range rows {
		spent += row.Spent
	}
	if spent != 20168 {
		t.Errorf("the tenants have spent %d token(s), want 20168", spent)
	}
}

func TestWindowsAreHandedOn(t *testing.T) {
	service, _ := newReport(t)

	// Only the windows that hold something are handed on.
	buckets := service.Windows()
	if len(buckets) != 6 {
		t.Fatalf("%d window(s), want 6", len(buckets))
	}
	for i := 1; i < len(buckets); i++ {
		if buckets[i-1].Hour >= buckets[i].Hour {
			t.Errorf("the windows came back out of order: %02d before %02d",
				buckets[i-1].Hour, buckets[i].Hour)
		}
	}

	busy := map[int][3]int{
		9:  {2, 2000, 656},
		10: {1, 2400, 512},
		11: {2, 4736, 1224},
		12: {1, 3200, 320},
		13: {2, 1380, 64},
		14: {2, 3548, 128},
	}
	seen := 0
	for _, bucket := range buckets {
		want, ok := busy[bucket.Hour]
		if !ok {
			if bucket.Requests != 0 {
				t.Errorf("hour %02d holds %d request(s), want none", bucket.Hour, bucket.Requests)
			}
			continue
		}
		seen++
		if bucket.Requests != want[0] || bucket.PromptTokens != want[1] || bucket.ServedTokens != want[2] {
			t.Errorf("hour %02d = %d request(s) / %d prompt / %d produced, want %d / %d / %d",
				bucket.Hour, bucket.Requests, bucket.PromptTokens, bucket.ServedTokens,
				want[0], want[1], want[2])
		}
		if bucket.TotalTokens() != want[1]+want[2] {
			t.Errorf("hour %02d adds up to %d token(s), want %d",
				bucket.Hour, bucket.TotalTokens(), want[1]+want[2])
		}
	}
	if seen != len(busy) {
		t.Errorf("%d busy window(s) found, want %d", seen, len(busy))
	}
}

func TestDayTotals(t *testing.T) {
	service, _ := newReport(t)

	totals := service.Day()
	want := map[string][2]int{
		"windows":       {totals.Windows, 24},
		"busy":          {totals.Busy, 6},
		"requests":      {totals.Requests, 10},
		"prompt_tokens": {totals.PromptTokens, 17264},
		"served_tokens": {totals.ServedTokens, 2904},
		"total_tokens":  {totals.TotalTokens(), 20168},
		"served":        {totals.Served, 7},
		"refused":       {totals.Refused, 1},
		"uncovered":     {totals.Uncovered, 0},
	}
	for name, pair := range want {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
}

func TestDayCoversEveryRequest(t *testing.T) {
	service, st := newReport(t)

	// Every request of the books falls in a window of the day, including the three
	// that arrived exactly on an opening instant.
	if got := service.Day().Requests; got != len(st.ListRequests(store.RequestFilter{})) {
		t.Errorf("the day covers %d request(s) but the books hold %d",
			got, len(st.ListRequests(store.RequestFilter{})))
	}
	if got := service.Day().Uncovered; got != 0 {
		t.Errorf("%d request(s) fall outside every window, want none", got)
	}
}
