// Package window cuts the service's day into the windows it bills by.
//
// A window is a half open span of instants. The instants it is compared against
// mostly arrive as text and are parsed with whatever offset the client wrote, so
// the value that comes back carries a zone of its own making. Two such values can
// stand for the very same instant and still not be the same struct, which is why
// everything here compares instants with Equal, Before and After and never with
// == or !=.
package window

import (
	"fmt"
	"sort"
	"time"

	"tuili/internal/errs"
	"tuili/internal/model"
	"tuili/internal/store"
)

// Span is how long one billing window lasts.
const Span = time.Hour

// Window is one half open span of instants the service bills by.
type Window struct {
	// Start is the first instant the window covers.
	Start time.Time `json:"start"`
	// End is the first instant after it.
	End time.Time `json:"end"`
}

// Of builds the window that covers an instant.
func Of(t time.Time) Window {
	local := t.In(model.Beijing)
	start := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, model.Beijing)
	return Window{Start: start, End: start.Add(Span)}
}

// Label renders the window the way the books print it.
func (w Window) Label() string {
	return fmt.Sprintf("%s~%s", model.Stamp(w.Start), w.End.In(model.Beijing).Format("15:04"))
}

// Hour returns the hour of the day the window opens on.
func (w Window) Hour() int {
	return w.Start.In(model.Beijing).Hour()
}

// Contains reports whether an instant falls inside the window.
//
// The window is half open, so the instant that opens it counts and the one that
// closes it does not. The opening instant is matched with Equal: a timestamp
// parsed out of a client's text stands for the same instant as the constructed
// boundary without being the same struct.
func (w Window) Contains(t time.Time) bool {
	if t.Equal(w.Start) {
		return true
	}
	return t.After(w.Start) && t.Before(w.End)
}

// Same reports whether two windows cover the same span.
//
// Compared with Equal for the same reason Contains uses it: a window rebuilt from
// parsed text has to count as the same window as one built here.
func (w Window) Same(other Window) bool {
	return w.Start.Equal(other.Start) && w.End.Equal(other.End)
}

// OpensAt reports whether the window opens on an instant.
func (w Window) OpensAt(t time.Time) bool {
	return w.Start.Equal(t)
}

// Before reports whether the window closes at or before an instant.
func (w Window) Before(t time.Time) bool {
	return !w.End.After(t)
}

// Series builds the windows that cover a span, oldest first.
func Series(from, to time.Time) ([]Window, error) {
	if !to.After(from) {
		return nil, errs.New(errs.CodeBadRequest, "window series: %s is not before %s",
			model.Stamp(from), model.Stamp(to))
	}
	out := make([]Window, 0, 8)
	for w := Of(from); w.Start.Before(to); {
		out = append(out, w)
		w = Window{Start: w.End, End: w.End.Add(Span)}
	}
	return out, nil
}

// IndexOf returns which window of a series covers an instant, or -1 when none
// does.
func IndexOf(windows []Window, t time.Time) int {
	for i, w := range windows {
		if w.Contains(t) {
			return i
		}
	}
	return -1
}

// Find returns the window of a series that opens on an instant, or -1 when none
// does.
//
// This is what lets a caller name a window by its opening timestamp, whatever
// offset that timestamp was written with.
func Find(windows []Window, start time.Time) int {
	for i, w := range windows {
		if w.OpensAt(start) {
			return i
		}
	}
	return -1
}

// Dedupe drops the windows of a series that cover a span an earlier one already
// covers, keeping the order.
func Dedupe(windows []Window) []Window {
	out := make([]Window, 0, len(windows))
	for _, w := range windows {
		seen := false
		for _, kept := range out {
			if kept.Same(w) {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, w)
		}
	}
	return out
}

// Sort puts a series of windows in order, oldest first.
func Sort(windows []Window) {
	sort.Slice(windows, func(i, j int) bool { return windows[i].Start.Before(windows[j].Start) })
}

// Bucket is one window with the requests that fall in it.
type Bucket struct {
	Window Window `json:"window"`
	// Label is the window the way the books print it.
	Label string `json:"label"`
	// Hour is the hour of the day the window opens on.
	Hour int `json:"hour"`
	// Requests is how many requests fall in it.
	Requests int `json:"requests"`
	// PromptTokens is how many prompt tokens those moved.
	PromptTokens int `json:"prompt_tokens"`
	// ServedTokens is how many produced tokens those moved.
	ServedTokens int `json:"served_tokens"`
	// Served is how many of them were answered.
	Served int `json:"served"`
	// Refused is how many were turned away.
	Refused int `json:"refused"`
}

