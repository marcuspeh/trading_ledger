package core

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// Account ledger domain models from the infrastructure architecture spec §5:
// orders, fills, positions and account_snapshots.
//
// Values are exact decimal.Decimal (rounded half-up to 6 dp on persist), ids
// and symbols are trimmed/normalized, and timestamps are UTC.

// Ledger column size limits (see 001_initial_schema.sql).
const (
	ledgerIDMaxLen       = 128
	ledgerSymbolMaxLen   = 32
	ledgerOrderTypeMax   = 32
	ledgerTIFMaxLen      = 16
	ledgerErrorMsgMaxLen = 65535
)

// MaxFutureSkew is the maximum amount a ledger timestamp may lie in the future
// relative to the validation clock before it is rejected as absurdly
// future-dated (24 hours tolerates broker clock drift and timezone mistakes).
const MaxFutureSkew = 24 * time.Hour

// ValidationError reports an invalid input field so services can map it to an
// HTTP 400 with field-level details.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func invalid(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}

// validateTimestamp rejects zero timestamps and timestamps more than
// MaxFutureSkew ahead of now.
func validateTimestamp(field string, ts, now time.Time) error {
	if ts.IsZero() {
		return invalid(field, "timestamp is required")
	}
	if ts.After(now.Add(MaxFutureSkew)) {
		return invalid(field, fmt.Sprintf("timestamp is too far in the future (max %s ahead)", MaxFutureSkew))
	}
	return nil
}

// OrderSide is an order/fill direction (orders.side, fills.side).
type OrderSide string

const (
	OrderSideBuy  OrderSide = "BUY"
	OrderSideSell OrderSide = "SELL"
)

// Valid reports whether s is BUY or SELL.
func (s OrderSide) Valid() bool {
	return s == OrderSideBuy || s == OrderSideSell
}

// OrderStatus is an order lifecycle state (orders.status).
type OrderStatus string

const (
	OrderStatusPending   OrderStatus = "PENDING"
	OrderStatusSubmitted OrderStatus = "SUBMITTED"
	OrderStatusPartial   OrderStatus = "PARTIAL"
	OrderStatusFilled    OrderStatus = "FILLED"
	OrderStatusCancelled OrderStatus = "CANCELLED"
	OrderStatusRejected  OrderStatus = "REJECTED"
)

// Valid reports whether s is a known order status.
func (s OrderStatus) Valid() bool {
	switch s {
	case OrderStatusPending, OrderStatusSubmitted, OrderStatusPartial,
		OrderStatusFilled, OrderStatusCancelled, OrderStatusRejected:
		return true
	}
	return false
}

// Open reports whether the status is an open (not yet terminal) order state.
func (s OrderStatus) Open() bool {
	return s == OrderStatusPending || s == OrderStatusSubmitted || s == OrderStatusPartial
}

// Order is a row of orders: one order recorded/updated by the ledger on
// client_order_id.
type Order struct {
	ClientOrderID string
	AccountID     string
	StrategyID    string
	IBOrderID     *int64
	Symbol        string
	Side          OrderSide
	OrderType     string
	Qty           decimal.Decimal
	LimitPrice    *decimal.Decimal
	TIF           string
	Status        OrderStatus
	ErrorMsg      *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Fill is a row of fills: one execution event, idempotent on exec_id.
type Fill struct {
	ExecID        string
	ClientOrderID string
	AccountID     string
	Symbol        string
	Side          OrderSide
	Qty           decimal.Decimal
	Price         decimal.Decimal
	Commission    decimal.Decimal
	FilledAt      time.Time
}

// Position is a row of positions: the latest broker position snapshot for one
// (account_id, symbol).
type Position struct {
	AccountID     string
	Symbol        string
	Qty           decimal.Decimal
	AvgCost       decimal.Decimal
	MarketPrice   *decimal.Decimal
	UnrealizedPnL decimal.Decimal
	UpdatedAt     time.Time
}

// AccountSnapshot is a row of account_snapshots: periodic account equity and
// PnL values.
type AccountSnapshot struct {
	ID            string
	AccountID     string
	NetLiq        decimal.Decimal
	BuyingPower   decimal.Decimal
	RealizedPnL   decimal.Decimal
	UnrealizedPnL decimal.Decimal
	CapturedAt    time.Time
}

func normalizeLedgerID(field, value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", invalid(field, fmt.Sprintf("%s is required", field))
	}
	if utf8.RuneCountInString(v) > ledgerIDMaxLen {
		return "", invalid(field, fmt.Sprintf("%s must be at most %d characters", field, ledgerIDMaxLen))
	}
	return v, nil
}

