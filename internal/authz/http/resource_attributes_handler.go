package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/shodo/gac/internal/authz/app"
	"github.com/shodo/gac/internal/authz/domain"
)

const (
	attributesPathMethods = "GET, HEAD, PATCH"
	maxPatchBodyBytes     = 65536
	jsonRecordOpen        = '{'
	jsonRecordClose       = '}'
	jsonNull              = "null"
)

var errMalformedPatchBody = errors.New("patch body must be a single JSON object")

// resourceAttributesGetter is the get-resource-attributes use case the handler calls.
type resourceAttributesGetter interface {
	Execute(ctx context.Context, query app.GetResourceAttributesQuery) (*domain.ResourceAttributes, error)
}

// resourceAttributesUpdater is the update-resource-attributes use case the handler calls.
type resourceAttributesUpdater interface {
	Execute(ctx context.Context, command app.UpdateResourceAttributesCommand) (*domain.ResourceAttributes, error)
}

// ResourceAttributesHandler serves the resource attributes endpoints.
type ResourceAttributesHandler struct {
	getter  resourceAttributesGetter
	updater resourceAttributesUpdater
	logger  *slog.Logger
}

// NewResourceAttributesHandler builds the resource attributes endpoints on top of the get and
// update resource attributes use cases.
func NewResourceAttributesHandler(getter resourceAttributesGetter, updater resourceAttributesUpdater,
	logger *slog.Logger) *ResourceAttributesHandler {
	return &ResourceAttributesHandler{getter: getter, updater: updater, logger: logger}
}

// Register adds the resource attributes routes to mux, along with a JSON fallback for wrong
// methods on the attributes path.
func (h *ResourceAttributesHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/resources/{tenant}/{type}/{id}/attributes", h.get)
	mux.HandleFunc("PATCH /api/v1/resources/{tenant}/{type}/{id}/attributes", h.update)
	mux.HandleFunc("/api/v1/resources/{tenant}/{type}/{id}/attributes",
		methodNotAllowed(h.logger, attributesPathMethods))
}

func (h *ResourceAttributesHandler) get(w http.ResponseWriter, r *http.Request) {
	attributes, err := h.getter.Execute(r.Context(), app.GetResourceAttributesQuery{
		Tenant: r.PathValue("tenant"),
		Type:   r.PathValue("type"),
		ID:     r.PathValue("id"),
	})
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	body, err := attributesBodyFrom(attributes)
	if err != nil {
		writeError(h.logger, w, r, fmt.Errorf("encoding attributes of %s: %w", attributes.URN(), err))
		return
	}
	writeJSON(h.logger, w, http.StatusOK, body)
}

func (h *ResourceAttributesHandler) update(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxPatchBodyBytes {
		writeDecodeError(h.logger, w, &http.MaxBytesError{Limit: maxPatchBodyBytes})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPatchBodyBytes)
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		writeDecodeError(h.logger, w, err)
		return
	}
	changes, err := decodePatchBody(payload)
	if err != nil {
		writeDecodeError(h.logger, w, err)
		return
	}
	attributes, err := h.updater.Execute(r.Context(), app.UpdateResourceAttributesCommand{
		Tenant:  r.PathValue("tenant"),
		Type:    r.PathValue("type"),
		ID:      r.PathValue("id"),
		Changes: changes,
	})
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	body, err := attributesBodyFrom(attributes)
	if err != nil {
		writeError(h.logger, w, r, fmt.Errorf("encoding attributes of %s: %w", attributes.URN(), err))
		return
	}
	writeJSON(h.logger, w, http.StatusOK, body)
}

func decodePatchBody(body []byte) ([]app.AttributeChangeInput, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != jsonRecordOpen {
		return nil, errMalformedPatchBody
	}
	changes := make([]app.AttributeChangeInput, 0)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, ok := token.(string)
		if !ok {
			return nil, errMalformedPatchBody
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, err
		}
		changes = append(changes, app.AttributeChangeInput{
			Name:   name,
			Value:  raw,
			Remove: string(raw) == jsonNull,
		})
	}
	token, err = decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != jsonRecordClose {
		return nil, errMalformedPatchBody
	}
	if _, err := decoder.Token(); err != nil {
		if errors.Is(err, io.EOF) {
			return changes, nil
		}
		return nil, err
	}
	return nil, errMalformedPatchBody
}

func attributesBodyFrom(attributes *domain.ResourceAttributes) (map[string]json.RawMessage, error) {
	body := make(map[string]json.RawMessage, len(attributes.Names()))
	for _, name := range attributes.Names() {
		value, _ := attributes.Value(name)
		data, err := value.MarshalJSON()
		if err != nil {
			return nil, fmt.Errorf("marshaling attribute %s: %w", name, err)
		}
		body[name.String()] = data
	}
	return body, nil
}
