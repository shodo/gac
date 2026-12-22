// Package http exposes the authz resources over HTTP.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/shodo/gac/internal/authz/domain"
)

const (
	allowedMethods      = "GET, HEAD"
	defaultPageNumber   = 1
	defaultPageSize     = 100
	pageQueryParam      = "page"
	pageSizeQueryParam  = "page_size"
	errorLogAttr        = "error"
	invalidURNMessage   = "invalid resource URN"
	resourceNotFoundMsg = "resource not found"
	internalErrorMsg    = "internal error"
	invalidPageMsg      = "invalid page"
	invalidPageSizeMsg  = "invalid page size"
	methodNotAllowedMsg = "method not allowed"
	notFoundMsg         = "not found"
)

var (
	errInvalidPage     = errors.New(invalidPageMsg)
	errInvalidPageSize = errors.New(invalidPageSizeMsg)
)

// resourceGetter is the get-resource use case the handler calls.
type resourceGetter interface {
	Execute(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error)
}

// resourceLister is the list-resources use case the handler calls.
type resourceLister interface {
	Execute(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error)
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
	urn, err := domain.NewResourceURN(r.PathValue("tenant"), r.PathValue("type"), r.PathValue("id"))
	if err != nil {
		h.writeJSON(w, http.StatusBadRequest, errorBody{Error: invalidURNMessage})
		return
	}
	resource, err := h.getter.Execute(r.Context(), urn)
	if err != nil {
		if errors.Is(err, domain.ErrResourceNotFound) {
			h.writeJSON(w, http.StatusNotFound, errorBody{Error: resourceNotFoundMsg})
			return
		}
		h.logger.ErrorContext(r.Context(), "getting resource failed", "urn", urn.String(), errorLogAttr, err)
		h.writeJSON(w, http.StatusInternalServerError, errorBody{Error: internalErrorMsg})
		return
	}
	h.writeJSON(w, http.StatusOK, resourceBodyFrom(resource))
}

func (h *ResourceHandler) list(w http.ResponseWriter, r *http.Request) {
	request, err := parsePageRequest(r.URL.Query())
	if err != nil {
		h.writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error()})
		return
	}
	page, err := h.lister.Execute(r.Context(), request)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "listing resources failed", errorLogAttr, err)
		h.writeJSON(w, http.StatusInternalServerError, errorBody{Error: internalErrorMsg})
		return
	}
	resources := page.Resources()
	body := resourceListBody{
		Resources:  make([]resourceBody, 0, len(resources)),
		Page:       request.Number(),
		PageSize:   request.Size(),
		TotalCount: page.TotalCount(),
	}
	for _, resource := range resources {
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

func parsePageRequest(query url.Values) (domain.ResourcePageRequest, error) {
	page := defaultPageNumber
	if values, present := query[pageQueryParam]; present {
		parsed, err := strconv.Atoi(values[0])
		if err != nil {
			return domain.ResourcePageRequest{}, errInvalidPage
		}
		page = parsed
	}
	if _, err := domain.NewResourcePageRequest(page, defaultPageSize); err != nil {
		return domain.ResourcePageRequest{}, errInvalidPage
	}

	size := defaultPageSize
	if values, present := query[pageSizeQueryParam]; present {
		parsed, err := strconv.Atoi(values[0])
		if err != nil {
			return domain.ResourcePageRequest{}, errInvalidPageSize
		}
		size = parsed
	}
	request, err := domain.NewResourcePageRequest(page, size)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidPageNumber) {
			return domain.ResourcePageRequest{}, errInvalidPage
		}
		return domain.ResourcePageRequest{}, errInvalidPageSize
	}
	return request, nil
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
