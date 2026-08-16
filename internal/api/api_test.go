package api_test

import (
	"net/http"
	"testing"

	"tuili/internal/api"
	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/seed"
)

func TestHealthz(t *testing.T) {
	server, _ := newServer(t)

	var body map[string]any
	rec := getJSON(t, server, "/healthz", &body)
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %v", body["status"])
	}
}

func TestReadRoutesNeedNoOperator(t *testing.T) {
	server, _ := newServer(t)

	cases := []struct {
		path string
		want int
	}{
		{"/api/models", 4},
		{"/api/versions", 6},
		{"/api/versions?serving=1", 5},
		{"/api/versions?model_id=M-01", 3},
		{"/api/versions?state=retired", 1},
		{"/api/versions?precision=int8", 2},
		{"/api/nodes", 6},
		{"/api/nodes?ready=1", 4},
		{"/api/nodes?zone=" + "华东一区", 2},
		{"/api/nodes?state=down", 1},
		{"/api/tenants", 4},
		{"/api/requests", 10},
		{"/api/requests?open=1", 2},
		{"/api/requests?state=served", 7},
		{"/api/requests?state=refused", 1},
		{"/api/requests?tenant_id=T-001", 3},
		{"/api/requests?version_id=V-0001", 3},
		{"/api/requests?node_id=N-01", 3},
		{"/api/windows", 6},
		{"/api/report/versions", 6},
		{"/api/report/nodes", 6},
		{"/api/report/zones", 3},
		{"/api/report/tenants", 4},
		{"/api/report/codes", 1},
	}
	for _, tc := range cases {
		var body listBody
		getJSON(t, server, tc.path, &body)
		if body.Count != tc.want {
			t.Errorf("GET %s count = %d, want %d", tc.path, body.Count, tc.want)
		}
	}
}

func TestGetModelAndVersion(t *testing.T) {
	server, _ := newServer(t)

	var one struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		ParamsB  int    `json:"params_b"`
		Label    string `json:"label"`
		Versions int    `json:"versions"`
	}
	getJSON(t, server, "/api/models/M-01", &one)
	if one.ID != "M-01" || one.Name != "长风" || one.ParamsB != 7 {
		t.Fatalf("the model = %+v", one)
	}
	if one.Label != "长风 7B" {
		t.Errorf("the model prints as %q", one.Label)
	}

	var version struct {
		ID             string `json:"id"`
		Tag            string `json:"tag"`
		PrecisionLabel string `json:"precision_label"`
		StateLabel     string `json:"state_label"`
		ContextTokens  int    `json:"context_tokens"`
		WeightsGiB     int    `json:"weights_gib"`
		Serving        bool   `json:"serving"`
	}
	getJSON(t, server, "/api/versions/V-0003", &version)
	if version.Tag != "v2.0-rc3" || version.PrecisionLabel != "INT4 量化" {
		t.Fatalf("the version = %+v", version)
	}
	if version.StateLabel != "灰度" || !version.Serving {
		t.Errorf("the version = %+v", version)
	}
	if version.ContextTokens != 65536 || version.WeightsGiB != 36 {
		t.Errorf("the version = %+v", version)
	}

	getJSON(t, server, "/api/versions/"+seed.RetiredVersionID, &version)
	if version.Serving || version.StateLabel != "已下线" {
		t.Errorf("the retired version = %+v", version)
	}

	for _, path := range []string{"/api/models/M-99", "/api/versions/V-9999"} {
		rec := do(t, server, http.MethodGet, path, "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s answered %d, want 404", path, rec.Code)
		}
		if got := decodeError(t, rec).Code; got == "" {
			t.Errorf("GET %s answered without a code", path)
		}
	}
}

