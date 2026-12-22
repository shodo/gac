// Package http exposes the health endpoints over HTTP.
package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/shodo/gac/internal/health/app"
)

// ReadinessChecker runs a readiness check. *app.CheckReadiness satisfies it.
type ReadinessChecker interface {
	Execute(ctx context.Context, query app.CheckReadinessQuery) app.Report
}

// Handler serves GET /health/live and GET /health/ready.
type Handler struct {
	readiness ReadinessChecker
	logger    *slog.Logger
}

// NewHandler builds the health endpoints on top of a readiness check.
func NewHandler(readiness ReadinessChecker, logger *slog.Logger) *Handler {
	return &Handler{readiness: readiness, logger: logger}
}

// Register adds the health routes to mux. The GET patterns also match HEAD, and mux answers any
// other method with 405 and "Allow: GET, HEAD".
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health/live", h.live)
	mux.HandleFunc("GET /health/ready", h.ready)
}

type liveBody struct {
	Status app.Status `json:"status"`
}

type readyChecks struct {
	Database app.Status `json:"database"`
}

type readyBody struct {
	Status app.Status  `json:"status"`
	Checks readyChecks `json:"checks"`
}

func (h *Handler) live(w http.ResponseWriter, _ *http.Request) {
	h.write(w, http.StatusOK, liveBody{Status: app.StatusOK})
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	report := h.readiness.Execute(r.Context(), app.CheckReadinessQuery{})
	if !report.Ready() {
		h.logger.WarnContext(r.Context(), "readiness check failed", "database", report.Database(), "error", report.Cause())
		h.write(w, http.StatusServiceUnavailable, readyBody{
			Status: app.StatusUnavailable,
			Checks: readyChecks{Database: report.Database()},
		})
		return
	}
	h.write(w, http.StatusOK, readyBody{Status: app.StatusOK, Checks: readyChecks{Database: report.Database()}})
}

func (h *Handler) write(w http.ResponseWriter, status int, body any) {
	payload, err := json.Marshal(body)
	if err != nil {
		h.logger.Error("encoding health response", "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}
