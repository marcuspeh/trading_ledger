package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	"github.com/marcuspeh/trade_recorder/backend/app/middleware"
	"github.com/marcuspeh/trade_recorder/backend/app/services"
)

// errorEnvelope is the API error body:
// {"error":"machine_code","message":"...","details":{...}}.
type errorEnvelope struct {
	Error   string         `json:"error"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErrorEnvelope(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	writeJSON(w, status, errorEnvelope{Error: code, Message: message, Details: details})
}

// writeError maps service/domain errors to the HTTP error envelope:
//
//   - *services.ValidationError / *core.ValidationError → 400 validation_error
//   - *services.ConflictError → 409 with its machine code
//   - ErrNotFound → 404 not_found
//   - anything else → 500 internal_error (detail logged, never returned)
func (h *handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *services.ValidationError
	if errors.As(err, &ve) {
		writeErrorEnvelope(w, http.StatusBadRequest, "validation_error", ve.Message,
			map[string]any{"field": ve.Field})
		return
	}
	var coreVE *core.ValidationError
	if errors.As(err, &coreVE) {
		writeErrorEnvelope(w, http.StatusBadRequest, "validation_error", coreVE.Message,
			map[string]any{"field": coreVE.Field})
		return
	}
	var conflict *services.ConflictError
	if errors.As(err, &conflict) {
		writeErrorEnvelope(w, http.StatusConflict, conflict.Code, conflict.Message, conflict.Details)
		return
	}
	if errors.Is(err, services.ErrNotFound) {
		writeErrorEnvelope(w, http.StatusNotFound, "not_found", "resource not found", nil)
		return
	}

	ctx := context.Background()
	requestID := ""
	if r != nil {
		ctx = r.Context()
		requestID = middleware.RequestIDFromContext(ctx)
	}
	attrs := []any{"err", err}
	if requestID != "" {
		attrs = append(attrs, "request_id", requestID)
	}
	if r != nil {
		attrs = append(attrs, "method", r.Method, "path", r.URL.Path)
	}
	h.logger.ErrorContext(ctx, "request failed", attrs...)
	writeErrorEnvelope(w, http.StatusInternalServerError, "internal_error", "internal server error", nil)
}
