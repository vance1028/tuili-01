// Command tuili runs the scheduling ledger of a large model inference service.
//
// A registry holds models and their published versions; serving nodes hold slots
// of GPU memory; tenants send requests against a version and are billed for the
// tokens those requests move. The service picks a node for each request, meters
// what it produced, bills the tenant, buckets the day into billing windows, and
// exports the books as reports.
//
// The command line prints the same books the HTTP API serves.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"tuili/internal/api"
	"tuili/internal/errs"
	"tuili/internal/export"
	"tuili/internal/model"
	"tuili/internal/page"
	"tuili/internal/quota"
	"tuili/internal/report"
	"tuili/internal/seed"
	"tuili/internal/serve"
	"tuili/internal/store"
	"tuili/internal/window"
)

// version is the build identity reported by the version subcommand.
const version = "tuili 0.7.0"

const usage = `tuili - 大模型推理服务调度台账

usage: tuili <command> [flags]

commands:
  overview    print the service in one screen
  models      print the registry
  versions    print the published versions
  nodes       print the serving nodes
  zones       print the fleet per hall
  tenants     print the tenants and what they have spent
  requests    print the request ledger
  queue       print the requests still waiting
  windows     print the day cut into billing windows
  day         print the day's totals
  codes       print how often each failure code was raised
  pages       walk the request ledger one page at a time
  run         answer one queued request and print what it produced
  export      write a report to standard output
  serve       run the HTTP API
  version     print the build identity
  help        print this text

flags:
  -model <id>     narrow a listing to one model
  -tenant <id>    narrow a listing to one tenant
  -version <id>   narrow a listing to one published version
  -request <id>   which request run should answer
  -report <name>  which report export should write
  -page <n>       which page pages should print
  -size <n>       how many rows a page holds
  -budget <dur>   how long run may spend
  -addr <host:port> what serve listens on
`

// app bundles the service graph.
type app struct {
	store  *store.Store
	quota  *quota.Service
	window *window.Service
	serve  *serve.Service
	export *export.Service
	report *report.Service
	out    io.Writer
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "tuili:", err)
		os.Exit(exitCode(err))
	}
}

// exitCode maps a failure onto a process exit code.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errs.ServiceBusy), errors.Is(err, errs.QueueFull):
		return 4
	case errors.Is(err, errs.Cancelled),
		errors.Is(err, errs.BudgetSpent),
		errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		return 3
	case errors.Is(err, errs.BadRequest):
		return 2
	default:
		return 1
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return nil
	}

	command, rest := args[0], args[1:]
	switch command {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(out)
	modelID := fs.String("model", "", "narrow a listing to one model")
	tenantID := fs.String("tenant", "", "narrow a listing to one tenant")
	versionID := fs.String("version", "", "narrow a listing to one published version")
	requestID := fs.String("request", "", "which request run should answer")
	reportName := fs.String("report", string(export.ReportRequests), "which report export should write")
	pageNo := fs.Int("page", 1, "which page pages should print")
	pageSize := fs.Int("size", 0, "how many rows a page holds")
	budget := fs.Duration("budget", 200*time.Millisecond, "how long run may spend")
	addr := fs.String("addr", "127.0.0.1:8810", "listen address")
	if err := fs.Parse(rest); err != nil {
		return errs.New(errs.CodeBadRequest, "%s: %v", command, err)
	}

	application, err := newApp(out)
	if err != nil {
		return err
	}

	switch command {
	case "overview":
		return application.overview()
	case "models":
		return application.models()
	case "versions":
		return application.versions(*modelID)
	case "nodes":
		return application.nodes()
	case "zones":
		return application.zones()
	case "tenants":
		return application.tenants()
	case "requests":
		return application.requests(*tenantID, *versionID)
	case "queue":
		return application.queue()
	case "windows":
		return application.windows()
	case "day":
		return application.day()
	case "codes":
		return application.codes()
	case "pages":
		return application.pages(*pageNo, *pageSize)
	case "run":
		return application.runOne(*requestID, *budget)
	case "export":
		return application.exportOne(*reportName)
	case "serve":
		return application.serveHTTP(*addr)
	default:
		fmt.Fprint(out, usage)
		return errs.New(errs.CodeBadRequest, "unknown command %q", command)
	}
}

// newApp builds the service graph and loads the demo data set.
func newApp(out io.Writer) (*app, error) {
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		return nil, err
	}
	quotas := quota.New(st)
	quotas.LoadFromBooks()
	windows := window.NewService(st)
	return &app{
		store:  st,
		quota:  quotas,
		window: windows,
		serve:  serve.New(st, quotas),
		export: export.New(st, quotas, windows),
		report: report.New(st, quotas, windows),
		out:    out,
	}, nil
}

// table opens a padded table on the command's output.
func (a *app) table() *tabwriter.Writer {
	return tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
}

