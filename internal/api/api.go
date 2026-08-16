// Package api exposes the inference service's use cases over HTTP.
//
// The operator of a request is read off the X-Operator header. A request that
// changes something without one is refused rather than booked to nobody.
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"tuili/internal/errs"
	"tuili/internal/export"
	"tuili/internal/model"
	"tuili/internal/page"
	"tuili/internal/quota"
	"tuili/internal/report"
	"tuili/internal/serve"
	"tuili/internal/store"
	"tuili/internal/window"
)

// OperatorHeader is the header the operator of a request rides in on.
const OperatorHeader = "X-Operator"

// RunBudget is how long a run started over HTTP is given.
const RunBudget = 2 * time.Second

// Deps are the services the HTTP layer talks to.
type Deps struct {
	Store  *store.Store
	Quota  *quota.Service
	Window *window.Service
	Serve  *serve.Service
	Export *export.Service
	Report *report.Service
	Logger *log.Logger
}

// Server is the tuili HTTP handler.
type Server struct {
	deps Deps
	mux  *http.ServeMux
}

// NewServer wires the routes.
func NewServer(deps Deps) *Server {
	s := &Server{deps: deps, mux: http.NewServeMux()}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler and turns panics into 500 responses.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			if s.deps.Logger != nil {
				s.deps.Logger.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, rec)
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"code":   string(errs.CodeServiceBusy),
				"detail": "internal error",
			})
		}
	}()
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.healthz)

	s.mux.HandleFunc("GET /api/models", s.listModels)
	s.mux.HandleFunc("GET /api/models/{id}", s.getModel)

	s.mux.HandleFunc("GET /api/versions", s.listVersions)
	s.mux.HandleFunc("GET /api/versions/{id}", s.getVersion)
	s.mux.HandleFunc("POST /api/versions/{id}/state", s.setVersionState)

	s.mux.HandleFunc("GET /api/nodes", s.listNodes)
	s.mux.HandleFunc("GET /api/nodes/{id}", s.getNode)
	s.mux.HandleFunc("POST /api/nodes/{id}/state", s.setNodeState)

	s.mux.HandleFunc("GET /api/tenants", s.listTenants)
	s.mux.HandleFunc("GET /api/tenants/{id}", s.getTenant)

	s.mux.HandleFunc("GET /api/requests", s.listRequests)
	s.mux.HandleFunc("GET /api/requests/{id}", s.getRequest)
	s.mux.HandleFunc("POST /api/requests", s.accept)
	s.mux.HandleFunc("POST /api/requests/{id}/run", s.run)
	s.mux.HandleFunc("POST /api/requests/{id}/refuse", s.refuse)

	s.mux.HandleFunc("GET /api/windows", s.listWindows)
	s.mux.HandleFunc("GET /api/windows/{stamp}", s.windowAt)

	s.mux.HandleFunc("GET /api/report/overview", s.overview)
	s.mux.HandleFunc("GET /api/report/versions", s.reportVersions)
	s.mux.HandleFunc("GET /api/report/nodes", s.reportNodes)
	s.mux.HandleFunc("GET /api/report/zones", s.zones)
	s.mux.HandleFunc("GET /api/report/tenants", s.reportTenants)
	s.mux.HandleFunc("GET /api/report/codes", s.codes)
	s.mux.HandleFunc("GET /api/report/day", s.day)
	s.mux.HandleFunc("GET /api/report/export/{report}", s.exportReport)
}

// operator reads who is behind a request, refusing one that carries nobody.
func (s *Server) operator(r *http.Request) (string, error) {
	operator := r.Header.Get(OperatorHeader)
	if operator == "" {
		return "", errs.New(errs.CodeBadRequest,
			"the request carries no %s header", OperatorHeader)
	}
	return operator, nil
}

// ask reads the pager off a request's query.
func ask(r *http.Request) (page.Ask, error) {
	q := r.URL.Query()
	out := page.Ask{}
	if raw := q.Get("page"); raw != "" {
		number, err := strconv.Atoi(raw)
		if err != nil {
			return page.Ask{}, errs.New(errs.CodeBadRequest, "page: %q is not a number", raw)
		}
		out.Number = number
	}
	if raw := q.Get("size"); raw != "" {
		size, err := strconv.Atoi(raw)
		if err != nil {
			return page.Ask{}, errs.New(errs.CodeBadRequest, "size: %q is not a number", raw)
		}
		out.Size = size
	}
	return out, nil
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"now":    model.Stamp(s.deps.Store.Now()),
	})
}

