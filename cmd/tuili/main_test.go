package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"tuili/internal/errs"
)

// output runs one command and hands back what it printed.
func output(t *testing.T, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := run(args, &buf); err != nil {
		t.Fatalf("tuili %s: %v", strings.Join(args, " "), err)
	}
	return buf.String()
}

func TestNoArgumentsPrintsTheUsage(t *testing.T) {
	got := output(t)
	if !strings.Contains(got, "tuili - 大模型推理服务调度台账") {
		t.Errorf("the usage did not print: %s", got)
	}
	for _, command := range []string{
		"overview", "models", "versions", "nodes", "zones", "tenants",
		"requests", "queue", "windows", "day", "codes", "pages",
		"run", "export", "serve",
	} {
		if !strings.Contains(got, command) {
			t.Errorf("the usage does not mention %q", command)
		}
	}
}

func TestVersionAndHelp(t *testing.T) {
	if got := output(t, "version"); !strings.Contains(got, "tuili 0.7.0") {
		t.Errorf("version printed %q", got)
	}
	for _, arg := range []string{"help", "-h", "--help"} {
		if got := output(t, arg); !strings.Contains(got, "usage: tuili") {
			t.Errorf("%s printed %q", arg, got)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"infer"}, &buf)
	if err == nil {
		t.Fatal("an unknown command was accepted")
	}
	if !errors.Is(err, errs.BadRequest) {
		t.Errorf("an unknown command reported %v", err)
	}
	if got := exitCode(err); got != 2 {
		t.Errorf("an unknown command exits %d, want 2", got)
	}
	if !strings.Contains(buf.String(), "usage: tuili") {
		t.Error("an unknown command did not print the usage")
	}
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errs.New(errs.CodeBadRequest, "nonsense"), 2},
		{errs.New(errs.CodeCancelled, "gave up"), 3},
		{errs.New(errs.CodeBudgetSpent, "out of time"), 3},
		{errs.New(errs.CodeServiceBusy, "full"), 4},
		{errs.New(errs.CodeQueueFull, "full"), 4},
		{errs.New(errs.CodeModelNotFound, "M-99"), 1},
		{errors.New("something else"), 1},
	}
	for _, tc := range cases {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

func TestOverviewCommand(t *testing.T) {
	got := output(t, "overview")
	for _, want := range []string{
		"台账时刻 2026-08-16 14:30",
		"模型 4 个，版本 6 个，在线 5 个，已下线 1 个",
		"节点 6 台，就绪 4 台，显存 400 GiB 已用 154 GiB（38%），空闲槽位 35 个",
		"租户 4 家，请求 10 条，已完成 7 条，在途 2 条，已拒绝 1 条",
		"提示词 17264 token，生成 2904 token，合计 20168 token",
		"额度 334000 token，已用 20168 token",
		"忙窗口 6 个，未覆盖请求 0 条",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the overview does not carry %q:\n%s", want, got)
		}
	}
}

func TestModelsAndVersionsCommands(t *testing.T) {
	models := output(t, "models")
	for _, want := range []string{"M-01", "长风", "changfeng", "7B", "M-04", "谛听", "2B"} {
		if !strings.Contains(models, want) {
			t.Errorf("the models do not carry %q:\n%s", want, models)
		}
	}
	if strings.Count(models, "\n") != 5 {
		t.Errorf("%d line(s) of models, want 5", strings.Count(models, "\n"))
	}

	versions := output(t, "versions")
	for _, want := range []string{
		"V-0001", "v1.4", "BF16", "在线", "14 GiB",
		"V-0003", "INT4 量化", "灰度", "36 GiB",
		"V-0006", "已下线",
	} {
		if !strings.Contains(versions, want) {
			t.Errorf("the versions do not carry %q:\n%s", want, versions)
		}
	}

	one := output(t, "versions", "-model", "M-01")
	if strings.Count(one, "\n") != 4 {
		t.Errorf("%d line(s) for M-01, want 4 (a header and three versions):\n%s",
			strings.Count(one, "\n"), one)
	}

	var buf bytes.Buffer
	if err := run([]string{"versions", "-model", "M-99"}, &buf); err == nil {
		t.Error("a model nobody registered was accepted")
	}
}

