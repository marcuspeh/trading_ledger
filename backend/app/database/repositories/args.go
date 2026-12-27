package repositories

import (
	"time"

	"github.com/shopspring/decimal"
)

// SQL argument helpers. DECIMAL values are bound as strings (the exact
// decimal text), nullable Go pointers become SQL NULL, and timestamps are
// normalized to UTC.

func decArg(d decimal.Decimal) string {
	return d.String()
}

func decPtrArg(d *decimal.Decimal) any {
	if d == nil {
		return nil
	}
	return d.String()
}

func strPtrArg(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func timeArg(t time.Time) time.Time {
	return t.UTC()
}