func TestGetNodeAndTenant(t *testing.T) {
	server, _ := newServer(t)

	var node struct {
		ID          string `json:"id"`
		StateLabel  string `json:"state_label"`
		FreeGiB     int    `json:"free_gib"`
		Slots       int    `json:"slots"`
		UsedPercent int    `json:"used_percent"`
		Ready       bool   `json:"ready"`
	}
	getJSON(t, server, "/api/nodes/"+seed.FullNodeID, &node)
	if node.Slots != 0 || node.UsedPercent != 95 || !node.Ready {
		t.Fatalf("the full node = %+v", node)
	}
	getJSON(t, server, "/api/nodes/"+seed.DownNodeID, &node)
	if node.Ready || node.StateLabel != "离线" {
		t.Errorf("the node that is not answering = %+v", node)
	}

	var tenant struct {
		TenantID    string `json:"tenant_id"`
		Allowance   int    `json:"allowance"`
		Spent       int    `json:"spent"`
		Left        int    `json:"left"`
		UsedPercent int    `json:"used_percent"`
		Refused     int    `json:"refused"`
	}
	getJSON(t, server, "/api/tenants/"+seed.SmallTenantID, &tenant)
	if tenant.Allowance != 4000 || tenant.Spent != 1444 {
		t.Fatalf("the small tenant = %+v", tenant)
	}
	if tenant.Left != 2556 || tenant.UsedPercent != 36 || tenant.Refused != 1 {
		t.Errorf("the small tenant = %+v", tenant)
	}

	for _, path := range []string{"/api/nodes/N-99", "/api/tenants/T-999"} {
		if rec := do(t, server, http.MethodGet, path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s answered %d, want 404", path, rec.Code)
		}
	}
}

func TestPagedRequestsNeverCarryBlankRows(t *testing.T) {
	server, _ := newServer(t)

	// Ten requests in pages of four: the last page has two rows on it and no
	// leftovers.
	var last pagedBody
	getJSON(t, server, "/api/requests?page=3&size=4", &last)
	if last.Meta.Rows != 2 || len(last.Items) != 2 {
		t.Fatalf("the last page = %d row(s) / %d item(s), want 2 and 2",
			last.Meta.Rows, len(last.Items))
	}
	if !last.Meta.Partial || !last.Meta.Last {
		t.Errorf("the pager = %+v", last.Meta)
	}
	for i, item := range last.Items {
		if item.ID == "" {
			t.Errorf("row %d of the last page carries no identifier", i)
		}
	}

	var body struct {
		Blanks int `json:"blanks"`
	}
	getJSON(t, server, "/api/requests?page=3&size=4", &body)
	if body.Blanks != 0 {
		t.Errorf("the last page reports %d blank row(s), want none", body.Blanks)
	}

	// A full page and a page past the end get the same treatment.
	var full pagedBody
	getJSON(t, server, "/api/requests?page=1&size=4", &full)
	if full.Meta.Rows != 4 || full.Meta.Partial {
		t.Errorf("the first page = %+v", full.Meta)
	}
	var past pagedBody
	getJSON(t, server, "/api/requests?page=9&size=4", &past)
	if past.Meta.Rows != 0 || len(past.Items) != 0 {
		t.Errorf("a page past the end = %d row(s) / %d item(s), want none",
			past.Meta.Rows, len(past.Items))
	}

	for _, path := range []string{
		"/api/requests?page=abc", "/api/requests?size=abc",
		"/api/requests?page=-1", "/api/requests?size=-1",
	} {
		if rec := do(t, server, http.MethodGet, path, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s answered %d, want 400", path, rec.Code)
		}
	}
}

func TestWindowRoutes(t *testing.T) {
	server, _ := newServer(t)

	var body struct {
		Count int `json:"count"`
		Items []struct {
			Hour         int    `json:"hour"`
			Label        string `json:"label"`
			Requests     int    `json:"requests"`
			PromptTokens int    `json:"prompt_tokens"`
			ServedTokens int    `json:"served_tokens"`
		} `json:"items"`
	}
	getJSON(t, server, "/api/windows", &body)
	if body.Count != 6 {
		t.Fatalf("%d window(s), want 6", body.Count)
	}
	if body.Items[0].Hour != 9 || body.Items[0].Requests != 2 {
		t.Errorf("the first window = %+v", body.Items[0])
	}
	if body.Items[0].PromptTokens != 2000 || body.Items[0].ServedTokens != 656 {
		t.Errorf("the first window = %+v", body.Items[0])
	}

	// A window can be named by the instant it opens, written with its own offset.
	var bucket struct {
		Hour     int `json:"hour"`
		Requests int `json:"requests"`
	}
	getJSON(t, server, "/api/windows/2026-08-16T11:00:00%2B08:00", &bucket)
	if bucket.Hour != 11 || bucket.Requests != 2 {
		t.Errorf("the 11:00 window = %+v", bucket)
	}

	for _, path := range []string{
		"/api/windows/nonsense",
		"/api/windows/2026-08-16T11:30:00%2B08:00",
	} {
		if rec := do(t, server, http.MethodGet, path, ""); rec.Code == http.StatusOK {
			t.Errorf("GET %s answered 200", path)
		}
	}
}

