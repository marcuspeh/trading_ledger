package tests

import (
	"errors"
	"net/http"
	"testing"
)

func TestHealthAndMiddlewareChain(t *testing.T) {
	env := newTestEnv(t)

	// GET /health pings MySQL and returns 200 when ready.
	callsBefore := env.pinger.Calls()
	rec := env.do(http.MethodGet, "/health", nil)
	assertStatus(t, rec, http.StatusOK)
	assertContentTypeJSON(t, rec)
	assertString(t, decodeObject(t, rec), "status", "ready")
	if env.pinger.Calls() != callsBefore+1 {
		t.Fatalf("health ping calls = %d, want %d", env.pinger.Calls(), callsBefore+1)
	}

	// It returns 503 with the error envelope when the DB ping fails.
	env.pinger.SetErr(errors.New("db down"))
	rec = env.do(http.MethodGet, "/health", nil)
	requireErrorEnvelope(t, rec, http.StatusServiceUnavailable, "not_ready")

	env.pinger.SetErr(nil)

	// The old health/readiness routes are gone.
	rec = env.do(http.MethodGet, "/healthz", nil)
	requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")
	rec = env.do(http.MethodGet, "/readyz", nil)
	requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")

	// RequestID middleware echoes inbound X-Request-ID or generates one.
	rec = env.do(http.MethodGet, "/health", nil, withRequestID("req-123"))
	if got := rec.Header().Get("X-Request-ID"); got != "req-123" {
		t.Fatalf("X-Request-ID = %q, want req-123", got)
	}
	rec = env.do(http.MethodGet, "/health", nil)
	if got := rec.Header().Get("X-Request-ID"); got == "" {
		t.Fatal("X-Request-ID not generated")
	}
}
