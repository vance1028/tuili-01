// Package export writes the service's books out as a report.
//
// A report goes through a buffered writer into a sink that has to be closed. Go
// runs deferred calls last registered first, so the close has to be registered
// before the flush: that way the flush runs first and the buffer is emptied into a
// sink that is still open. Registering them the other way round closes the sink
// first and the flush then has nothing to write into, which silently loses
// whatever was still sitting in the buffer — the tail of the report.
package export

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/quota"
	"tuili/internal/store"
	"tuili/internal/window"
)

// BufferBytes is how much the writer holds before it has to go to the sink.
//
// It is deliberately small: a report longer than this is exactly the case where
// the order of the flush and the close decides whether the tail survives.
const BufferBytes = 256

// Sink is somewhere a report can be written and then closed.
type Sink interface {
	io.Writer
	// Close finishes the sink off. Nothing may be written after it.
	Close() error
}

// Buffer is a Sink that keeps what was written to it in memory.
type Buffer struct {
	text   strings.Builder
	closed bool
	// Writes counts how many times the sink was written to.
	Writes int
	// AfterClose counts how many times it was written to once closed.
	AfterClose int
}

// NewBuffer builds an empty in memory sink.
func NewBuffer() *Buffer {
	return &Buffer{}
}

// Write implements io.Writer, refusing anything written after the close.
func (b *Buffer) Write(p []byte) (int, error) {
	if b.closed {
		b.AfterClose++
		return 0, errs.New(errs.CodeBadRequest, "the sink is closed")
	}
	b.Writes++
	return b.text.Write(p)
}

// Close finishes the sink off.
func (b *Buffer) Close() error {
	b.closed = true
	return nil
}

// Closed reports whether the sink has been finished off.
func (b *Buffer) Closed() bool {
	return b.closed
}

// String returns everything that reached the sink.
func (b *Buffer) String() string {
	return b.text.String()
}