func TestOverviewRoute(t *testing.T) {
	server, _ := newServer(t)

	var body struct {
		Models          int    `json:"models"`
		Versions        int    `json:"versions"`
		ServingVersions int    `json:"serving_versions"`
		Nodes           int    `json:"nodes"`
		ReadyNodes      int    `json:"ready_nodes"`
		MemoryGiB       int    `json:"memory_gib"`
		UsedGiB         int    `json:"used_gib"`
		FreeSlots       int    `json:"free_slots"`
		Tenants         int    `json:"tenants"`
		Requests        int    `json:"requests"`
		OpenRequests    int    `json:"open_requests"`
		ServedRequests  int    `json:"served_requests"`
		PromptTokens    int    `json:"prompt_tokens"`
		ServedTokens    int    `json:"served_tokens"`
		Allowance       int    `json:"allowance"`
		Spent           int    `json:"spent"`
		BusyWindows     int    `json:"busy_windows"`
		Uncovered       int    `json:"uncovered_requests"`
		Now             string `json:"now"`
	}
	getJSON(t, server, "/api/report/overview", &body)

	want := map[string][2]int{
		"models":           {body.Models, 4},
		"versions":         {body.Versions, 6},
		"serving_versions": {body.ServingVersions, 5},
		"nodes":            {body.Nodes, 6},
		"ready_nodes":      {body.ReadyNodes, 4},
		"memory_gib":       {body.MemoryGiB, 400},
		"used_gib":         {body.UsedGiB, 154},
		"free_slots":       {body.FreeSlots, 35},
		"tenants":          {body.Tenants, 4},
		"requests":         {body.Requests, 10},
		"open_requests":    {body.OpenRequests, 2},
		"served_requests":  {body.ServedRequests, 7},
		"prompt_tokens":    {body.PromptTokens, 17264},
		"served_tokens":    {body.ServedTokens, 2904},
		"allowance":        {body.Allowance, 334000},
		"spent":            {body.Spent, 20168},
		"busy_windows":     {body.BusyWindows, 6},
		"uncovered":        {body.Uncovered, 0},
	}
	for name, pair := range want {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
	if body.Now != model.Stamp(seed.Now()) {
		t.Errorf("the overview stands at %q", body.Now)
	}
}

func TestDayRoute(t *testing.T) {
	server, _ := newServer(t)

	var body struct {
		Windows      int `json:"windows"`
		Busy         int `json:"busy"`
		Requests     int `json:"requests"`
		PromptTokens int `json:"prompt_tokens"`
		ServedTokens int `json:"served_tokens"`
		Served       int `json:"served"`
		Refused      int `json:"refused"`
		Uncovered    int `json:"uncovered"`
	}
	getJSON(t, server, "/api/report/day", &body)
	if body.Windows != 24 || body.Busy != 6 {
		t.Fatalf("the day = %+v", body)
	}
	if body.Requests != 10 || body.Uncovered != 0 {
		t.Errorf("the day = %+v", body)
	}
	if body.PromptTokens != 17264 || body.ServedTokens != 2904 {
		t.Errorf("the day = %+v", body)
	}
	if body.Served != 7 || body.Refused != 1 {
		t.Errorf("the day = %+v", body)
	}
}

func TestExportRoute(t *testing.T) {
	server, _ := newServer(t)

	for _, name := range []string{"requests", "tenants", "nodes", "windows"} {
		var body struct {
			Report     string `json:"report"`
			Lines      int    `json:"lines"`
			Bytes      int    `json:"bytes"`
			Body       string `json:"body"`
			BodyLines  int    `json:"body_lines"`
			SinkClosed bool   `json:"sink_closed"`
			AfterClose int    `json:"after_close"`
		}
		getJSON(t, server, "/api/report/export/"+name, &body)

		if body.Report != name {
			t.Errorf("the %s report came back about %q", name, body.Report)
		}
		// Every line the report counted has to have reached the sink.
		if body.BodyLines != body.Lines {
			t.Errorf("the %s report wrote %d line(s) but %d reached the sink",
				name, body.Lines, body.BodyLines)
		}
		if body.Bytes != len(body.Body) {
			t.Errorf("the %s report counted %d byte(s) but %d reached the sink",
				name, body.Bytes, len(body.Body))
		}
		if !body.SinkClosed {
			t.Errorf("the %s report left the sink open", name)
		}
		if body.AfterClose != 0 {
			t.Errorf("the %s report wrote to the sink %d time(s) after closing it",
				name, body.AfterClose)
		}
		if body.Body == "" || body.Body[len(body.Body)-1] != '\n' {
			t.Errorf("the %s report does not end with a newline", name)
		}
	}

	// The whole of the longest report has to arrive, tail and all.
	var requests struct {
		Lines     int    `json:"lines"`
		BodyLines int    `json:"body_lines"`
		Body      string `json:"body"`
	}
	getJSON(t, server, "/api/report/export/requests", &requests)
	if requests.Lines != 11 || requests.BodyLines != 11 {
		t.Errorf("the requests report = %d line(s) written / %d reached, want 11 and 11",
			requests.Lines, requests.BodyLines)
	}
	if !holds(requests.Body, seed.RunningRequestID) {
		t.Errorf("the requests report is missing its last row about %s", seed.RunningRequestID)
	}

	if rec := do(t, server, http.MethodGet, "/api/report/export/nonsense", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("a report nobody knows answered %d", rec.Code)
	}
}

func TestWriteRoutesNeedAnOperator(t *testing.T) {
	server, _ := newServer(t)

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/versions/V-0001/state", `{"state":"retired"}`},
		{http.MethodPost, "/api/nodes/N-01/state", `{"state":"draining"}`},
		{http.MethodPost, "/api/requests", `{"tenant_id":"T-001","version_id":"V-0001","prompt_tokens":100,"new_tokens":50}`},
		{http.MethodPost, "/api/requests/" + seed.QueuedRequestID + "/run", `{"budget_ms":50}`},
		{http.MethodPost, "/api/requests/" + seed.QueuedRequestID + "/refuse", `{"code":"QUEUE_FULL"}`},
	}
	for _, tc := range cases {
		rec := do(t, server, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s without an operator answered %d, want 400: %s",
				tc.method, tc.path, rec.Code, rec.Body.String())
			continue
		}
		body := decodeError(t, rec)
		if body.Code != string(errs.CodeBadRequest) {
			t.Errorf("%s %s reported %q", tc.method, tc.path, body.Code)
		}
		if !holds(body.Detail, api.OperatorHeader) {
			t.Errorf("%s %s did not name the %s header: %q",
				tc.method, tc.path, api.OperatorHeader, body.Detail)
		}
	}
}