func (a *app) overview() error {
	o := a.report.Overview()
	fmt.Fprintf(a.out, "台账时刻 %s\n", model.Stamp(a.store.Now()))
	fmt.Fprintf(a.out, "模型 %d 个，版本 %d 个，在线 %d 个，已下线 %d 个\n",
		o.Models, o.Versions, o.ServingVersions, o.RetiredVersions)
	fmt.Fprintf(a.out, "节点 %d 台，就绪 %d 台，显存 %d GiB 已用 %d GiB（%d%%），空闲槽位 %d 个\n",
		o.Nodes, o.ReadyNodes, o.MemoryGiB, o.UsedGiB, o.UsedPercent(), o.FreeSlots)
	fmt.Fprintf(a.out, "租户 %d 家，请求 %d 条，已完成 %d 条，在途 %d 条，已拒绝 %d 条\n",
		o.Tenants, o.Requests, o.ServedRequests, o.OpenRequests, o.RefusedRequests)
	fmt.Fprintf(a.out, "提示词 %d token，生成 %d token，合计 %d token\n",
		o.PromptTokens, o.ServedTokens, o.TotalTokens())
	fmt.Fprintf(a.out, "额度 %d token，已用 %d token（%d%%），忙窗口 %d 个，未覆盖请求 %d 条\n",
		o.Allowance, o.Spent, o.UsedPercent(), o.BusyWindows, o.UncoveredRequests)
	return nil
}

func (a *app) models() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t系列\t参数\t用途")
	for _, one := range a.store.ListModels() {
		fmt.Fprintf(w, "%s\t%s\t%s\t%dB\t%s\n", one.ID, one.Name, one.Family, one.ParamsB, one.Task)
	}
	return w.Flush()
}

func (a *app) versions(modelID string) error {
	if modelID != "" {
		if _, err := a.store.Model(modelID); err != nil {
			return err
		}
	}
	w := a.table()
	fmt.Fprintln(w, "编号\t模型\t标签\t精度\t上下文\t状态\t权重\t请求\t完成\t生成")
	for _, row := range a.report.Versions() {
		if modelID != "" && row.ModelID != modelID {
			continue
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%d GiB\t%d\t%d\t%d\n",
			row.VersionID, row.ModelName, row.Tag, row.PrecisionLabel,
			row.ContextTokens, row.StateLabel, row.WeightsGiB,
			row.Requests, row.Served, row.ServedTokens)
	}
	return w.Flush()
}

func (a *app) nodes() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t机房\t状态\t显存\t已用\t占用\t空闲槽\t请求\t生成")
	for _, row := range a.report.Nodes() {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d GiB\t%d GiB\t%d%%\t%d\t%d\t%d\n",
			row.NodeID, row.Name, row.Zone, row.StateLabel,
			row.MemoryGiB, row.UsedGiB, row.UsedPercent, row.Slots,
			row.Requests, row.ServedTokens)
	}
	return w.Flush()
}

func (a *app) zones() error {
	w := a.table()
	fmt.Fprintln(w, "机房\t节点\t就绪\t显存\t已用\t空闲槽")
	for _, row := range a.report.Zones() {
		fmt.Fprintf(w, "%s\t%d\t%d\t%d GiB\t%d GiB\t%d\n",
			row.Zone, row.Nodes, row.ReadyNodes, row.MemoryGiB, row.UsedGiB, row.Slots)
	}
	return w.Flush()
}

func (a *app) tenants() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t档位\t额度\t已用\t剩余\t占比\t拒绝\t耗尽")
	for _, row := range a.report.Tenants() {
		spent := "否"
		if row.Exhausted {
			spent = "是"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\t%d%%\t%d\t%s\n",
			row.TenantID, row.Name, row.Tier, row.Allowance,
			row.Spent, row.Left, row.UsedPercent, row.Refused, spent)
	}
	return w.Flush()
}

func (a *app) requests(tenantID, versionID string) error {
	if tenantID != "" {
		if _, err := a.store.Tenant(tenantID); err != nil {
			return err
		}
	}
	if versionID != "" {
		if _, err := a.store.Version(versionID); err != nil {
			return err
		}
	}
	w := a.table()
	fmt.Fprintln(w, "编号\t租户\t版本\t节点\t时刻\t提示词\t请求\t生成\t状态\t码")
	for _, request := range a.store.ListRequests(store.RequestFilter{
		TenantID:  tenantID,
		VersionID: versionID,
	}) {
		node := request.NodeID
		if node == "" {
			node = "-"
		}
		code := request.Code
		if code == "" {
			code = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\n",
			request.ID, request.TenantID, request.VersionID, node,
			model.Stamp(request.SentAt), request.PromptTokens, request.NewTokens,
			request.ServedTokens, model.RequestStateLabel(request.State), code)
	}
	return w.Flush()
}