// TotalTokens returns how many tokens the bucket moved altogether.
func (b Bucket) TotalTokens() int {
	return b.PromptTokens + b.ServedTokens
}

// Bucketise sorts requests into the windows of a series.
//
// Every request that falls in a window is counted, including one stamped exactly
// on the instant a window opens.
func Bucketise(windows []Window, requests []model.Request) []Bucket {
	buckets := make([]Bucket, 0, len(windows))
	for _, w := range windows {
		buckets = append(buckets, Bucket{Window: w, Label: w.Label(), Hour: w.Hour()})
	}
	for _, request := range requests {
		at := IndexOf(windows, request.SentAt)
		if at < 0 {
			continue
		}
		bucket := &buckets[at]
		bucket.Requests++
		bucket.PromptTokens += request.PromptTokens
		bucket.ServedTokens += request.ServedTokens
		switch request.State {
		case model.RequestServed:
			bucket.Served++
		case model.RequestRefused:
			bucket.Refused++
		}
	}
	return buckets
}

// Missed returns the requests of a batch that no window of a series covers.
func Missed(windows []Window, requests []model.Request) []model.Request {
	out := make([]model.Request, 0, 4)
	for _, request := range requests {
		if IndexOf(windows, request.SentAt) < 0 {
			out = append(out, request)
		}
	}
	return out
}

// Service cuts the service's requests into billing windows.
type Service struct {
	store *store.Store
}

// NewService builds a window service.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

// Day returns the windows that cover the day the books stand on, oldest first.
func (s *Service) Day() []Window {
	now := s.store.Now().In(model.Beijing)
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, model.Beijing)
	windows, err := Series(from, from.Add(24*time.Hour))
	if err != nil {
		return nil
	}
	return windows
}

// Buckets sorts the requests on the books into the day's windows, dropping the
// windows nothing fell in.
func (s *Service) Buckets() []Bucket {
	all := Bucketise(s.Day(), s.store.ListRequests(store.RequestFilter{}))
	out := make([]Bucket, 0, len(all))
	for _, bucket := range all {
		if bucket.Requests == 0 {
			continue
		}
		out = append(out, bucket)
	}
	return out
}

// Current returns the window the books stand in.
func (s *Service) Current() Window {
	return Of(s.store.Now())
}

// At returns the bucket of the window that opens on an instant.
func (s *Service) At(start time.Time) (Bucket, error) {
	day := s.Day()
	at := Find(day, start)
	if at < 0 {
		return Bucket{}, errs.New(errs.CodeBadRequest,
			"no billing window of the day opens at %s", model.Stamp(start))
	}
	return Bucketise(day, s.store.ListRequests(store.RequestFilter{}))[at], nil
}

// Covered returns how many of the requests on the books fall in one of the day's
// windows.
func (s *Service) Covered() int {
	day := s.Day()
	covered := 0
	for _, request := range s.store.ListRequests(store.RequestFilter{}) {
		if IndexOf(day, request.SentAt) >= 0 {
			covered++
		}
	}
	return covered
}

// Uncovered returns the requests on the books that no window of the day covers.
func (s *Service) Uncovered() []model.Request {
	return Missed(s.Day(), s.store.ListRequests(store.RequestFilter{}))
}

// Totals is what the whole day moved.
type Totals struct {
	// Windows is how many windows the day has.
	Windows int `json:"windows"`
	// Busy is how many of them had requests in them.
	Busy int `json:"busy"`
	// Requests is how many requests fell in a window.
	Requests int `json:"requests"`
	// PromptTokens is how many prompt tokens those moved.
	PromptTokens int `json:"prompt_tokens"`
	// ServedTokens is how many produced tokens those moved.
	ServedTokens int `json:"served_tokens"`
	// Served is how many requests were answered.
	Served int `json:"served"`
	// Refused is how many were turned away.
	Refused int `json:"refused"`
	// Uncovered is how many fell outside every window of the day.
	Uncovered int `json:"uncovered"`
}

// TotalTokens returns how many tokens the day moved altogether.
func (t Totals) TotalTokens() int {
	return t.PromptTokens + t.ServedTokens
}

// Totals adds the whole day up.
func (s *Service) Totals() Totals {
	day := s.Day()
	totals := Totals{Windows: len(day)}
	for _, bucket := range Bucketise(day, s.store.ListRequests(store.RequestFilter{})) {
		if bucket.Requests == 0 {
			continue
		}
		totals.Busy++
		totals.Requests += bucket.Requests
		totals.PromptTokens += bucket.PromptTokens
		totals.ServedTokens += bucket.ServedTokens
		totals.Served += bucket.Served
		totals.Refused += bucket.Refused
	}
	totals.Uncovered = len(s.Uncovered())
	return totals
}
