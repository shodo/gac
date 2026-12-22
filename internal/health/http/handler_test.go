package http_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shodo/gac/internal/health/app"
	healthhttp "github.com/shodo/gac/internal/health/http"
)

type pingerFunc func(context.Context) error

func (f pingerFunc) Ping(ctx context.Context) error { return f(ctx) }

func newServer(t *testing.T, ping pingerFunc) *http.ServeMux {
	t.Helper()
	readiness, err := app.NewCheckReadiness(ping, app.DefaultCheckTimeout)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	healthhttp.NewHandler(readiness, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	return mux
}

func up(context.Context) error { return nil }

func serve(mux *http.ServeMux, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func assertJSON(t *testing.T, rec *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d", rec.Code, status)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if got := rec.Body.String(); got != body {
		t.Errorf("body = %s, want %s", got, body)
	}
}

func TestLivenessReportsOk(t *testing.T) {
	rec := serve(newServer(t, up), http.MethodGet, "/health/live")
	assertJSON(t, rec, http.StatusOK, `{"status":"ok"}`)
}

func TestLivenessDoesNotDependOnTheDatabase(t *testing.T) {
	down := func(context.Context) error { return errors.New("down") }
	rec := serve(newServer(t, down), http.MethodGet, "/health/live")
	assertJSON(t, rec, http.StatusOK, `{"status":"ok"}`)
}

func TestReadinessReportsOkWhenTheDatabaseIsUp(t *testing.T) {
	rec := serve(newServer(t, up), http.MethodGet, "/health/ready")
	assertJSON(t, rec, http.StatusOK, `{"status":"ok","checks":{"database":"ok"}}`)
}

func TestReadinessReportsUnavailableWhenTheDatabaseIsDown(t *testing.T) {
	down := func(context.Context) error { return errors.New("dial tcp 10.0.0.1:5432: connection refused") }
	rec := serve(newServer(t, down), http.MethodGet, "/health/ready")
	assertJSON(t, rec, http.StatusServiceUnavailable, `{"status":"unavailable","checks":{"database":"unavailable"}}`)
	if strings.Contains(rec.Body.String(), "refused") {
		t.Error("response exposes the error details")
	}
}

func TestReadinessReportsUnavailableWhenTheDatabaseIsTooSlow(t *testing.T) {
	slow := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	start := time.Now()
	rec := serve(newServer(t, slow), http.MethodGet, "/health/ready")
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("answered after %v, want within 3s", elapsed)
	}
	assertJSON(t, rec, http.StatusServiceUnavailable, `{"status":"unavailable","checks":{"database":"unavailable"}}`)
}

func TestPostToAHealthEndpointIsRejected(t *testing.T) {
	mux := newServer(t, up)
	for _, path := range []string{"/health/live", "/health/ready"} {
		rec := serve(mux, http.MethodPost, path)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status = %d, want 405", path, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
			t.Errorf("POST %s: Allow = %q, want \"GET, HEAD\"", path, allow)
		}
	}
}

func TestHeadIsAccepted(t *testing.T) {
	rec := serve(newServer(t, up), http.MethodHead, "/health/ready")
	if rec.Code != http.StatusOK {
		t.Errorf("HEAD /health/ready: status = %d, want 200", rec.Code)
	}
}
