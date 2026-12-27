package ledger

import "time"

// Wire types for the Ledger API. Numeric fields are float64 (JSON numbers);
// nullable values are pointers; timestamps are RFC 3339 UTC on the wire.

// OrderRequest is the POST /ledger/orders body. ClientOrderID is always
// required. When creating an order the identity fields (account_id,
// strategy_id, symbol, side, order_type, qty, tif) are required and status
// defaults to PENDING; when updating an existing order, omitted fields are
// left unchanged and only status, ib_order_id and error_msg are mutable.
type OrderRequest struct {
	ClientOrderID string   `json:"client_order_id"`
	AccountID     string   `json:"account_id,omitempty"`
	StrategyID    string   `json:"strategy_id,omitempty"`
	IBOrderID     *int64   `json:"ib_order_id,omitempty"`
	Symbol        string   `json:"symbol,omitempty"`
	Side          string   `json:"side,omitempty"`
	OrderType     string   `json:"order_type,omitempty"`
	Qty           float64  `json:"qty,omitempty"`
	LimitPrice    *float64 `json:"limit_price,omitempty"`
	TIF           string   `json:"tif,omitempty"`
	Status        string   `json:"status,omitempty"`
	ErrorMsg      *string  `json:"error_msg,omitempty"`
}

// Order is the order representation returned by the ledger.
type Order struct {
	ClientOrderID string    `json:"client_order_id"`
	AccountID     string    `json:"account_id"`
	StrategyID    string    `json:"strategy_id"`
	IBOrderID     *int64    `json:"ib_order_id"`
	Symbol        string    `json:"symbol"`
	Side          string    `json:"side"`
	OrderType     string    `json:"order_type"`
	Qty           float64   `json:"qty"`
	LimitPrice    *float64  `json:"limit_price"`
	TIF           string    `json:"tif"`
	Status        string    `json:"status"`
	ErrorMsg      *string   `json:"error_msg"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// FillRequest is the POST /ledger/fills body.
type FillRequest struct {
	ExecID        string    `json:"exec_id"`
	ClientOrderID string    `json:"client_order_id"`
	IBOrderID     *int64    `json:"ib_order_id,omitempty"`
	AccountID     string    `json:"account_id"`
	Symbol        string    `json:"symbol"`
	Side          string    `json:"side"`
	Qty           float64   `json:"qty"`
	Price         float64   `json:"price"`
	Commission    float64   `json:"commission,omitempty"`
	Status        string    `json:"status,omitempty"`
	FilledAt      time.Time `json:"filled_at"`
}

// Fill is the fill representation returned by the ledger.
type Fill struct {
	ExecID        string    `json:"exec_id"`
	ClientOrderID string    `json:"client_order_id"`
	AccountID     string    `json:"account_id"`
	Symbol        string    `json:"symbol"`
	Side          string    `json:"side"`
	Qty           float64   `json:"qty"`
	Price         float64   `json:"price"`
	Commission    float64   `json:"commission"`
	FilledAt      time.Time `json:"filled_at"`
}

// PositionInput is one position in a SyncPositions snapshot.
type PositionInput struct {
	Symbol        string   `json:"symbol"`
	Qty           float64  `json:"qty"`
	AvgCost       float64  `json:"avg_cost"`
	MarketPrice   *float64 `json:"market_price,omitempty"`
	UnrealizedPnL float64  `json:"unrealized_pnl,omitempty"`
}

// Position is a position row returned by the ledger.
type Position struct {
	AccountID     string    `json:"account_id"`
	Symbol        string    `json:"symbol"`
	Qty           float64   `json:"qty"`
	AvgCost       float64   `json:"avg_cost"`
	MarketPrice   *float64  `json:"market_price"`
	UnrealizedPnL float64   `json:"unrealized_pnl"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// PositionSyncResult is the POST /ledger/positions/sync response.
type PositionSyncResult struct {
	AccountID string `json:"account_id"`
	Synced    int    `json:"synced"`
	Removed   int64  `json:"removed"`
}

// SnapshotRequest is the POST /ledger/snapshots body.
type SnapshotRequest struct {
	AccountID     string    `json:"account_id"`
	NetLiq        float64   `json:"net_liq"`
	BuyingPower   float64   `json:"buying_power"`
	RealizedPnL   float64   `json:"realized_pnl,omitempty"`
	UnrealizedPnL float64   `json:"unrealized_pnl,omitempty"`
	CapturedAt    time.Time `json:"captured_at"`
}

// Snapshot is an account snapshot returned by the ledger.
type Snapshot struct {
	ID            string    `json:"id"`
	AccountID     string    `json:"account_id"`
	NetLiq        float64   `json:"net_liq"`
	BuyingPower   float64   `json:"buying_power"`
	RealizedPnL   float64   `json:"realized_pnl"`
	UnrealizedPnL float64   `json:"unrealized_pnl"`
	CapturedAt    time.Time `json:"captured_at"`
}

// AccountSummary is one account row in the portfolio summary.
type AccountSummary struct {
	AccountID      string     `json:"account_id"`
	NetLiq         *float64   `json:"net_liq"`
	BuyingPower    *float64   `json:"buying_power"`
	RealizedPnL    *float64   `json:"realized_pnl"`
	UnrealizedPnL  *float64   `json:"unrealized_pnl"`
	LastSnapshotAt *time.Time `json:"last_snapshot_at"`
	OpenOrders     int        `json:"open_orders"`
	Positions      int        `json:"positions"`
	Status         string     `json:"status"`
}

// PortfolioTotals sums the latest snapshot values across accounts.
type PortfolioTotals struct {
	NetLiq        float64 `json:"net_liq"`
	BuyingPower   float64 `json:"buying_power"`
	RealizedPnL   float64 `json:"realized_pnl"`
	UnrealizedPnL float64 `json:"unrealized_pnl"`
}

// PortfolioSummary is the GET /ledger/portfolio/summary response.
type PortfolioSummary struct {
	Accounts []AccountSummary `json:"accounts"`
	Totals   PortfolioTotals  `json:"totals"`
}

// AccountDetail is the GET /ledger/accounts/{id}/detail response.
type AccountDetail struct {
	AccountID string     `json:"account_id"`
	Snapshots []Snapshot `json:"snapshots"`
	Orders    []Order    `json:"orders"`
	Fills     []Fill     `json:"fills"`
	Positions []Position `json:"positions"`
}

// Health is the GET /health response.
type Health struct {
	Status string `json:"status"`
}