func TestAcceptARequestOverHTTP(t *testing.T) {
	server, _ := newServer(t)

	var view struct {
		ID           string `json:"id"`
		TenantID     string `json:"tenant_id"`
		VersionID    string `json:"version_id"`
		PromptTokens int    `json:"prompt_tokens"`
		NewTokens    int    `json:"new_tokens"`
		StateLabel   string `json:"state_label"`
		Open         bool   `json:"open"`
	}
	postJSON(t, server, "/api/requests",
		`{"tenant_id":"T-001","version_id":"V-0001","prompt_tokens":300,"new_tokens":120}`,
		"ops-1", http.StatusCreated, &view)
	if view.ID != "Q-00011" || view.TenantID != "T-001" {
		t.Fatalf("the new request = %+v", view)
	}
	if view.PromptTokens != 300 || view.NewTokens != 120 {
		t.Errorf("the new request = %+v", view)
	}
	if view.StateLabel != "排队" || !view.Open {
		t.Errorf("the new request = %+v", view)
	}

	var body listBody
	getJSON(t, server, "/api/requests", &body)
	if body.Count != 11 {
		t.Errorf("%d request(s) after accepting one, want 11", body.Count)
	}
}

func TestAcceptRefusals(t *testing.T) {
	server, _ := newServer(t)

	cases := []struct {
		name string
		body string
		want int
	}{
		{"a tenant nobody signed up",
			`{"tenant_id":"T-999","version_id":"V-0001","prompt_tokens":100,"new_tokens":50}`,
			http.StatusNotFound},
		{"a version nobody published",
			`{"tenant_id":"T-001","version_id":"V-9999","prompt_tokens":100,"new_tokens":50}`,
			http.StatusNotFound},
		{"a retired version",
			`{"tenant_id":"T-001","version_id":"` + seed.RetiredVersionID + `","prompt_tokens":100,"new_tokens":50}`,
			http.StatusUnprocessableEntity},
		{"a prompt longer than the window",
			`{"tenant_id":"T-001","version_id":"` + seed.ShortContextVersionID + `","prompt_tokens":4000,"new_tokens":50}`,
			http.StatusUnprocessableEntity},
		{"more new tokens than allowed",
			`{"tenant_id":"T-001","version_id":"V-0001","prompt_tokens":100,"new_tokens":99999}`,
			http.StatusBadRequest},
		{"no prompt at all",
			`{"tenant_id":"T-001","version_id":"V-0001","new_tokens":50}`,
			http.StatusBadRequest},
		{"a body the route does not understand",
			`{"tenant":"T-001"}`, http.StatusBadRequest},
		{"a body that is not json", `nope`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := asOperator(t, server, http.MethodPost, "/api/requests", tc.body, "ops-1")
		if rec.Code != tc.want {
			t.Errorf("%s answered %d, want %d: %s", tc.name, rec.Code, tc.want, rec.Body.String())
			continue
		}
		if body := decodeError(t, rec); body.Code == "" || body.Detail == "" {
			t.Errorf("%s answered without a code or a detail: %s", tc.name, rec.Body.String())
		}
	}
}

func TestAcceptIsRefusedWhenTheQuotaIsSpent(t *testing.T) {
	server, _ := newServer(t)

	// The试用 tenant has 4000 tokens and has already spent 1444 of them.
	rec := asOperator(t, server, http.MethodPost, "/api/requests",
		`{"tenant_id":"`+seed.SmallTenantID+`","version_id":"V-0001","prompt_tokens":3000,"new_tokens":1000}`,
		"ops-1")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an order over the allowance answered %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec).Code; got != string(errs.CodeQuotaSpent) {
		t.Errorf("the code is %q, want %q", got, errs.CodeQuotaSpent)
	}
}