func TestNodesAndZonesCommands(t *testing.T) {
	nodes := output(t, "nodes")
	for _, want := range []string{
		"N-01", "甲一", "华东一区", "就绪", "80 GiB", "40%",
		"N-03", "腾空中", "N-04", "95%", "N-05", "离线",
	} {
		if !strings.Contains(nodes, want) {
			t.Errorf("the nodes do not carry %q:\n%s", want, nodes)
		}
	}

	zones := output(t, "zones")
	for _, want := range []string{"华东一区", "华东二区", "华北一区", "160 GiB"} {
		if !strings.Contains(zones, want) {
			t.Errorf("the zones do not carry %q:\n%s", want, zones)
		}
	}
	if strings.Count(zones, "\n") != 4 {
		t.Errorf("%d line(s) of zones, want 4", strings.Count(zones, "\n"))
	}
}

func TestTenantsCommand(t *testing.T) {
	got := output(t, "tenants")
	for _, want := range []string{
		"T-001", "内部搜索", "200000", "8896", "191104", "4%",
		"T-004", "试用租户", "4000", "1444", "2556", "36%",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the tenants do not carry %q:\n%s", want, got)
		}
	}
}

func TestRequestsAndQueueCommands(t *testing.T) {
	requests := output(t, "requests")
	for _, want := range []string{
		"Q-00001", "T-001", "V-0001", "N-01", "已完成",
		"Q-00008", "QUOTA_SPENT", "已拒绝",
		"Q-00009", "排队", "Q-00010", "推理中",
	} {
		if !strings.Contains(requests, want) {
			t.Errorf("the requests do not carry %q:\n%s", want, requests)
		}
	}
	if strings.Count(requests, "\n") != 11 {
		t.Errorf("%d line(s) of requests, want 11", strings.Count(requests, "\n"))
	}

	one := output(t, "requests", "-tenant", "T-004")
	if strings.Count(one, "\n") != 3 {
		t.Errorf("%d line(s) for T-004, want 3:\n%s", strings.Count(one, "\n"), one)
	}

	byVersion := output(t, "requests", "-version", "V-0005")
	if !strings.Contains(byVersion, "Q-00007") {
		t.Errorf("the V-0005 requests are missing Q-00007:\n%s", byVersion)
	}

	queue := output(t, "queue")
	if !strings.Contains(queue, "共 2 条在途") {
		t.Errorf("the queue did not count what is in flight:\n%s", queue)
	}
	if strings.Contains(queue, "Q-00001") {
		t.Errorf("the queue carries a finished request:\n%s", queue)
	}

	var buf bytes.Buffer
	if err := run([]string{"requests", "-tenant", "T-999"}, &buf); err == nil {
		t.Error("a tenant nobody signed up was accepted")
	}
	if err := run([]string{"requests", "-version", "V-9999"}, &buf); err == nil {
		t.Error("a version nobody published was accepted")
	}
}

func TestWindowsAndDayCommands(t *testing.T) {
	windows := output(t, "windows")
	for _, want := range []string{
		"2026-08-16 09:00~10:00", "2026-08-16 14:00~15:00", "2656", "5960",
	} {
		if !strings.Contains(windows, want) {
			t.Errorf("the windows do not carry %q:\n%s", want, windows)
		}
	}
	// A header and the six windows that hold something.
	if strings.Count(windows, "\n") != 7 {
		t.Errorf("%d line(s) of windows, want 7:\n%s", strings.Count(windows, "\n"), windows)
	}

	day := output(t, "day")
	for _, want := range []string{
		"窗口 24 个，覆盖请求 10 条，未覆盖 0 条",
		"提示词 17264 token，生成 2904 token，合计 20168 token",
		"完成 7 条，拒绝 1 条，有请求的窗口 6 个",
	} {
		if !strings.Contains(day, want) {
			t.Errorf("the day does not carry %q:\n%s", want, day)
		}
	}
}

func TestCodesCommand(t *testing.T) {
	got := output(t, "codes")
	if !strings.Contains(got, "QUOTA_SPENT") {
		t.Errorf("the codes do not carry QUOTA_SPENT:\n%s", got)
	}
	if strings.Count(got, "\n") != 2 {
		t.Errorf("%d line(s) of codes, want 2:\n%s", strings.Count(got, "\n"), got)
	}
}

