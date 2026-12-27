package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/marcuspeh/trade_recorder/backend/app/services"
)

// Request decoding conventions:
//
//   - Bodies must be a single JSON object; unknown fields are rejected
//     with a 400 validation_error naming the field.
//   - Decimal fields accept either a JSON number or a numeric string, parsed
//     exactly with shopspring/decimal (never through float64). Responses emit
//     JSON numbers rounded to 6 dp.
//   - Timestamps accept RFC3339 strings (any offset, normalized to UTC).

const maxRequestBodyBytes int64 = 2 << 20

type bodyMap map[string]json.RawMessage

func fieldError(field, format string, args ...any) *services.ValidationError {
	return &services.ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

func decodeBody(w http.ResponseWriter, r *http.Request, allowed ...string) (bodyMap, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fieldError("body", "request body must be at most %d bytes", maxRequestBodyBytes)
		}
		return nil, fieldError("body", "failed to read request body")
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fieldError("body", "request body is required")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return nil, fieldError("body", "invalid JSON body: %v", err)
	}
	if m == nil {
		return nil, fieldError("body", "request body must be a JSON object")
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, name := range allowed {
		allowedSet[name] = struct{}{}
	}
	if len(allowedSet) > 0 {
		var unknown []string
		for name := range m {
			if _, ok := allowedSet[name]; !ok {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return nil, fieldError(unknown[0], "unknown field %q", unknown[0])
		}
	}
	return bodyMap(m), nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func requireField(m bodyMap, field string) (json.RawMessage, error) {
	raw, ok := m[field]
	if !ok {
		return nil, fieldError(field, "%s is required", field)
	}
	return raw, nil
}

func decodeString(raw json.RawMessage, field string) (string, error) {
	if isJSONNull(raw) {
		return "", fieldError(field, "%s must not be null", field)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fieldError(field, "%s must be a string", field)
	}
	return s, nil
}

func decodeNullableString(raw json.RawMessage, field string) (*string, error) {
	if isJSONNull(raw) {
		return nil, nil
	}
	s, err := decodeString(raw, field)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func decodeDecimal(raw json.RawMessage, field string) (decimal.Decimal, error) {
	if isJSONNull(raw) {
		return decimal.Decimal{}, fieldError(field, "%s must not be null", field)
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 0 && text[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return decimal.Decimal{}, fieldError(field, "%s must be a number or numeric string", field)
		}
		text = strings.TrimSpace(s)
	}
	if text == "" {
		return decimal.Decimal{}, fieldError(field, "%s must be a number or numeric string", field)
	}
	d, err := decimal.NewFromString(text)
	if err != nil {
		return decimal.Decimal{}, fieldError(field, "%s must be a valid decimal", field)
	}
	return d, nil
}

func decodeNullableDecimal(raw json.RawMessage, field string) (*decimal.Decimal, error) {
	if isJSONNull(raw) {
		return nil, nil
	}
	d, err := decodeDecimal(raw, field)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func decodeTime(raw json.RawMessage, field string) (time.Time, error) {
	if isJSONNull(raw) {
		return time.Time{}, fieldError(field, "%s must not be null", field)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return time.Time{}, fieldError(field, "%s must be an RFC3339 timestamp", field)
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fieldError(field, "%s must be an RFC3339 timestamp", field)
	}
	return t.UTC(), nil
}
