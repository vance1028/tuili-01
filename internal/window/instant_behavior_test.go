package window_test

import (
	"testing"
	"time"

	"tuili/internal/model"
	"tuili/internal/seed"
	"tuili/internal/store"
	"tuili/internal/window"
)

// newWindows builds a window service on the demo data set.
func newWindows(t *testing.T) (*window.Service, *store.Store) {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	return window.NewService(st), st
}

// parsed reads an instant off the text a client would have written.
func parsed(t *testing.T, hour, minute int) time.Time {
	t.Helper()
	at, err := model.ParseStamp(seed.SentAtText(hour, minute))
	if err != nil {
		t.Fatalf("parse the stamp of %02d:%02d: %v", hour, minute, err)
	}
	return at
}

func TestWindowInstantParsedTextIsNotTheSameStruct(t *testing.T) {
	// This is the ground the whole package stands on: a timestamp parsed out of a
	// client's text stands for the very same instant as one built here, and is not
	// the same struct. Anything that compares instants therefore has to use Equal.
	built := model.At(2026, time.August, 16, 9, 0)
	fromText := parsed(t, 9, 0)

	if !fromText.Equal(built) {
		t.Fatalf("%s and %s are not the same instant", fromText, built)
	}
	if fromText == built {
		t.Fatal("the parsed instant turned out to be the same struct, " +
			"so this suite would not be testing anything")
	}
	if fromText.Location() == built.Location() {
		t.Error("the parsed instant carries the very same zone")
	}
	if fromText.Unix() != built.Unix() {
		t.Errorf("the two instants are %d and %d seconds past the epoch",
			fromText.Unix(), built.Unix())
	}
}

