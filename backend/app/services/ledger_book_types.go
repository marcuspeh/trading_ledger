package services

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
)

// Optional distinguishes an omitted field (Set == false) from a field
// explicitly set to a value (Set == true), including explicit null for pointer
// payloads such as *decimal.Decimal or *string. Use Some to build one.
type Optional[T any] struct {
	Set   bool
	Value T
}

// Some returns a set Optional holding v.
func Some[T any](v T) Optional[T] {
	return Optional[T]{Set: true, Value: v}
}

// OrderUpsert records or updates an order by client_order_id (POST
// /ledger/orders, architecture spec §4.2). ClientOrderID is always required.
// When no order exists, the identity fields (account_id, strategy_id, symbol,
// side, order_type, qty, tif) are required and status defaults to PENDING.
// When the order already exists, omitted fields are left unchanged, the
// immutable identity fields must match the stored order (409 otherwise), and
// only the mutable state fields (status, ib_order_id, error_msg) are applied.
type OrderUpsert struct {
	ClientOrderID string
	AccountID     Optional[string]
	StrategyID    Optional[string]
	IBOrderID     Optional[*int64]
	Symbol        Optional[string]
	Side          Optional[core.OrderSide]
	OrderType     Optional[string]
	Qty           Optional[decimal.Decimal]
	LimitPrice    Optional[*decimal.Decimal]
	TIF           Optional[string]
	Status        Optional[core.OrderStatus]
	ErrorMsg      Optional[*string]
}

// FillInput appends one fill (POST /ledger/fills, architecture spec §4.2/§4.1).
// The parent order (client_order_id) must already be recorded. IBOrderID and
// Status, when supplied, update the parent order's ib_order_id / status.
type FillInput struct {
	ExecID        string
	ClientOrderID string
	IBOrderID     *int64
	AccountID     string
	Symbol        string
	Side          core.OrderSide
	Qty           decimal.Decimal
	Price         decimal.Decimal
	Commission    decimal.Decimal
	Status        *core.OrderStatus
	FilledAt      time.Time
}

// PositionSyncItem is one position in a bulk sync.
type PositionSyncItem struct {
	Symbol        string
	Qty           decimal.Decimal
	AvgCost       decimal.Decimal
	MarketPrice   *decimal.Decimal
	UnrealizedPnL decimal.Decimal
}

// PositionSyncInput replaces the full position snapshot for one account (POST
// /ledger/positions/sync). Positions omitted from the payload are removed.
type PositionSyncInput struct {
	AccountID string
	Positions []PositionSyncItem
}

// PositionSyncResult reports how many rows were written and how many prior
// rows were removed by the snapshot replacement.
type PositionSyncResult struct {
	AccountID string
	Synced    int
	Removed   int64
}

// SnapshotInput records one periodic account snapshot (POST /ledger/snapshots).
type SnapshotInput struct {
	AccountID     string
	NetLiq        decimal.Decimal
	BuyingPower   decimal.Decimal
	RealizedPnL   decimal.Decimal
	UnrealizedPnL decimal.Decimal
	CapturedAt    time.Time
}

// Account summary status values for GET /ledger/portfolio/summary.
const (
	AccountStatusOK         = "ok"
	AccountStatusNoSnapshot = "no_snapshot"
)

// AccountSummary is one account row in the portfolio summary. Money fields
// are nil when the account has no snapshot yet.
type AccountSummary struct {
	AccountID      string
	NetLiq         *decimal.Decimal
	BuyingPower    *decimal.Decimal
	RealizedPnL    *decimal.Decimal
	UnrealizedPnL  *decimal.Decimal
	LastSnapshotAt *time.Time
	OpenOrders     int
	Positions      int
	Status         string
}

// PortfolioTotals sums the latest snapshot values across accounts. Accounts
// without a snapshot contribute zero.
type PortfolioTotals struct {
	NetLiq        decimal.Decimal
	BuyingPower   decimal.Decimal
	RealizedPnL   decimal.Decimal
	UnrealizedPnL decimal.Decimal
}

// PortfolioSummary is the GET /ledger/portfolio/summary result.
type PortfolioSummary struct {
	Accounts []AccountSummary
	Totals   PortfolioTotals
}

// AccountDetail is the GET /ledger/accounts/{id}/detail result: the account's
// snapshot equity curve plus its orders, fills, positions and derived
// tearsheet metrics.
type AccountDetail struct {
	AccountID string
	Snapshots []core.AccountSnapshot
	Orders    []core.Order
	Fills     []core.Fill
	Positions []core.Position
	Metrics   core.TearsheetMetrics
}
