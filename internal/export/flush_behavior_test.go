package export_test

import (
	"strings"
	"testing"

	"tuili/internal/export"
	"tuili/internal/quota"
	"tuili/internal/seed"
	"tuili/internal/store"
	"tuili/internal/window"
)

// newExport builds an export service on the demo data set.
func newExport(t *testing.T) (*export.Service, *store.Store) {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	quotas := quota.New(st)
	quotas.LoadFromBooks()
	return export.New(st, quotas, window.NewService(st)), st
}

func TestExportFlushGetsTheWholeReportThrough(t *testing.T) {
	service, _ := newExport(t)

	sink := export.NewBuffer()
	written, err := service.Write(sink, export.ReportRequests)
	if err != nil {
		t.Fatalf("write the report: %v", err)
	}

	if !sink.Closed() {
		t.Error("the sink was left open")
	}
	if sink.AfterClose != 0 {
		t.Errorf("something was written to the sink %d time(s) after it was closed",
			sink.AfterClose)
	}

	got := sink.Lines()
	if len(got) != written.Lines {
		t.Fatalf("%d line(s) reached the sink but the report says %d were written: "+
			"the buffer has to be emptied before the sink is closed",
			len(got), written.Lines)
	}
	if len(got) == 0 {
		t.Fatal("nothing reached the sink at all")
	}
	if written.Bytes != len(sink.String()) {
		t.Errorf("the report counted %d byte(s) but %d reached the sink",
			written.Bytes, len(sink.String()))
	}
}

func TestExportFlushGetsTheTailThrough(t *testing.T) {
	service, _ := newExport(t)

	// The requests report is longer than the writer holds, so its first chunks reach
	// the sink on their own and only the tail depends on the flush.
	sink := export.NewBuffer()
	written, err := service.Write(sink, export.ReportRequests)
	if err != nil {
		t.Fatalf("write the report: %v", err)
	}
	if written.Bytes <= export.BufferBytes {
		t.Fatalf("the report is %d byte(s), which does not outgrow the %d byte writer",
			written.Bytes, export.BufferBytes)
	}

	lines := sink.Lines()
	if len(lines) != written.Lines {
		t.Fatalf("%d of %d line(s) reached the sink", len(lines), written.Lines)
	}

	// The last request of the books has to be on the last line.
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, seed.RunningRequestID) {
		t.Errorf("the last line is %q, want the one about %s", last, seed.RunningRequestID)
	}
	if !strings.HasSuffix(sink.String(), "\n") {
		t.Error("the report does not end with a newline")
	}
}

func TestExportFlushOfEveryReport(t *testing.T) {
	service, _ := newExport(t)

	reports := export.Reports()
	if len(reports) != 4 {
		t.Fatalf("%d report(s), want 4", len(reports))
	}
	for _, report := range reports {
		sink := export.NewBuffer()
		written, err := service.Write(sink, report)
		if err != nil {
			t.Errorf("write %s: %v", report, err)
			continue
		}
		if written.Report != report {
			t.Errorf("write %s came back about %s", report, written.Report)
		}
		if got := len(sink.Lines()); got != written.Lines {
			t.Errorf("%s: %d of %d line(s) reached the sink", report, got, written.Lines)
		}
		if sink.AfterClose != 0 {
			t.Errorf("%s: something was written after the close %d time(s)",
				report, sink.AfterClose)
		}
		if !sink.Closed() {
			t.Errorf("%s: the sink was left open", report)
		}
		if written.Lines < 2 {
			t.Errorf("%s came to %d line(s), want a header and some rows", report, written.Lines)
		}
	}
}

func TestExportFlushOfAReportShorterThanTheWriter(t *testing.T) {
	service, _ := newExport(t)

	// A short report never fills the writer, so every byte of it depends on the
	// flush. Nothing at all would reach a sink that was closed first.
	sink := export.NewBuffer()
	written, err := service.Write(sink, export.ReportNodes)
	if err != nil {
		t.Fatalf("write the report: %v", err)
	}
	if got := len(sink.Lines()); got != written.Lines {
		t.Fatalf("%d of %d line(s) reached the sink", got, written.Lines)
	}
	if sink.String() == "" {
		t.Fatal("nothing reached the sink")
	}
}

func TestExportFlushWritesEveryReportInOneGo(t *testing.T) {
	service, _ := newExport(t)

	sinks := map[export.Report]*export.Buffer{}
	all, err := service.WriteAll(func(report export.Report) export.Sink {
		sink := export.NewBuffer()
		sinks[report] = sink
		return sink
	})
	if err != nil {
		t.Fatalf("write every report: %v", err)
	}
	if len(all) != len(export.Reports()) {
		t.Fatalf("%d report(s) written, want %d", len(all), len(export.Reports()))
	}
	for _, written := range all {
		sink, ok := sinks[written.Report]
		if !ok {
			t.Errorf("%s was written to no sink of ours", written.Report)
			continue
		}
		if got := len(sink.Lines()); got != written.Lines {
			t.Errorf("%s: %d of %d line(s) reached the sink", written.Report, got, written.Lines)
		}
		if sink.AfterClose != 0 {
			t.Errorf("%s: something was written after the close", written.Report)
		}
	}
}

func TestExportFlushLeavesTheSinkClosedEvenOnAShortReport(t *testing.T) {
	service, _ := newExport(t)

	for _, report := range export.Reports() {
		sink := export.NewBuffer()
		if _, err := service.Write(sink, report); err != nil {
			t.Fatalf("write %s: %v", report, err)
		}
		if !sink.Closed() {
			t.Errorf("%s left the sink open", report)
		}
		// And nothing may reach it afterwards.
		if _, err := sink.Write([]byte("late")); err == nil {
			t.Errorf("%s: the closed sink took another write", report)
		}
	}
}

func TestExportFlushHeaderIsTheFirstLine(t *testing.T) {
	service, _ := newExport(t)

	want := map[export.Report]string{
		export.ReportRequests: "request",
		export.ReportTenants:  "tenant",
		export.ReportNodes:    "node",
		export.ReportWindows:  "window",
	}
	for report, head := range want {
		sink := export.NewBuffer()
		if _, err := service.Write(sink, report); err != nil {
			t.Fatalf("write %s: %v", report, err)
		}
		lines := sink.Lines()
		if len(lines) == 0 {
			t.Errorf("%s reached the sink empty", report)
			continue
		}
		if !strings.HasPrefix(lines[0], head) {
			t.Errorf("%s starts with %q, want a header starting %q", report, lines[0], head)
		}
	}
}

func TestExportFlushRefusals(t *testing.T) {
	service, _ := newExport(t)

	if _, err := service.Write(nil, export.ReportRequests); err == nil {
		t.Error("a report was written to no sink at all")
	}
	if _, err := service.Write(export.NewBuffer(), "nonsense"); err == nil {
		t.Error("a report nobody knows was written")
	}
	if export.KnownReport("nonsense") {
		t.Error("nonsense passed as a report")
	}
	for _, report := range export.Reports() {
		if !export.KnownReport(report) {
			t.Errorf("%s is not a known report", report)
		}
	}
}
