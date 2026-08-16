package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tuili/internal/api"
	"tuili/internal/export"
	"tuili/internal/quota"
	"tuili/internal/report"
	"tuili/internal/seed"
	"tuili/internal/serve"
	"tuili/internal/store"
	"tuili/internal/window"
)

// newServer builds a server on the demo data set.
func newServer(t *testing.T) (*api.Server, *store.Store) {
	t.Helper()
	st := store.New(seed.Now())
	if err := seed.Load(st); err != nil {
		t.Fatalf("load the demo data set: %v", err)
	}
	quotas := quota.New(st)
	quotas.LoadFromBooks()
	windows := window.NewService(st)

	return api.NewServer(api.Deps{
		Store:  st,
		Quota:  quotas,
		Window: windows,
		Serve:  serve.New(st, quotas),
		Export: export.New(st, quotas, windows),
		Report: report.New(st, quotas, windows),
	}), st
}

// do runs one request without an operator header.
func do(t *testing.T, server *api.Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	return send(t, server, method, target, body, "")
}

// asOperator runs one request as a named operator.
func asOperator(t *testing.T, server *api.Server, method, target, body, operator string) *httptest.ResponseRecorder {
	t.Helper()
	return send(t, server, method, target, body, operator)
}

// send runs one request, putting an operator header on it when one is given.
func send(t *testing.T, server *api.Server, method, target, body, operator string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if operator != "" {
		req.Header.Set(api.OperatorHeader, operator)
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	return rec
}

// getJSON runs a GET and decodes the response into target.
func getJSON(t *testing.T, server *api.Server, path string, target any) *httptest.ResponseRecorder {
	t.Helper()
	rec := do(t, server, http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s answered %d: %s", path, rec.Code, rec.Body.String())
	}
	if target != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
			t.Fatalf("GET %s: decode %s: %v", path, rec.Body.String(), err)
		}
	}
	return rec
}

// postJSON runs a POST as an operator and insists on a status code.
func postJSON(t *testing.T, server *api.Server, path, body, operator string, want int, target any) *httptest.ResponseRecorder {
	t.Helper()
	rec := asOperator(t, server, http.MethodPost, path, body, operator)
	if rec.Code != want {
		t.Fatalf("POST %s answered %d, want %d: %s", path, rec.Code, want, rec.Body.String())
	}
	if target != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
			t.Fatalf("POST %s: decode %s: %v", path, rec.Body.String(), err)
		}
	}
	return rec
}

// errorBody is the shape the server writes for a failure.
type errorBody struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// decodeError decodes a failure response.
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode the failure %s: %v", rec.Body.String(), err)
	}
	return body
}

// listBody is the shape the server writes for a listing.
type listBody struct {
	Count int             `json:"count"`
	Items json.RawMessage `json:"items"`
}

// pagedBody is the shape the server writes for a paged listing.
type pagedBody struct {
	Meta struct {
		Number  int  `json:"number"`
		Size    int  `json:"size"`
		Rows    int  `json:"rows"`
		Total   int  `json:"total"`
		Pages   int  `json:"pages"`
		Last    bool `json:"last"`
		Partial bool `json:"partial"`
	} `json:"meta"`
	Items []struct {
		ID string `json:"id"`
	} `json:"items"`
}

// holds reports whether text carries want.
func holds(text, want string) bool {
	return strings.Contains(text, want)
}
