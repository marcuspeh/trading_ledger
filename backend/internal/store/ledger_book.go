package store

import (
	"context"
	"errors"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
)

// ErrNotFound is returned (wrapped) when a single row is expected and absent.
var ErrNotFound = errors.New("services: not found")

// ErrDuplicate is returned by an insert whose primary key already exists. It
// lets the service retry a concurrent create transaction and apply the
// idempotent replay/update path instead of failing the request.
var ErrDuplicate = errors.New("services: duplicate")

// LedgerBookStore is the consumer-side persistence boundary for the account
// ledger (orders, fills, positions, account_snapshots from the architecture
// spec §5). The production implementation wraps the repositories package and
// repositories.WithTx; tests substitute an in-memory fake with the same
// transactional semantics.
type LedgerBookStore interface {
	// WithTx runs fn in a transaction, committing when fn returns nil and
	// rolling back on error or panic.
	WithTx(ctx context.Context, fn func(tx LedgerBookTx) error) error

	// ListAccounts returns every account id that appears in orders, fills,
	// positions or account_snapshots, sorted ascending.
	ListAccounts(ctx context.Context) ([]string, error)
	// LatestSnapshots returns the latest account_snapshots row per account
	// (greatest captured_at, tie-broken by greatest id).
	LatestSnapshots(ctx context.Context) (map[string]core.AccountSnapshot, error)
	// OpenOrderCounts returns the number of open orders per account (status
	// PENDING, SUBMITTED or PARTIAL). Accounts with no open orders are absent.
	OpenOrderCounts(ctx context.Context) (map[string]int, error)
	// PositionCounts returns the number of position rows per account.
	PositionCounts(ctx context.Context) (map[string]int, error)

	// ListOrdersByAccount returns an account's orders ordered by (created_at,
	// client_order_id) ASC.
	ListOrdersByAccount(ctx context.Context, accountID string) ([]core.Order, error)
	// ListFillsByAccount returns an account's fills ordered by (filled_at,
	// exec_id) ASC.
	ListFillsByAccount(ctx context.Context, accountID string) ([]core.Fill, error)
	// ListPositionsByAccount returns an account's positions ordered by symbol
	// ASC.
	ListPositionsByAccount(ctx context.Context, accountID string) ([]core.Position, error)
	// ListSnapshotsByAccount returns an account's snapshots ordered by
	// (captured_at, id) ASC (the equity curve).
	ListSnapshotsByAccount(ctx context.Context, accountID string) ([]core.AccountSnapshot, error)
}

// LedgerBookTx is the transactional half of LedgerBookStore; it is only valid
// inside the callback passed to WithTx.
type LedgerBookTx interface {
	// GetOrderForUpdate returns the order with client_order_id, locking the
	// row with SELECT ... FOR UPDATE, or ErrNotFound when absent.
	GetOrderForUpdate(ctx context.Context, clientOrderID string) (*core.Order, error)
	// InsertOrder inserts a new order; returns ErrDuplicate if the primary key
	// already exists.
	InsertOrder(ctx context.Context, o core.Order) error
	// UpdateOrder writes the mutable order state columns (ib_order_id, status,
	// error_msg, updated_at).
	UpdateOrder(ctx context.Context, o core.Order) error

	// GetFill returns the fill with exec_id or ErrNotFound when absent.
	GetFill(ctx context.Context, execID string) (*core.Fill, error)
	// InsertFill inserts a new fill; returns ErrDuplicate if exec_id already
	// exists.
	InsertFill(ctx context.Context, f core.Fill) error

	// DeletePositionsByAccount removes every position row for the account and
	// returns the number of rows deleted.
	DeletePositionsByAccount(ctx context.Context, accountID string) (int64, error)
	// UpsertPosition inserts or replaces one (account_id, symbol) position row.
	UpsertPosition(ctx context.Context, p core.Position) error

	// InsertSnapshot inserts one account snapshot.
	InsertSnapshot(ctx context.Context, s core.AccountSnapshot) error
}
