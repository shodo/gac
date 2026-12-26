// Package http exposes the authz resources over HTTP.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

const (
	listPathMethods        = "GET, HEAD, POST"
	resourcePathMethods    = "GET, HEAD, DELETE"
	maxCreateBodyBytes     = 4096
	pageQueryParam         = "page"
	pageSizeQueryParam     = "page_size"
	errorLogAttr           = "error"
	internalErrorMsg       = "internal error"
	methodNotAllowedMsg    = "method not allowed"
	notFoundMsg            = "not found"
	invalidRequestBodyMsg  = "invalid request body"
	requestBodyTooLargeMsg = "request body too large"
)

// resourceGetter is the get-resource use case the handler calls.
type resourceGetter interface {
	Execute(ctx context.Context, query app.GetResourceQuery) (*domain.Resource, error)
}

// resourceLister is the list-resources use case the handler calls.
type resourceLister interface {
	Execute(ctx context.Context, query app.ListResourcesQuery) (app.ListResourcesResult, error)
}

// resourceAdder is the add-resource use case the handler calls.
type resourceAdder interface {
	Execute(ctx context.Context, command app.AddResourceCommand) (*domain.Resource, error)
}

// resourceDeleter is the delete-resource use case the handler calls.
type resourceDeleter interface {
	Execute(ctx context.Context, command app.DeleteResourceCommand) error
}

// ResourceHandler serves the resource endpoints.
type ResourceHandler struct {
	getter  resourceGetter
	lister  resourceLister
	adder   resourceAdder
	deleter resourceDeleter
	logger  *slog.Logger
}

// NewResourceHandler builds the resource endpoints on top of the get, list, add and delete use
// cases.
func NewResourceHandler(getter resourceGetter, lister resourceLister, adder resourceAdder,
	deleter resourceDeleter, logger *slog.Logger) *ResourceHandler {
	return &ResourceHandler{getter: getter, lister: lister, adder: adder, deleter: deleter, logger: logger}
}

// Register adds the resource routes to mux, along with JSON fallbacks for wrong methods and
// unknown API paths.
func (h *ResourceHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/resources", h.list)
	mux.HandleFunc("POST /api/v1/resources", h.create)
	mux.HandleFunc("GET /api/v1/resources/{tenant}/{type}/{id}", h.get)
	mux.HandleFunc("DELETE /api/v1/resources/{tenant}/{type}/{id}", h.delete)
	mux.HandleFunc("/api/v1/resources", methodNotAllowed(h.logger, listPathMethods))
	mux.HandleFunc("/api/v1/resources/{tenant}/{type}/{id}", methodNotAllowed(h.logger, resourcePathMethods))
	mux.HandleFunc("/api/v1/", h.notFound)
}

type createResourceBody struct {
	Tenant string `json:"tenant"`
	Type   string `json:"type"`
	ID     string `json:"id"`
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
		writeError(h.logger, w, r, err)
		return
	}
	writeJSON(h.logger, w, http.StatusOK, resourceBodyFrom(resource))
}

func (h *ResourceHandler) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.lister.Execute(r.Context(), app.ListResourcesQuery{
		Page:     queryValue(query, pageQueryParam),
		PageSize: queryValue(query, pageSizeQueryParam),
	})
	if err != nil {
		writeError(h.logger, w, r, err)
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
	writeJSON(h.logger, w, http.StatusOK, body)
}

func (h *ResourceHandler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCreateBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var body *createResourceBody
	if err := decoder.Decode(&body); err != nil {
		writeDecodeError(h.logger, w, err)
		return
	}
	if body == nil {
		writeJSON(h.logger, w, http.StatusBadRequest, errorBody{Error: invalidRequestBodyMsg})
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeDecodeError(h.logger, w, err)
		return
	}

	resource, err := h.adder.Execute(r.Context(), app.AddResourceCommand{
		Tenant: body.Tenant,
		Type:   body.Type,
		ID:     body.ID,
	})
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	location := "/api/v1/resources/" + url.PathEscape(body.Tenant) + "/" +
		url.PathEscape(body.Type) + "/" + url.PathEscape(body.ID)
	w.Header().Set("Location", location)
	writeJSON(h.logger, w, http.StatusCreated, resourceBodyFrom(resource))
}

func (h *ResourceHandler) delete(w http.ResponseWriter, r *http.Request) {
	err := h.deleter.Execute(r.Context(), app.DeleteResourceCommand{
		Tenant: r.PathValue("tenant"),
		Type:   r.PathValue("type"),
		ID:     r.PathValue("id"),
	})
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeDecodeError(logger *slog.Logger, w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		writeJSON(logger, w, http.StatusRequestEntityTooLarge, errorBody{Error: requestBodyTooLargeMsg})
		return
	}
	writeJSON(logger, w, http.StatusBadRequest, errorBody{Error: invalidRequestBodyMsg})
}

func methodNotAllowed(logger *slog.Logger, allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", allow)
		writeJSON(logger, w, http.StatusMethodNotAllowed, errorBody{Error: methodNotAllowedMsg})
	}
}

func (h *ResourceHandler) notFound(w http.ResponseWriter, _ *http.Request) {
	writeJSON(h.logger, w, http.StatusNotFound, errorBody{Error: notFoundMsg})
}

func writeError(logger *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	var appErr *app.Error
	if errors.As(err, &appErr) {
		switch appErr.Kind() {
		case app.KindInvalidInput:
			writeJSON(logger, w, http.StatusBadRequest, errorBody{Error: appErr.Message()})
			return
		case app.KindNotFound:
			writeJSON(logger, w, http.StatusNotFound, errorBody{Error: appErr.Message()})
			return
		case app.KindAlreadyExists:
			writeJSON(logger, w, http.StatusConflict, errorBody{Error: appErr.Message()})
			return
		}
	}
	logger.ErrorContext(r.Context(), "resource request failed", errorLogAttr, err)
	writeJSON(logger, w, http.StatusInternalServerError, errorBody{Error: internalErrorMsg})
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

func writeJSON(logger *slog.Logger, w http.ResponseWriter, status int, body any) {
	payload, err := json.Marshal(body)
	if err != nil {
		logger.Error("encoding resource response", errorLogAttr, err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}