// Lines returns everything that reached the sink, split into lines and with the
// trailing empty one dropped.
func (b *Buffer) Lines() []string {
	text := strings.TrimSuffix(b.text.String(), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// Service writes the reports.
type Service struct {
	store  *store.Store
	quota  *quota.Service
	window *window.Service
}

// New builds an export service.
func New(st *store.Store, quotas *quota.Service, windows *window.Service) *Service {
	return &Service{store: st, quota: quotas, window: windows}
}

// Report names one of the reports the service can write.
type Report string

// The reports the service can write.
const (
	// ReportRequests is every request, one per line.
	ReportRequests Report = "requests"
	// ReportTenants is what every tenant has used.
	ReportTenants Report = "tenants"
	// ReportNodes is where every serving node stands.
	ReportNodes Report = "nodes"
	// ReportWindows is what every billing window moved.
	ReportWindows Report = "windows"
)

// Reports returns the reports the service can write, in a fixed order.
func Reports() []Report {
	return []Report{ReportRequests, ReportTenants, ReportNodes, ReportWindows}
}

// KnownReport reports whether a report is one of ours.
func KnownReport(report Report) bool {
	for _, one := range Reports() {
		if one == report {
			return true
		}
	}
	return false
}

// Written is what one export produced.
type Written struct {
	Report Report `json:"report"`
	// Lines is how many lines the report came to.
	Lines int `json:"lines"`
	// Bytes is how long the report is.
	Bytes int `json:"bytes"`
}

// Write writes one report into a sink and finishes the sink off.
//
// The close is registered first so that it runs last: deferred calls go last
// registered first, so the flush below empties the buffer while the sink is still
// open.
func (s *Service) Write(sink Sink, report Report) (written Written, err error) {
	if sink == nil {
		return Written{}, errs.New(errs.CodeBadRequest, "write %s: no sink", report)
	}
	if !KnownReport(report) {
		return Written{}, errs.New(errs.CodeBadRequest, "unknown report %q", report)
	}

	defer func() {
		if closeErr := sink.Close(); closeErr != nil && err == nil {
			err = errs.Wrap(errs.CodeBadRequest, closeErr, "write %s: close the sink", report)
		}
	}()

	out := bufio.NewWriterSize(sink, BufferBytes)
	defer func() {
		if flushErr := out.Flush(); flushErr != nil && err == nil {
			err = errs.Wrap(errs.CodeBadRequest, flushErr, "write %s: flush the buffer", report)
		}
	}()

	lines := s.lines(report)
	bytes := 0
	for _, line := range lines {
		n, writeErr := fmt.Fprintln(out, line)
		bytes += n
		if writeErr != nil {
			return Written{}, errs.Wrap(errs.CodeBadRequest, writeErr, "write %s", report)
		}
	}
	return Written{Report: report, Lines: len(lines), Bytes: bytes}, nil
}

// lines builds the body of one report.
func (s *Service) lines(report Report) []string {
	switch report {
	case ReportRequests:
		return s.requestLines()
	case ReportTenants:
		return s.tenantLines()
	case ReportNodes:
		return s.nodeLines()
	case ReportWindows:
		return s.windowLines()
	default:
		return nil
	}
}

// requestLines builds the request report, one line per request.
func (s *Service) requestLines() []string {
	requests := s.store.ListRequests(store.RequestFilter{})
	out := make([]string, 0, len(requests)+1)
	out = append(out, "request\ttenant\tversion\tnode\tprompt\tserved\tstate")
	for _, request := range requests {
		node := request.NodeID
		if node == "" {
			node = "-"
		}
		out = append(out, fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%d\t%s",
			request.ID, request.TenantID, request.VersionID, node,
			request.PromptTokens, request.ServedTokens,
			model.RequestStateLabel(request.State)))
	}
	return out
}

// tenantLines builds the tenant report, one line per tenant.
func (s *Service) tenantLines() []string {
	rows := s.quota.Rows()
	out := make([]string, 0, len(rows)+1)
	out = append(out, "tenant\tname\ttier\tallowance\tspent\tleft\tused")
	for _, row := range rows {
		out = append(out, fmt.Sprintf("%s\t%s\t%s\t%d\t%d\t%d\t%d%%",
			row.TenantID, row.Name, row.Tier,
			row.Allowance, row.Spent, row.Left, row.UsedPercent))
	}
	return out
}

// nodeLines builds the node report, one line per serving node.
func (s *Service) nodeLines() []string {
	nodes := s.store.ListNodes(store.NodeFilter{})
	out := make([]string, 0, len(nodes)+1)
	out = append(out, "node\tname\tzone\tstate\tmemory\tused\tslots")
	for _, node := range nodes {
		out = append(out, fmt.Sprintf("%s\t%s\t%s\t%s\t%dGiB\t%dGiB\t%d",
			node.ID, node.Name, node.Zone, model.NodeStateLabel(node.State),
			node.MemoryGiB, node.UsedGiB, node.Slots()))
	}
	return out
}

// windowLines builds the window report, one line per billing window.
func (s *Service) windowLines() []string {
	buckets := s.window.Buckets()
	out := make([]string, 0, len(buckets)+1)
	out = append(out, "window\thour\trequests\tprompt\tserved\ttotal")
	for _, bucket := range buckets {
		out = append(out, fmt.Sprintf("%s\t%02d\t%d\t%d\t%d\t%d",
			bucket.Label, bucket.Hour, bucket.Requests,
			bucket.PromptTokens, bucket.ServedTokens, bucket.TotalTokens()))
	}
	return out
}

// WriteAll writes every report into a sink of its own and hands back what each
// one produced, in report order.
func (s *Service) WriteAll(open func(Report) Sink) ([]Written, error) {
	if open == nil {
		return nil, errs.New(errs.CodeBadRequest, "write all: no sink to open")
	}
	out := make([]Written, 0, len(Reports()))
	for _, report := range Reports() {
		sink := open(report)
		if sink == nil {
			return nil, errs.New(errs.CodeBadRequest, "write all: no sink for %s", report)
		}
		written, err := s.Write(sink, report)
		if err != nil {
			return nil, err
		}
		out = append(out, written)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Report < out[j].Report })
	return out, nil
}
