package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcuspeh/trade_recorder/backend/app/api"
	"github.com/marcuspeh/trade_recorder/backend/app/middleware"
	"github.com/marcuspeh/trade_recorder/backend/app/services"
	"github.com/marcuspeh/trade_recorder/backend/internal/memstore"
)

var tNow = time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

type fakePinger struct {
	mu    sync.Mutex
	err   error
	calls int
}

func (p *fakePinger) PingContext(_ context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return p.err
}

func (p *fakePinger) SetErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *fakePinger) Calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// --- test environment ---

type testEnv struct {
	t               *testing.T
	now             time.Time
	pinger          *fakePinger
	ledgerBookStore *memstore.LedgerBook
	ledgerBook      *services.LedgerBookService
	router          http.Handler
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := &testEnv{
		t:      t,
		now:    tNow,
		pinger: &fakePinger{},
	}
	env.ledgerBookStore = memstore.NewLedgerBook()
	env.ledgerBook = services.NewLedgerBookService(env.ledgerBookStore, services.LedgerBookConfig{
		Now:    func() time.Time { return env.now },
		Logger: discardLogger(),
	})
	env.router = api.NewRouter(api.Deps{
		Service: env.ledgerBook,
		DB:      env.pinger,
		Logger:  discardLogger(),
	})
	return env
}

type reqOption func(*http.Request)

func withRequestID(id string) reqOption {
	return func(r *http.Request) { r.Header.Set(middleware.RequestIDHeader, id) }
}

func (e *testEnv) do(method, path string, body any, opts ...reqOption) *httptest.ResponseRecorder {
	e.t.Helper()
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rdr = strings.NewReader(b)
	case []byte:
		rdr = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, opt := range opts {
		opt(req)
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

// --- response assertion helpers ---

func decodeBodyAny(t *testing.T, rec *httptest.ResponseRecorder) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode response body %q: %v", rec.Body.String(), err)
	}
	return v
}

func decodeObject(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	v := decodeBodyAny(t, rec)
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("response body is not a JSON object: %s", rec.Body.String())
	}
	return m
}

func asMap(t *testing.T, v any, name string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected object, got %T (%v)", name, v, v)
	}
	return m
}

func asSlice(t *testing.T, v any, name string) []any {
	t.Helper()
	s, ok := v.([]any)
	if !ok {
		t.Fatalf("%s: expected array, got %T (%v)", name, v, v)
	}
	return s
}

func assertStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, want, rec.Body.String())
	}
}

func assertContentTypeJSON(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
}

func assertString(t *testing.T, m map[string]any, key, want string) {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %q missing in %v", key, m)
	}
	s, ok := v.(string)
	if !ok {
		t.Fatalf("field %q = %#v, want string %q", key, v, want)
	}
	if s != want {
		t.Fatalf("field %q = %q, want %q", key, s, want)
	}
}

func assertNum(t *testing.T, m map[string]any, key, want string) {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %q missing in %v", key, m)
	}
	n, ok := v.(json.Number)
	if !ok {
		t.Fatalf("field %q = %#v, want JSON number %q", key, v, want)
	}
	if string(n) != want {
		t.Fatalf("field %q = %s, want %s", key, n, want)
	}
}

func assertNull(t *testing.T, m map[string]any, key string) {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %q missing in %v", key, m)
	}
	if v != nil {
		t.Fatalf("field %q = %#v, want null", key, v)
	}
}

func assertNotNilString(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %q missing in %v", key, m)
	}
	s, ok := v.(string)
	if !ok || s == "" {
		t.Fatalf("field %q = %#v, want non-empty string", key, v)
	}
	return s
}

func assertStringField(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("field %q missing in %v", key, m)
	}
	s, ok := v.(string)
	if !ok {
		t.Fatalf("field %q = %#v, want string", key, v)
	}
	return s
}

func requireErrorEnvelope(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	assertStatus(t, rec, status)
	assertContentTypeJSON(t, rec)
	m := decodeObject(t, rec)
	assertString(t, m, "error", code)
	if msg, ok := m["message"].(string); !ok || msg == "" {
		t.Fatalf("error envelope message = %#v, want non-empty string", m["message"])
	}
	return m
}

func requireDetails(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	v, ok := env["details"]
	if !ok || v == nil {
		t.Fatalf("error envelope has no details: %v", env)
	}
	return asMap(t, v, "details")
}

func requireValidationError(t *testing.T, rec *httptest.ResponseRecorder, field string) map[string]any {
	t.Helper()
	env := requireErrorEnvelope(t, rec, http.StatusBadRequest, "validation_error")
	details := requireDetails(t, env)
	assertString(t, details, "field", field)
	return env
}