func TestPagesCommand(t *testing.T) {
	first := output(t, "pages")
	if !strings.Contains(first, "第 1/2 页，本页 5 行，共 10 行，每页 5 行") {
		t.Errorf("the first page did not report its pager:\n%s", first)
	}
	if strings.Contains(first, "空行") {
		t.Errorf("the first page reported blank rows:\n%s", first)
	}

	// Ten rows in pages of four leaves two on the last page and no leftovers.
	last := output(t, "pages", "-page", "3", "-size", "4")
	if !strings.Contains(last, "第 3/3 页，本页 2 行，共 10 行，每页 4 行，末页 true，不满 true") {
		t.Errorf("the last page did not report its pager:\n%s", last)
	}
	if strings.Contains(last, "空行") {
		t.Errorf("the last page reported blank rows:\n%s", last)
	}
	if strings.Count(last, "\n") != 4 {
		t.Errorf("%d line(s) on the last page, want 4:\n%s", strings.Count(last, "\n"), last)
	}

	past := output(t, "pages", "-page", "9", "-size", "4")
	if !strings.Contains(past, "本页 0 行") {
		t.Errorf("a page past the end did not report an empty page:\n%s", past)
	}
	if strings.Contains(past, "空行") {
		t.Errorf("a page past the end reported blank rows:\n%s", past)
	}

	var buf bytes.Buffer
	if err := run([]string{"pages", "-page", "-1"}, &buf); err == nil {
		t.Error("a page before the first one was accepted")
	}
}

func TestRunCommand(t *testing.T) {
	got := output(t, "run")
	for _, want := range []string{
		"Q-00009", "N-06", "请求 320 token", "提示词 1500 token",
		"是否跑满 false", "中止于 BUDGET_SPENT", "是否为时钟到点 true",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the run does not carry %q:\n%s", want, got)
		}
	}

	// A budget with room to spare finishes instead.
	full := output(t, "run", "-request", "Q-00009", "-budget", "10s")
	if !strings.Contains(full, "是否跑满 true") {
		t.Errorf("a run with room to spare did not finish:\n%s", full)
	}
	if strings.Contains(full, "中止于") {
		t.Errorf("a run with room to spare was stopped:\n%s", full)
	}

	var buf bytes.Buffer
	if err := run([]string{"run", "-request", "Q-99999"}, &buf); err == nil {
		t.Error("a request nobody filed was accepted")
	}
}

func TestExportCommand(t *testing.T) {
	got := output(t, "export", "-report", "requests")
	for _, want := range []string{
		"request\ttenant\tversion", "Q-00001", "Q-00010",
		"报表 requests 共 11 行",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the export does not carry %q:\n%s", want, got)
		}
	}
	// Twelve lines: eleven of report and one of summary.
	if strings.Count(got, "\n") != 12 {
		t.Errorf("%d line(s) of export, want 12:\n%s", strings.Count(got, "\n"), got)
	}

	for _, name := range []string{"tenants", "nodes", "windows"} {
		one := output(t, "export", "-report", name)
		if !strings.Contains(one, "报表 "+name+" 共 ") {
			t.Errorf("the %s export did not report itself:\n%s", name, one)
		}
	}

	var buf bytes.Buffer
	if err := run([]string{"export", "-report", "nonsense"}, &buf); err == nil {
		t.Error("a report nobody knows was accepted")
	}
}

func TestBadFlag(t *testing.T) {
	var buf bytes.Buffer
	if err := run([]string{"overview", "-nonsense"}, &buf); err == nil {
		t.Error("a flag nobody knows was accepted")
	}
}

func TestNewAppLoadsTheDemoDataSet(t *testing.T) {
	var buf bytes.Buffer
	application, err := newApp(&buf)
	if err != nil {
		t.Fatalf("build the app: %v", err)
	}
	if application.store == nil || application.quota == nil || application.window == nil ||
		application.serve == nil || application.export == nil || application.report == nil {
		t.Fatal("the app was built with a service missing")
	}
	o := application.report.Overview()
	if o.Models != 4 || o.Requests != 10 {
		t.Errorf("the app sees %d model(s) and %d request(s), want 4 and 10", o.Models, o.Requests)
	}
	if got := application.quota.Spent("T-001"); got != 8896 {
		t.Errorf("the app has T-001 down for %d token(s), want 8896", got)
	}
	if application.handler(nil) == nil {
		t.Error("the app built no HTTP handler")
	}
}