func (a *app) queue() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t租户\t版本\t时刻\t提示词\t请求\t状态")
	open := 0
	for _, request := range a.store.ListRequests(store.RequestFilter{Open: true}) {
		open++
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%d\t%s\n",
			request.ID, request.TenantID, request.VersionID, model.Stamp(request.SentAt),
			request.PromptTokens, request.NewTokens, model.RequestStateLabel(request.State))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "共 %d 条在途\n", open)
	return nil
}

func (a *app) windows() error {
	w := a.table()
	fmt.Fprintln(w, "窗口\t时\t请求\t提示词\t生成\t合计\t完成\t拒绝")
	for _, bucket := range a.report.Windows() {
		fmt.Fprintf(w, "%s\t%02d\t%d\t%d\t%d\t%d\t%d\t%d\n",
			bucket.Label, bucket.Hour, bucket.Requests, bucket.PromptTokens,
			bucket.ServedTokens, bucket.TotalTokens(), bucket.Served, bucket.Refused)
	}
	return w.Flush()
}

func (a *app) day() error {
	totals := a.report.Day()
	fmt.Fprintf(a.out, "窗口 %d 个，覆盖请求 %d 条，未覆盖 %d 条\n",
		totals.Windows, totals.Requests, totals.Uncovered)
	fmt.Fprintf(a.out, "提示词 %d token，生成 %d token，合计 %d token\n",
		totals.PromptTokens, totals.ServedTokens, totals.TotalTokens())
	fmt.Fprintf(a.out, "完成 %d 条，拒绝 %d 条，有请求的窗口 %d 个\n",
		totals.Served, totals.Refused, totals.Busy)
	return nil
}

func (a *app) codes() error {
	w := a.table()
	fmt.Fprintln(w, "码\t请求数")
	for _, row := range a.report.Codes() {
		fmt.Fprintf(w, "%s\t%d\n", row.Code, row.Requests)
	}
	return w.Flush()
}

func (a *app) pages(pageNo, size int) error {
	ask := page.Ask{Number: pageNo, Size: size}
	got, err := page.OfRequests(ask, a.store.ListRequests(store.RequestFilter{}))
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "第 %d/%d 页，本页 %d 行，共 %d 行，每页 %d 行，末页 %v，不满 %v\n",
		got.Meta.Number, got.Meta.Pages, got.Meta.Rows, got.Meta.Total,
		got.Meta.Size, got.Meta.Last, got.Meta.Partial)
	w := a.table()
	fmt.Fprintln(w, "编号\t租户\t版本\t提示词\t生成\t状态")
	for _, request := range got.Items {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%s\n",
			request.ID, request.TenantID, request.VersionID,
			request.PromptTokens, request.ServedTokens,
			model.RequestStateLabel(request.State))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if blanks := page.Blanks(got.Items); blanks > 0 {
		fmt.Fprintf(a.out, "本页有 %d 行是空行\n", blanks)
	}
	return nil
}

func (a *app) runOne(requestID string, budget time.Duration) error {
	if requestID == "" {
		open := a.store.ListRequests(store.RequestFilter{Open: true})
		if len(open) == 0 {
			return errs.New(errs.CodeBadRequest, "run: nothing is waiting")
		}
		requestID = open[0].ID
	}
	result, err := a.serve.Run(context.Background(), requestID, budget)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s 在 %s 上请求 %d token，提示词 %d token\n",
		result.RequestID, result.NodeID, result.Asked, result.PromptTokens)
	fmt.Fprintf(a.out, "是否跑满 %v", result.Complete)
	if result.Code != "" {
		fmt.Fprintf(a.out, "，中止于 %s：%s", result.Code, result.Detail)
		fmt.Fprintf(a.out, "，是否为时钟到点 %v", result.FromDeadline)
	}
	fmt.Fprintln(a.out)
	return nil
}

func (a *app) exportOne(name string) error {
	report := export.Report(name)
	if !export.KnownReport(report) {
		return errs.New(errs.CodeBadRequest, "export: unknown report %q", name)
	}
	sink := export.NewBuffer()
	written, err := a.export.Write(sink, report)
	if err != nil {
		return err
	}
	fmt.Fprint(a.out, sink.String())
	fmt.Fprintf(a.out, "报表 %s 共 %d 行 %d 字节\n", written.Report, written.Lines, written.Bytes)
	return nil
}

// handler builds the HTTP handler of the service.
func (a *app) handler(logger *log.Logger) http.Handler {
	return api.NewServer(api.Deps{
		Store:  a.store,
		Quota:  a.quota,
		Window: a.window,
		Serve:  a.serve,
		Export: a.export,
		Report: a.report,
		Logger: logger,
	})
}

func (a *app) serveHTTP(addr string) error {
	logger := log.New(os.Stderr, "tuili ", log.LstdFlags)
	server := &http.Server{
		Addr:              addr,
		Handler:           a.handler(logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Printf("listening on %s", addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}