func normalizeLedgerSymbol(value string) (string, error) {
	v := strings.ToUpper(strings.TrimSpace(value))
	if v == "" {
		return "", invalid("symbol", "symbol is required")
	}
	if utf8.RuneCountInString(v) > ledgerSymbolMaxLen {
		return "", invalid("symbol", fmt.Sprintf("symbol must be at most %d characters", ledgerSymbolMaxLen))
	}
	return v, nil
}

// NormalizeAccountID trims and validates a ledger account id.
func NormalizeAccountID(value string) (string, error) {
	return normalizeLedgerID("account_id", value)
}

// NormalizeOrder validates and normalizes a complete order record (spec §5
// orders). All required fields must be set; status must be a known enum value.
// Qty and limit_price are rounded half-up to 6 dp; symbol, order_type and tif
// are trimmed and uppercased.
func NormalizeOrder(o Order) (Order, error) {
	var err error
	if o.ClientOrderID, err = normalizeLedgerID("client_order_id", o.ClientOrderID); err != nil {
		return Order{}, err
	}
	if o.AccountID, err = normalizeLedgerID("account_id", o.AccountID); err != nil {
		return Order{}, err
	}
	if o.StrategyID, err = normalizeLedgerID("strategy_id", o.StrategyID); err != nil {
		return Order{}, err
	}
	if o.Symbol, err = normalizeLedgerSymbol(o.Symbol); err != nil {
		return Order{}, err
	}
	o.Side = OrderSide(strings.ToUpper(strings.TrimSpace(string(o.Side))))
	if !o.Side.Valid() {
		return Order{}, invalid("side", "side must be BUY or SELL")
	}
	o.OrderType = strings.ToUpper(strings.TrimSpace(o.OrderType))
	if o.OrderType == "" {
		return Order{}, invalid("order_type", "order_type is required")
	}
	if utf8.RuneCountInString(o.OrderType) > ledgerOrderTypeMax {
		return Order{}, invalid("order_type", fmt.Sprintf("order_type must be at most %d characters", ledgerOrderTypeMax))
	}
	o.Qty = RoundMoney(o.Qty)
	if !o.Qty.IsPositive() {
		return Order{}, invalid("qty", "qty must be > 0")
	}
	if o.LimitPrice != nil {
		lp := RoundMoney(*o.LimitPrice)
		if !lp.IsPositive() {
			return Order{}, invalid("limit_price", "limit_price must be > 0")
		}
		o.LimitPrice = &lp
	}
	o.TIF = strings.ToUpper(strings.TrimSpace(o.TIF))
	if o.TIF == "" {
		return Order{}, invalid("tif", "tif is required")
	}
	if utf8.RuneCountInString(o.TIF) > ledgerTIFMaxLen {
		return Order{}, invalid("tif", fmt.Sprintf("tif must be at most %d characters", ledgerTIFMaxLen))
	}
	o.Status = OrderStatus(strings.ToUpper(strings.TrimSpace(string(o.Status))))
	if !o.Status.Valid() {
		return Order{}, invalid("status", "status must be PENDING, SUBMITTED, PARTIAL, FILLED, CANCELLED or REJECTED")
	}
	if o.ErrorMsg != nil && utf8.RuneCountInString(*o.ErrorMsg) > ledgerErrorMsgMaxLen {
		return Order{}, invalid("error_msg", fmt.Sprintf("error_msg must be at most %d characters", ledgerErrorMsgMaxLen))
	}
	return o, nil
}