func TestRunOverHTTP(t *testing.T) {
	server, _ := newServer(t)

	var result struct {
		RequestID    string `json:"request_id"`
		NodeID       string `json:"node_id"`
		Asked        int    `json:"asked"`
		Produced     int    `json:"produced"`
		PromptTokens int    `json:"prompt_tokens"`
		Complete     bool   `json:"complete"`
		Code         string `json:"code"`
		FromDeadline bool   `json:"from_deadline"`
	}
	// A run that stopped short answers 207: some of it went through and some did
	// not.
	postJSON(t, server, "/api/requests/"+seed.QueuedRequestID+"/run",
		`{"budget_ms":20}`, "ops-1", http.StatusMultiStatus, &result)

	if result.RequestID != seed.QueuedRequestID || result.NodeID == "" {
		t.Fatalf("the run = %+v", result)
	}
	if result.Complete {
		t.Errorf("a twenty millisecond budget finished a %d token run", result.Asked)
	}
	if result.Code != string(errs.CodeBudgetSpent) {
		t.Errorf("the run stopped with %q, want %q", result.Code, errs.CodeBudgetSpent)
	}
	if result.Produced <= 0 || result.Produced >= result.Asked {
		t.Errorf("the run produced %d of %d token(s)", result.Produced, result.Asked)
	}
	// The clock that ran out is the cause under the code, and the route has to be
	// able to say so.
	if !result.FromDeadline {
		t.Error("a run stopped by its budget did not report a clock running out")
	}

	// A budget with room to spare finishes.
	var full struct {
		Complete bool   `json:"complete"`
		Produced int    `json:"produced"`
		Code     string `json:"code"`
	}
	postJSON(t, server, "/api/requests",
		`{"tenant_id":"T-001","version_id":"V-0001","prompt_tokens":100,"new_tokens":5}`,
		"ops-1", http.StatusCreated, nil)
	postJSON(t, server, "/api/requests/Q-00011/run", `{"budget_ms":5000}`,
		"ops-1", http.StatusOK, &full)
	if !full.Complete || full.Produced != 5 || full.Code != "" {
		t.Errorf("a run with room to spare = %+v", full)
	}
}

