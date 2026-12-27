package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	"github.com/marcuspeh/trade_recorder/backend/app/database/repositories"
	ledgerstore "github.com/marcuspeh/trade_recorder/backend/internal/store"
)

// SQLLedgerBookStore adapts the repositories package to LedgerBookStore. It is
// the production implementation wired in main.go.
type SQLLedgerBookStore struct {
	db repositories.DB
}

// NewSQLLedgerBookStore returns a LedgerBookStore backed by db.
func NewSQLLedgerBookStore(db repositories.DB) *SQLLedgerBookStore {
	return &SQLLedgerBookStore{db: db}
}

var _ LedgerBookStore = (*SQLLedgerBookStore)(nil)

// mapLedgerStoreErr translates repository sentinels/MySQL duplicate-key errors
// into the store contract: ErrNotFound and ErrDuplicate.
func mapLedgerStoreErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, repositories.ErrNotFound) {
		return ErrNotFound
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return fmt.Errorf("%w: %w", ledgerstore.ErrDuplicate, err)
	}
	return err
}

func (s *SQLLedgerBookStore) WithTx(ctx context.Context, fn func(tx LedgerBookTx) error) error {
	return repositories.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		return fn(&sqlLedgerBookTx{tx: tx})
	})
}

func (s *SQLLedgerBookStore) ListAccounts(ctx context.Context) ([]string, error) {
	a, err := repositories.NewLedgerBookRepo(s.db).ListAccounts(ctx)
	return a, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) LatestSnapshots(ctx context.Context) (map[string]core.AccountSnapshot, error) {
	snaps, err := repositories.NewAccountSnapshotRepo(s.db).LatestByAccount(ctx)
	return snaps, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) OpenOrderCounts(ctx context.Context) (map[string]int, error) {
	counts, err := repositories.NewLedgerBookRepo(s.db).OpenOrderCounts(ctx)
	return counts, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) PositionCounts(ctx context.Context) (map[string]int, error) {
	counts, err := repositories.NewPositionRepo(s.db).CountsByAccount(ctx)
	return counts, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) ListOrdersByAccount(ctx context.Context, accountID string) ([]core.Order, error) {
	orders, err := repositories.NewOrderRepo(s.db).ListByAccount(ctx, accountID)
	return orders, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) ListFillsByAccount(ctx context.Context, accountID string) ([]core.Fill, error) {
	fills, err := repositories.NewFillRepo(s.db).ListByAccount(ctx, accountID)
	return fills, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) ListPositionsByAccount(ctx context.Context, accountID string) ([]core.Position, error) {
	positions, err := repositories.NewPositionRepo(s.db).ListByAccount(ctx, accountID)
	return positions, mapLedgerStoreErr(err)
}

func (s *SQLLedgerBookStore) ListSnapshotsByAccount(ctx context.Context, accountID string) ([]core.AccountSnapshot, error) {
	snaps, err := repositories.NewAccountSnapshotRepo(s.db).ListByAccount(ctx, accountID)
	return snaps, mapLedgerStoreErr(err)
}

type sqlLedgerBookTx struct {
	tx *sql.Tx
}

func (t *sqlLedgerBookTx) GetOrderForUpdate(ctx context.Context, clientOrderID string) (*core.Order, error) {
	o, err := repositories.NewOrderRepo(t.tx).GetForUpdate(ctx, clientOrderID)
	if err != nil {
		return nil, mapLedgerStoreErr(err)
	}
	return o, nil
}

func (t *sqlLedgerBookTx) InsertOrder(ctx context.Context, o core.Order) error {
	return mapLedgerStoreErr(repositories.NewOrderRepo(t.tx).Insert(ctx, o))
}

func (t *sqlLedgerBookTx) UpdateOrder(ctx context.Context, o core.Order) error {
	return mapLedgerStoreErr(repositories.NewOrderRepo(t.tx).Update(ctx, o))
}

func (t *sqlLedgerBookTx) GetFill(ctx context.Context, execID string) (*core.Fill, error) {
	f, err := repositories.NewFillRepo(t.tx).Get(ctx, execID)
	if err != nil {
		return nil, mapLedgerStoreErr(err)
	}
	return f, nil
}

func (t *sqlLedgerBookTx) InsertFill(ctx context.Context, f core.Fill) error {
	return mapLedgerStoreErr(repositories.NewFillRepo(t.tx).Insert(ctx, f))
}

func (t *sqlLedgerBookTx) DeletePositionsByAccount(ctx context.Context, accountID string) (int64, error) {
	n, err := repositories.NewPositionRepo(t.tx).DeleteByAccount(ctx, accountID)
	return n, mapLedgerStoreErr(err)
}

func (t *sqlLedgerBookTx) UpsertPosition(ctx context.Context, p core.Position) error {
	return mapLedgerStoreErr(repositories.NewPositionRepo(t.tx).Upsert(ctx, p))
}

func (t *sqlLedgerBookTx) InsertSnapshot(ctx context.Context, s core.AccountSnapshot) error {
	return mapLedgerStoreErr(repositories.NewAccountSnapshotRepo(t.tx).Insert(ctx, s))
}