// NormalizeFill validates and normalizes a fill record (spec §5 fills).
// Exec, client order and account ids are trimmed; symbol is uppercased; qty,
// price and commission are rounded half-up to 6 dp and must satisfy qty > 0,
// price > 0, commission >= 0; filled_at must be non-zero and no more than
// MaxFutureSkew in the future relative to now.
func NormalizeFill(f Fill, now time.Time) (Fill, error) {
	var err error
	if f.ExecID, err = normalizeLedgerID("exec_id", f.ExecID); err != nil {
		return Fill{}, err
	}
	if f.ClientOrderID, err = normalizeLedgerID("client_order_id", f.ClientOrderID); err != nil {
		return Fill{}, err
	}
	if f.AccountID, err = normalizeLedgerID("account_id", f.AccountID); err != nil {
		return Fill{}, err
	}
	if f.Symbol, err = normalizeLedgerSymbol(f.Symbol); err != nil {
		return Fill{}, err
	}
	f.Side = OrderSide(strings.ToUpper(strings.TrimSpace(string(f.Side))))
	if !f.Side.Valid() {
		return Fill{}, invalid("side", "side must be BUY or SELL")
	}
	f.Qty = RoundMoney(f.Qty)
	if !f.Qty.IsPositive() {
		return Fill{}, invalid("qty", "qty must be > 0")
	}
	f.Price = RoundMoney(f.Price)
	if !f.Price.IsPositive() {
		return Fill{}, invalid("price", "price must be > 0")
	}
	f.Commission = RoundMoney(f.Commission)
	if f.Commission.IsNegative() {
		return Fill{}, invalid("commission", "commission must be >= 0")
	}
	if err := validateTimestamp("filled_at", f.FilledAt, now); err != nil {
		return Fill{}, err
	}
	f.FilledAt = f.FilledAt.UTC()
	return f, nil
}

// NormalizePosition validates and normalizes one position snapshot row.
// Account id is trimmed, symbol uppercased, qty/avg_cost/market_price/
// unrealized_pnl rounded half-up to 6 dp; avg_cost must be >= 0 and
// market_price, when supplied, must be > 0.
func NormalizePosition(p Position) (Position, error) {
	var err error
	if p.AccountID, err = normalizeLedgerID("account_id", p.AccountID); err != nil {
		return Position{}, err
	}
	if p.Symbol, err = normalizeLedgerSymbol(p.Symbol); err != nil {
		return Position{}, err
	}
	p.Qty = RoundMoney(p.Qty)
	p.AvgCost = RoundMoney(p.AvgCost)
	if p.AvgCost.IsNegative() {
		return Position{}, invalid("avg_cost", "avg_cost must be >= 0")
	}
	if p.MarketPrice != nil {
		mp := RoundMoney(*p.MarketPrice)
		if !mp.IsPositive() {
			return Position{}, invalid("market_price", "market_price must be > 0")
		}
		p.MarketPrice = &mp
	}
	p.UnrealizedPnL = RoundMoney(p.UnrealizedPnL)
	return p, nil
}

// NormalizeSnapshot validates and normalizes an account snapshot record.
// Account id is trimmed, money values rounded half-up to 6 dp, and captured_at
// must be non-zero and no more than MaxFutureSkew in the future relative to
// now.
func NormalizeSnapshot(s AccountSnapshot, now time.Time) (AccountSnapshot, error) {
	var err error
	if s.AccountID, err = normalizeLedgerID("account_id", s.AccountID); err != nil {
		return AccountSnapshot{}, err
	}
	s.NetLiq = RoundMoney(s.NetLiq)
	s.BuyingPower = RoundMoney(s.BuyingPower)
	s.RealizedPnL = RoundMoney(s.RealizedPnL)
	s.UnrealizedPnL = RoundMoney(s.UnrealizedPnL)
	if err := validateTimestamp("captured_at", s.CapturedAt, now); err != nil {
		return AccountSnapshot{}, err
	}
	s.CapturedAt = s.CapturedAt.UTC()
	return s, nil
}
