// Package models holds scan helpers shared by the repositories package.
package models

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
)

// ScanRow is implemented by *sql.Row and *sql.Rows.
type ScanRow interface {
	Scan(dest ...any) error
}

// Decimal converts a non-NULL DECIMAL column scanned into sql.NullString
// using core.ParseDecimal. MySQL DECIMAL values are read as strings to avoid
// float drift; a NULL in a NOT NULL column is reported as an error.
func Decimal(ns sql.NullString) (decimal.Decimal, error) {
	if !ns.Valid {
		return decimal.Decimal{}, fmt.Errorf("models: unexpected NULL decimal")
	}
	return core.ParseDecimal(ns.String)
}

// DecimalPtr converts a nullable DECIMAL column; NULL becomes nil.
func DecimalPtr(ns sql.NullString) (*decimal.Decimal, error) {
	if !ns.Valid {
		return nil, nil
	}
	d, err := core.ParseDecimal(ns.String)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// StringPtr converts a nullable string column.
func StringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	s := ns.String
	return &s
}

// TimeUTC normalizes a DATETIME value to UTC. The driver DSN sets loc=UTC,
// so this is a no-op for values read from MySQL and a safety net otherwise.
func TimeUTC(t time.Time) time.Time {
	return t.UTC()
}
