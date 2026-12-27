package services

import (
	"errors"
	"fmt"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	ledgerstore "github.com/marcuspeh/trade_recorder/backend/internal/store"
)

// ErrNotFound is returned when a requested account or order does not exist.
var ErrNotFound = ledgerstore.ErrNotFound

// ValidationError reports invalid input so the API can return 400 with
// field-level details. Core validation errors are converted to this type.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func validationError(field, message string) *ValidationError {
	return &ValidationError{Field: field, Message: message}
}

// ConflictError reports a request that conflicts with existing account-ledger
// state (for example a client_order_id replayed with different immutable
// fields, or a fill that does not match its order). The API maps it to 409
// with the given machine code, message and optional details.
type ConflictError struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *ConflictError) Error() string {
	return e.Message
}

// mapCoreError converts core validation errors into the service's
// ValidationError so callers only need to know one error type.
func mapCoreError(err error) error {
	if err == nil {
		return nil
	}
	var ve *core.ValidationError
	if errors.As(err, &ve) {
		return &ValidationError{Field: ve.Field, Message: ve.Message}
	}
	return err
}

// wrapNotFound adds context to ErrNotFound while keeping errors.Is working.
func wrapNotFound(err error, entity, id string) error {
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %s %s", ErrNotFound, entity, id)
	}
	return err
}
