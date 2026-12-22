// Package http exposes the authz resources over HTTP.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

const (
	allowedMethods      = "GET, HEAD"
	pageQueryParam      = "page"
	pageSizeQueryParam  = "page_size"
	errorLogAttr        = "error"
	internalErrorMsg    = "internal error"
	methodNotAllowedMsg = "method not allowed"
	notFoundMsg         = "not found"
)

// resourceGetter is the get-resource use case the handler calls.
type resourceGetter interface {
	Execute(ctx context.Context, query app.GetResourceQuery) (*domain.Resource, error)
}

// resourceLister is the list-resources use case the handler calls.
type resourceLister interface {
	Execute(ctx context.Context, query app.ListResourcesQuery) (app.ListResourcesResult, error)
}

// ResourceHandler serves the resource endpoints.
type ResourceHandler struct {
	getter resourceGetter
	lister resourceLister
	logger *slog.Logger
}

// NewResourceHandler builds the resource endpoints on top of the get and list use cases.
func NewResourceHandler(getter resourceGetter, lister resourceLister, logger *slog.Logger) *ResourceHandler {
	return &ResourceHandler{getter: getter, lister: lister, logger: logger}
}

// Register adds the resource routes to mux, along with JSON fallbacks for wrong methods and
// unknown API paths.
func (h *ResourceHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/resources", h.list)
	mux.HandleFunc("GET /api/v1/resources/{tenant}/{type}/{id}", h.get)
	mux.HandleFunc("/api/v1/resources", h.methodNotAllowed)
	mux.HandleFunc("/api/v1/resources/{tenant}/{type}/{id}", h.methodNotAllowed)
	mux.HandleFunc("/api/v1/", h.notFound)
}

type resourceBody struct {
	URN    string `json:"urn"`
	Tenant string `json:"tenant"`
	Type   string `json:"type"`
	ID     string `json:"id"`
}

type resourceListBody struct {
	Resources  []resourceBody `json:"resources"`
	Page       int            `json:"page"`
	PageSize   int            `json:"page_size"`
	TotalCount int64          `json:"total_count"`
}

type errorBody struct {
	Error string `json:"error"`
}

func (h *ResourceHandler) get(w http.ResponseWriter, r *http.Request) {
	resource, err := h.getter.Execute(r.Context(), app.GetResourceQuery{
		Tenant: r.PathValue("tenant"),
		Type:   r.PathValue("type"),
		ID:     r.PathValue("id"),
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, resourceBodyFrom(resource))
}

func (h *ResourceHandler) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.lister.Execute(r.Context(), app.ListResourcesQuery{
		Page:     queryValue(query, pageQueryParam),
		PageSize: queryValue(query, pageSizeQueryParam),
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	body := resourceListBody{
		Resources:  make([]resourceBody, 0, len(result.Resources)),
		Page:       result.Page,
		PageSize:   result.PageSize,
		TotalCount: result.TotalCount,
	}
	for _, resource := range result.Resources {
		body.Resources = append(body.Resources, resourceBodyFrom(resource))
	}
	h.writeJSON(w, http.StatusOK, body)
}

func (h *ResourceHandler) methodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", allowedMethods)
	h.writeJSON(w, http.StatusMethodNotAllowed, errorBody{Error: methodNotAllowedMsg})
}

func (h *ResourceHandler) notFound(w http.ResponseWriter, _ *http.Request) {
	h.writeJSON(w, http.StatusNotFound, errorBody{Error: notFoundMsg})
}

func (h *ResourceHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var appErr *app.Error
	if errors.As(err, &appErr) {
		switch appErr.Kind() {
		case app.KindInvalidInput:
			h.writeJSON(w, http.StatusBadRequest, errorBody{Error: appErr.Message()})
			return
		case app.KindNotFound:
			h.writeJSON(w, http.StatusNotFound, errorBody{Error: appErr.Message()})
			return
		}
	}
	h.logger.ErrorContext(r.Context(), "resource request failed", errorLogAttr, err)
	h.writeJSON(w, http.StatusInternalServerError, errorBody{Error: internalErrorMsg})
}

func queryValue(query url.Values, name string) *string {
	values, present := query[name]
	if !present || len(values) == 0 {
		return nil
	}
	return &values[0]
}

func resourceBodyFrom(resource *domain.Resource) resourceBody {
	urn := resource.URN()
	return resourceBody{
		URN:    urn.String(),
		Tenant: urn.Tenant(),
		Type:   urn.Type(),
		ID:     urn.ID(),
	}
}

func (h *ResourceHandler) writeJSON(w http.ResponseWriter, status int, body any) {
	payload, err := json.Marshal(body)
	if err != nil {
		h.logger.Error("encoding resource response", errorLogAttr, err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}