func TestRunRefusals(t *testing.T) {
	server, _ := newServer(t)

	cases := []struct {
		path string
		body string
		want int
	}{
		{"/api/requests/Q-99999/run", `{"budget_ms":50}`, http.StatusNotFound},
		{"/api/requests/" + seed.RefusedRequestID + "/run", `{"budget_ms":50}`, http.StatusUnprocessableEntity},
		{"/api/requests/" + seed.QueuedRequestID + "/run", `{"budget":50}`, http.StatusBadRequest},
		{"/api/requests/" + seed.QueuedRequestID + "/run", `nope`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := asOperator(t, server, http.MethodPost, tc.path, tc.body, "ops-1")
		if rec.Code != tc.want {
			t.Errorf("POST %s %s answered %d, want %d: %s",
				tc.path, tc.body, rec.Code, tc.want, rec.Body.String())
		}
	}
}

func TestRefuseOverHTTP(t *testing.T) {
	server, _ := newServer(t)

	var view struct {
		StateLabel string `json:"state_label"`
		Code       string `json:"code"`
		Open       bool   `json:"open"`
	}
	postJSON(t, server, "/api/requests/"+seed.QueuedRequestID+"/refuse",
		`{"code":"QUEUE_FULL"}`, "ops-1", http.StatusOK, &view)
	if view.StateLabel != "已拒绝" || view.Open {
		t.Fatalf("the refused request = %+v", view)
	}
	if view.Code != string(errs.CodeQueueFull) {
		t.Errorf("the request carries the code %q, want %q", view.Code, errs.CodeQueueFull)
	}

	var body listBody
	getJSON(t, server, "/api/report/codes", &body)
	if body.Count != 2 {
		t.Errorf("%d code row(s) after a refusal, want 2", body.Count)
	}

	for _, tc := range []struct {
		path string
		body string
		want int
	}{
		{"/api/requests/Q-99999/refuse", `{"code":"QUEUE_FULL"}`, http.StatusNotFound},
		{"/api/requests/" + seed.RefusedRequestID + "/refuse", `{"code":"QUEUE_FULL"}`, http.StatusUnprocessableEntity},
		{"/api/requests/" + seed.RunningRequestID + "/refuse", `{}`, http.StatusBadRequest},
	} {
		rec := asOperator(t, server, http.MethodPost, tc.path, tc.body, "ops-1")
		if rec.Code != tc.want {
			t.Errorf("POST %s answered %d, want %d", tc.path, rec.Code, tc.want)
		}
	}
}

func TestSetVersionAndNodeStateOverHTTP(t *testing.T) {
	server, _ := newServer(t)

	var version struct {
		StateLabel string `json:"state_label"`
		Serving    bool   `json:"serving"`
	}
	postJSON(t, server, "/api/versions/V-0001/state", `{"state":"retired"}`,
		"ops-1", http.StatusOK, &version)
	if version.Serving || version.StateLabel != "已下线" {
		t.Fatalf("the version = %+v", version)
	}

	var body struct {
		ServingVersions int `json:"serving_versions"`
	}
	getJSON(t, server, "/api/report/overview", &body)
	if body.ServingVersions != 4 {
		t.Errorf("%d version(s) take requests after retiring one, want 4", body.ServingVersions)
	}

	var node struct {
		StateLabel string `json:"state_label"`
		Ready      bool   `json:"ready"`
	}
	postJSON(t, server, "/api/nodes/N-01/state", `{"state":"draining"}`,
		"ops-1", http.StatusOK, &node)
	if node.Ready || node.StateLabel != "腾空中" {
		t.Errorf("the node = %+v", node)
	}

	for _, tc := range []struct {
		path string
		body string
		want int
	}{
		{"/api/versions/V-9999/state", `{"state":"retired"}`, http.StatusNotFound},
		{"/api/versions/V-0002/state", `{"state":"shadow"}`, http.StatusBadRequest},
		{"/api/nodes/N-99/state", `{"state":"ready"}`, http.StatusNotFound},
		{"/api/nodes/N-02/state", `{"state":"warming"}`, http.StatusBadRequest},
		{"/api/nodes/N-02/state", `{"where":"ready"}`, http.StatusBadRequest},
	} {
		rec := asOperator(t, server, http.MethodPost, tc.path, tc.body, "ops-1")
		if rec.Code != tc.want {
			t.Errorf("POST %s %s answered %d, want %d", tc.path, tc.body, rec.Code, tc.want)
		}
	}
}

func TestStatusFor(t *testing.T) {
	cases := []struct {
		code errs.Code
		want int
	}{
		{errs.CodeModelNotFound, http.StatusNotFound},
		{errs.CodeVersionNotFound, http.StatusNotFound},
		{errs.CodeNodeNotFound, http.StatusNotFound},
		{errs.CodeTenantNotFound, http.StatusNotFound},
		{errs.CodeRequestNotFound, http.StatusNotFound},
		{errs.CodeVersionRetired, http.StatusUnprocessableEntity},
		{errs.CodeNodeDraining, http.StatusUnprocessableEntity},
		{errs.CodeContextTooLong, http.StatusUnprocessableEntity},
		{errs.CodeQuotaSpent, http.StatusUnprocessableEntity},
		{errs.CodeAlreadyServed, http.StatusUnprocessableEntity},
		{errs.CodeBadRequest, http.StatusBadRequest},
		{errs.CodeBudgetSpent, http.StatusGatewayTimeout},
		{errs.CodeCancelled, http.StatusRequestTimeout},
		{errs.CodeNoRoom, http.StatusConflict},
		{errs.CodeQueueFull, http.StatusConflict},
		{errs.CodeServiceBusy, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		if got := api.StatusFor(errs.New(tc.code, "raised")); got != tc.want {
			t.Errorf("StatusFor(%s) = %d, want %d", tc.code, got, tc.want)
		}
		// A wrapped failure has to land on the same status, which is what says the
		// cause stayed reachable.
		wrapped := errs.Wrap(tc.code, errs.New(tc.code, "inner"), "outer")
		if got := api.StatusFor(wrapped); got != tc.want {
			t.Errorf("StatusFor(a wrapped %s) = %d, want %d", tc.code, got, tc.want)
		}
	}
	if got := api.StatusFor(nil); got != http.StatusOK {
		t.Errorf("StatusFor(nil) = %d", got)
	}
}

func TestUnknownRouteAndWrongMethod(t *testing.T) {
	server, _ := newServer(t)

	if rec := do(t, server, http.MethodGet, "/api/nothing", ""); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown route answered %d", rec.Code)
	}
	if rec := do(t, server, http.MethodPost, "/api/models", `{}`); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST on a listing answered %d", rec.Code)
	}
}

func TestListShapesAreAlwaysArrays(t *testing.T) {
	server, _ := newServer(t)

	// A listing with nothing in it still has to render as an array.
	rec := do(t, server, http.MethodGet, "/api/requests?tenant_id=T-999", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET an empty listing answered %d", rec.Code)
	}
	if body := rec.Body.String(); !holds(body, `"items":[]`) {
		t.Errorf("an empty listing rendered as %s", body)
	}

	past := do(t, server, http.MethodGet, "/api/requests?page=9&size=4", "")
	if body := past.Body.String(); !holds(body, `"items":[]`) {
		t.Errorf("a page past the end rendered as %s", body)
	}
}