func TestWindowInstantContainsTheInstantThatOpensIt(t *testing.T) {
	w := window.Of(model.At(2026, time.August, 16, 9, 0))

	cases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"the instant it opens on, built here", model.At(2026, time.August, 16, 9, 0), true},
		{"the instant it opens on, parsed from text", parsed(t, 9, 0), true},
		{"a minute in, parsed from text", parsed(t, 9, 1), true},
		{"the last minute, parsed from text", parsed(t, 9, 59), true},
		{"the instant it closes on, parsed from text", parsed(t, 10, 0), false},
		{"the minute before it, parsed from text", parsed(t, 8, 59), false},
	}
	for _, tc := range cases {
		if got := w.Contains(tc.at); got != tc.want {
			t.Errorf("%s: Contains = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWindowInstantOpensAt(t *testing.T) {
	w := window.Of(model.At(2026, time.August, 16, 11, 0))

	if !w.OpensAt(parsed(t, 11, 0)) {
		t.Error("the window does not open on the instant it opens on")
	}
	if w.OpensAt(parsed(t, 11, 1)) {
		t.Error("the window opens on a minute past its start")
	}
	if w.OpensAt(parsed(t, 12, 0)) {
		t.Error("the window opens on the instant it closes on")
	}
}

func TestWindowInstantSameSpan(t *testing.T) {
	built := window.Of(model.At(2026, time.August, 16, 13, 0))
	fromText := window.Of(parsed(t, 13, 0))

	if !built.Same(fromText) {
		t.Errorf("%s and %s are not the same window", built.Label(), fromText.Label())
	}
	if !fromText.Same(built) {
		t.Error("Same does not hold the other way round")
	}
	if built.Same(window.Of(parsed(t, 14, 0))) {
		t.Error("two different windows counted as the same")
	}
}

func TestWindowInstantFindsAWindowByItsOpeningStamp(t *testing.T) {
	service, _ := newWindows(t)

	day := service.Day()
	if len(day) != 24 {
		t.Fatalf("the day has %d window(s), want 24", len(day))
	}

	for _, hour := range []int{0, 9, 11, 13, 14, 23} {
		at := window.Find(day, parsed(t, hour, 0))
		if at != hour {
			t.Errorf("the window opening at %02d:00 is at index %d, want %d", hour, at, hour)
		}
	}
	if got := window.Find(day, parsed(t, 9, 30)); got != -1 {
		t.Errorf("a stamp inside a window found index %d, want -1", got)
	}
}

func TestWindowInstantIndexOfCoversTheEdge(t *testing.T) {
	service, _ := newWindows(t)

	day := service.Day()
	cases := []struct {
		hour   int
		minute int
		want   int
	}{
		{9, 0, 9},
		{9, 24, 9},
		{9, 59, 9},
		{10, 0, 10},
		{11, 0, 11},
		{13, 0, 13},
		{14, 30, 14},
		{23, 59, 23},
	}
	for _, tc := range cases {
		got := window.IndexOf(day, parsed(t, tc.hour, tc.minute))
		if got != tc.want {
			t.Errorf("%02d:%02d falls in window %d, want %d", tc.hour, tc.minute, got, tc.want)
		}
	}
}

func TestWindowInstantDedupeUsesTheSpan(t *testing.T) {
	windows := []window.Window{
		window.Of(model.At(2026, time.August, 16, 9, 0)),
		window.Of(parsed(t, 9, 0)),
		window.Of(parsed(t, 9, 30)),
		window.Of(model.At(2026, time.August, 16, 10, 0)),
		window.Of(parsed(t, 10, 0)),
	}
	kept := window.Dedupe(windows)
	if len(kept) != 2 {
		labels := make([]string, 0, len(kept))
		for _, w := range kept {
			labels = append(labels, w.Label())
		}
		t.Fatalf("%d window(s) kept, want 2: %v", len(kept), labels)
	}
	if kept[0].Hour() != 9 || kept[1].Hour() != 10 {
		t.Errorf("kept the %02d:00 and %02d:00 windows", kept[0].Hour(), kept[1].Hour())
	}
}

func TestWindowInstantBucketsCountTheBoundaryRequests(t *testing.T) {
	service, _ := newWindows(t)

	// Every request of the demo data set falls in a window of the day, including
	// RQ-0001, RQ-0004 and RQ-0007, which arrived exactly as a window opened.
	if got := service.Covered(); got != 10 {
		t.Errorf("%d request(s) fall in a window, want 10", got)
	}
	if left := service.Uncovered(); len(left) != 0 {
		ids := make([]string, 0, len(left))
		for _, one := range left {
			ids = append(ids, one.ID)
		}
		t.Errorf("%d request(s) fall outside every window: %v", len(left), ids)
	}

	buckets := service.Buckets()
	if len(buckets) != 6 {
		labels := make([]string, 0, len(buckets))
		for _, bucket := range buckets {
			labels = append(labels, bucket.Label)
		}
		t.Fatalf("%d busy window(s), want 6: %v", len(buckets), labels)
	}

	byHour := map[int]int{}
	for _, bucket := range buckets {
		byHour[bucket.Hour] = bucket.Requests
	}
	want := map[int]int{9: 2, 10: 1, 11: 2, 12: 1, 13: 2, 14: 2}
	for hour, requests := range want {
		if byHour[hour] != requests {
			t.Errorf("the %02d:00 window holds %d request(s), want %d",
				hour, byHour[hour], requests)
		}
	}
}

func TestWindowInstantBucketAtAnOpeningStamp(t *testing.T) {
	service, _ := newWindows(t)

	bucket, err := service.At(parsed(t, 11, 0))
	if err != nil {
		t.Fatalf("the 11:00 bucket: %v", err)
	}
	if bucket.Hour != 11 || bucket.Requests != 2 {
		t.Errorf("the 11:00 bucket holds %d request(s) at hour %d, want 2 at 11",
			bucket.Requests, bucket.Hour)
	}
	if bucket.PromptTokens != 4736 {
		t.Errorf("the 11:00 bucket moved %d prompt token(s), want 4736", bucket.PromptTokens)
	}

	if _, err := service.At(parsed(t, 9, 30)); err == nil {
		t.Error("a stamp that opens no window found a bucket all the same")
	}
}

func TestWindowInstantDayTotals(t *testing.T) {
	service, _ := newWindows(t)

	totals := service.Totals()
	want := map[string][2]int{
		"windows":       {totals.Windows, 24},
		"busy":          {totals.Busy, 6},
		"requests":      {totals.Requests, 10},
		"prompt_tokens": {totals.PromptTokens, 17264},
		"served_tokens": {totals.ServedTokens, 2904},
		"served":        {totals.Served, 7},
		"refused":       {totals.Refused, 1},
		"uncovered":     {totals.Uncovered, 0},
		"total_tokens":  {totals.TotalTokens(), 20168},
	}
	for name, pair := range want {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
}

func TestWindowInstantSeriesAndRefusals(t *testing.T) {
	from := model.At(2026, time.August, 16, 9, 0)
	to := model.At(2026, time.August, 16, 12, 0)

	series, err := window.Series(from, to)
	if err != nil {
		t.Fatalf("series: %v", err)
	}
	if len(series) != 3 {
		t.Fatalf("%d window(s), want 3", len(series))
	}
	if !series[0].OpensAt(parsed(t, 9, 0)) {
		t.Error("the first window does not open at 09:00")
	}
	if !series[2].OpensAt(parsed(t, 11, 0)) {
		t.Error("the last window does not open at 11:00")
	}

	if _, err := window.Series(to, from); err == nil {
		t.Error("a series that ends before it starts was built")
	}
	if _, err := window.Series(from, from); err == nil {
		t.Error("a series of no length was built")
	}
}