func (s *Server) listModels(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Store.ListModels()
	views := make([]ModelView, 0, len(items))
	for _, one := range items {
		views = append(views, s.modelView(one))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": views, "count": len(views)})
}

func (s *Server) getModel(w http.ResponseWriter, r *http.Request) {
	one, err := s.deps.Store.Model(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.modelView(one))
}

func (s *Server) listVersions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items := s.deps.Store.ListVersions(store.VersionFilter{
		ModelID:   q.Get("model_id"),
		State:     model.VersionState(q.Get("state")),
		Precision: model.Precision(q.Get("precision")),
		Serving:   q.Get("serving") == "1",
	})

	pager, err := ask(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if q.Get("page") == "" && q.Get("size") == "" {
		views := make([]VersionView, 0, len(items))
		for _, version := range items {
			views = append(views, s.versionView(version))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": views, "count": len(views)})
		return
	}

	one, err := page.OfVersions(pager, items)
	if err != nil {
		writeError(w, err)
		return
	}
	views := make([]VersionView, 0, len(one.Items))
	for _, version := range one.Items {
		views = append(views, s.versionView(version))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": views, "count": len(views), "meta": one.Meta,
	})
}

func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	version, err := s.deps.Store.Version(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.versionView(version))
}

func (s *Server) setVersionState(w http.ResponseWriter, r *http.Request) {
	if _, err := s.operator(r); err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		State string `json:"state"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.deps.Store.SetVersionState(r.PathValue("id"), model.VersionState(req.State)); err != nil {
		writeError(w, err)
		return
	}
	version, err := s.deps.Store.Version(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.versionView(version))
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items := s.deps.Store.ListNodes(store.NodeFilter{
		State: model.NodeState(q.Get("state")),
		Zone:  q.Get("zone"),
		Ready: q.Get("ready") == "1",
	})
	views := make([]NodeView, 0, len(items))
	for _, node := range items {
		views = append(views, nodeView(node))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": views, "count": len(views)})
}

func (s *Server) getNode(w http.ResponseWriter, r *http.Request) {
	node, err := s.deps.Store.Node(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeView(node))
}

func (s *Server) setNodeState(w http.ResponseWriter, r *http.Request) {
	if _, err := s.operator(r); err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		State string `json:"state"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.deps.Store.SetNodeState(r.PathValue("id"), model.NodeState(req.State)); err != nil {
		writeError(w, err)
		return
	}
	node, err := s.deps.Store.Node(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeView(node))
}

func (s *Server) listTenants(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Quota.Rows()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) getTenant(w http.ResponseWriter, r *http.Request) {
	tenant, err := s.deps.Store.Tenant(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	for _, row := range s.deps.Quota.Rows() {
		if row.TenantID == tenant.ID {
			writeJSON(w, http.StatusOK, row)
			return
		}
	}
	writeError(w, errs.New(errs.CodeTenantNotFound, "tenant %s has no tally", tenant.ID))
}

func (s *Server) listRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items := s.deps.Store.ListRequests(store.RequestFilter{
		TenantID:  q.Get("tenant_id"),
		VersionID: q.Get("version_id"),
		NodeID:    q.Get("node_id"),
		State:     model.RequestState(q.Get("state")),
		Open:      q.Get("open") == "1",
	})

	pager, err := ask(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if q.Get("page") == "" && q.Get("size") == "" {
		views := make([]RequestView, 0, len(items))
		for _, request := range items {
			views = append(views, s.requestView(request))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": views, "count": len(views)})
		return
	}

	one, err := page.OfRequests(pager, items)
	if err != nil {
		writeError(w, err)
		return
	}
	views := make([]RequestView, 0, len(one.Items))
	for _, request := range one.Items {
		views = append(views, s.requestView(request))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": views, "count": len(views), "meta": one.Meta,
		"blanks": page.Blanks(one.Items),
	})
}

func (s *Server) getRequest(w http.ResponseWriter, r *http.Request) {
	request, err := s.deps.Store.Request(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.requestView(request))
}

func (s *Server) accept(w http.ResponseWriter, r *http.Request) {
	if _, err := s.operator(r); err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		TenantID     string `json:"tenant_id"`
		VersionID    string `json:"version_id"`
		PromptTokens int    `json:"prompt_tokens"`
		NewTokens    int    `json:"new_tokens"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	request, err := s.deps.Serve.Accept(serve.Order{
		TenantID:     req.TenantID,
		VersionID:    req.VersionID,
		PromptTokens: req.PromptTokens,
		NewTokens:    req.NewTokens,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.requestView(request))
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	if _, err := s.operator(r); err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		BudgetMS int `json:"budget_ms"`
	}
	if r.ContentLength > 0 {
		if err := decode(r, &req); err != nil {
			writeError(w, err)
			return
		}
	}
	budget := RunBudget
	if req.BudgetMS > 0 {
		budget = time.Duration(req.BudgetMS) * time.Millisecond
	}

	result, err := s.deps.Serve.Run(r.Context(), r.PathValue("id"), budget)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if result.Code != "" {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, result)
}

func (s *Server) refuse(w http.ResponseWriter, r *http.Request) {
	if _, err := s.operator(r); err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	request, err := s.deps.Serve.Refuse(r.PathValue("id"), errs.Code(req.Code))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.requestView(request))
}

func (s *Server) listWindows(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Window.Buckets()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) windowAt(w http.ResponseWriter, r *http.Request) {
	at, err := model.ParseStamp(r.PathValue("stamp"))
	if err != nil {
		writeError(w, errs.New(errs.CodeBadRequest,
			"stamp: %q is not an instant", r.PathValue("stamp")))
		return
	}
	bucket, err := s.deps.Window.At(at)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bucket)
}

func (s *Server) overview(w http.ResponseWriter, _ *http.Request) {
	overview := s.deps.Report.Overview()
	writeJSON(w, http.StatusOK, map[string]any{
		"now":                overview.Now,
		"models":             overview.Models,
		"versions":           overview.Versions,
		"serving_versions":   overview.ServingVersions,
		"retired_versions":   overview.RetiredVersions,
		"nodes":              overview.Nodes,
		"ready_nodes":        overview.ReadyNodes,
		"memory_gib":         overview.MemoryGiB,
		"used_gib":           overview.UsedGiB,
		"used_percent":       overview.UsedPercent(),
		"free_slots":         overview.FreeSlots,
		"tenants":            overview.Tenants,
		"requests":           overview.Requests,
		"open_requests":      overview.OpenRequests,
		"served_requests":    overview.ServedRequests,
		"refused_requests":   overview.RefusedRequests,
		"prompt_tokens":      overview.PromptTokens,
		"served_tokens":      overview.ServedTokens,
		"total_tokens":       overview.TotalTokens(),
		"allowance":          overview.Allowance,
		"spent":              overview.Spent,
		"busy_windows":       overview.BusyWindows,
		"uncovered_requests": overview.UncoveredRequests,
	})
}

func (s *Server) reportVersions(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Report.Versions()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) reportNodes(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Report.Nodes()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) zones(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Report.Zones()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) reportTenants(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Report.Tenants()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) codes(w http.ResponseWriter, _ *http.Request) {
	items := s.deps.Report.Codes()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) day(w http.ResponseWriter, _ *http.Request) {
	totals := s.deps.Report.Day()
	writeJSON(w, http.StatusOK, map[string]any{
		"windows":       totals.Windows,
		"busy":          totals.Busy,
		"requests":      totals.Requests,
		"prompt_tokens": totals.PromptTokens,
		"served_tokens": totals.ServedTokens,
		"total_tokens":  totals.TotalTokens(),
		"served":        totals.Served,
		"refused":       totals.Refused,
		"uncovered":     totals.Uncovered,
	})
}

func (s *Server) exportReport(w http.ResponseWriter, r *http.Request) {
	report := export.Report(r.PathValue("report"))
	if !export.KnownReport(report) {
		writeError(w, errs.New(errs.CodeBadRequest, "unknown report %q", report))
		return
	}
	sink := export.NewBuffer()
	written, err := s.deps.Export.Write(sink, report)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"report":      written.Report,
		"lines":       written.Lines,
		"bytes":       written.Bytes,
		"body":        sink.String(),
		"body_lines":  len(sink.Lines()),
		"sink_closed": sink.Closed(),
		"after_close": sink.AfterClose,
	})
}

func decode(r *http.Request, target any) error {
	if r.Body == nil {
		return errs.New(errs.CodeBadRequest, "decode body: empty body")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return errs.New(errs.CodeBadRequest, "decode body: %v", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error) {
	writeJSON(w, StatusFor(err), map[string]string{
		"code":   string(errs.CodeOf(err)),
		"detail": err.Error(),
	})
}

// StatusFor maps a failure onto an HTTP status code.
func StatusFor(err error) int {
	switch {
	case err == nil:
		return http.StatusOK

	case errs.Missing(err):
		return http.StatusNotFound

	case errors.Is(err, errs.AlreadyServed),
		errors.Is(err, errs.VersionRetired),
		errors.Is(err, errs.NodeDraining),
		errors.Is(err, errs.ContextTooLong),
		errors.Is(err, errs.QuotaSpent):
		return http.StatusUnprocessableEntity

	case errors.Is(err, errs.NoRoom),
		errors.Is(err, errs.QueueFull):
		return http.StatusConflict

	case errors.Is(err, errs.BudgetSpent):
		return http.StatusGatewayTimeout
	case errors.Is(err, errs.Cancelled):
		return http.StatusRequestTimeout
	case errors.Is(err, errs.ServiceBusy):
		return http.StatusServiceUnavailable
	case errors.Is(err, errs.BadRequest):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
