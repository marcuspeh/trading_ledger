package repositories

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	"github.com/marcuspeh/trade_recorder/backend/app/database/models"
)

// SQL for the account ledger tables from 001_initial_schema.sql §007–010
// (orders, fills, positions, account_snapshots).

const orderColumns = "client_order_id, account_id, strategy_id, ib_order_id, " +
	"symbol, side, order_type, qty, limit_price, tif, status, error_msg, " +
	"created_at, updated_at"

const selectOrderSQL = "SELECT " + orderColumns + " FROM orders WHERE client_order_id = ?"
const selectOrderForUpdateSQL = selectOrderSQL + " FOR UPDATE"

const insertOrderSQL = "INSERT INTO orders (" +
	"client_order_id, account_id, strategy_id, ib_order_id, symbol, side, " +
	"order_type, qty, limit_price, tif, status, error_msg, created_at, updated_at" +
	") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

const updateOrderSQL = "UPDATE orders SET ib_order_id = ?, status = ?, error_msg = ?, updated_at = ? " +
	"WHERE client_order_id = ?"

const listOrdersByAccountSQL = "SELECT " + orderColumns + " FROM orders " +
	"WHERE account_id = ? ORDER BY created_at ASC, client_order_id ASC"

const fillColumns = "exec_id, client_order_id, account_id, symbol, side, qty, price, commission, filled_at"

const selectFillSQL = "SELECT " + fillColumns + " FROM fills WHERE exec_id = ?"
const insertFillSQL = "INSERT INTO fills (" + fillColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)"
const listFillsByAccountSQL = "SELECT " + fillColumns + " FROM fills " +
	"WHERE account_id = ? ORDER BY filled_at ASC, exec_id ASC"

const positionColumns = "account_id, symbol, qty, avg_cost, market_price, unrealized_pnl, updated_at"
const selectPositionsByAccountSQL = "SELECT " + positionColumns + " FROM positions " +
	"WHERE account_id = ? ORDER BY symbol ASC"
const deletePositionsByAccountSQL = "DELETE FROM positions WHERE account_id = ?"
const upsertPositionSQL = "INSERT INTO positions (" + positionColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?) " +
	"ON DUPLICATE KEY UPDATE qty = VALUES(qty), avg_cost = VALUES(avg_cost), " +
	"market_price = VALUES(market_price), unrealized_pnl = VALUES(unrealized_pnl), " +
	"updated_at = VALUES(updated_at)"
const positionCountsSQL = "SELECT account_id, COUNT(*) FROM positions GROUP BY account_id"

const accountSnapshotColumns = "id, account_id, net_liq, buying_power, realized_pnl, unrealized_pnl, captured_at"
const insertAccountSnapshotSQL = "INSERT INTO account_snapshots (" + accountSnapshotColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?)"
const listAccountSnapshotsByAccountSQL = "SELECT " + accountSnapshotColumns + " FROM account_snapshots " +
	"WHERE account_id = ? ORDER BY captured_at ASC, id ASC"
const latestAccountSnapshotsSQL = "SELECT " + accountSnapshotColumns + " FROM (" +
	"SELECT " + accountSnapshotColumns + ", " +
	"ROW_NUMBER() OVER (PARTITION BY account_id ORDER BY captured_at DESC, id DESC) AS rn " +
	"FROM account_snapshots" +
	") ranked WHERE rn = 1"

const listLedgerAccountsSQL = "SELECT DISTINCT account_id FROM (" +
	"SELECT account_id FROM orders " +
	"UNION SELECT account_id FROM fills " +
	"UNION SELECT account_id FROM positions " +
	"UNION SELECT account_id FROM account_snapshots" +
	") accounts ORDER BY account_id ASC"

const openOrderCountsSQL = "SELECT account_id, COUNT(*) FROM orders " +
	"WHERE status IN ('PENDING', 'SUBMITTED', 'PARTIAL') GROUP BY account_id"

// OrderRepo queries the orders table.
type OrderRepo struct {
	q Querier
}

// NewOrderRepo returns a repository using q (*sql.DB or *sql.Tx).
func NewOrderRepo(q Querier) *OrderRepo {
	return &OrderRepo{q: q}
}

// Get returns the order with client_order_id.
func (r *OrderRepo) Get(ctx context.Context, clientOrderID string) (*core.Order, error) {
	o, err := scanOrder(r.q.QueryRowContext(ctx, selectOrderSQL, clientOrderID))
	if err != nil {
		return nil, mapNotFound(err, "order "+clientOrderID)
	}
	return o, nil
}

// GetForUpdate locks and returns the order row with client_order_id.
func (r *OrderRepo) GetForUpdate(ctx context.Context, clientOrderID string) (*core.Order, error) {
	o, err := scanOrder(r.q.QueryRowContext(ctx, selectOrderForUpdateSQL, clientOrderID))
	if err != nil {
		return nil, mapNotFound(err, "order "+clientOrderID)
	}
	return o, nil
}

// Insert adds a new order.
func (r *OrderRepo) Insert(ctx context.Context, o core.Order) error {
	if _, err := r.q.ExecContext(ctx, insertOrderSQL,
		o.ClientOrderID,
		o.AccountID,
		o.StrategyID,
		int64PtrArg(o.IBOrderID),
		o.Symbol,
		string(o.Side),
		o.OrderType,
		decArg(o.Qty),
		decPtrArg(o.LimitPrice),
		o.TIF,
		string(o.Status),
		strPtrArg(o.ErrorMsg),
		timeArg(o.CreatedAt),
		timeArg(o.UpdatedAt),
	); err != nil {
		return fmt.Errorf("orders: insert: %w", err)
	}
	return nil
}

// Update writes the mutable order state columns.
func (r *OrderRepo) Update(ctx context.Context, o core.Order) error {
	if _, err := r.q.ExecContext(ctx, updateOrderSQL,
		int64PtrArg(o.IBOrderID),
		string(o.Status),
		strPtrArg(o.ErrorMsg),
		timeArg(o.UpdatedAt),
		o.ClientOrderID,
	); err != nil {
		return fmt.Errorf("orders: update: %w", err)
	}
	return nil
}

// ListByAccount returns an account's orders ordered by (created_at,
// client_order_id) ASC.
func (r *OrderRepo) ListByAccount(ctx context.Context, accountID string) ([]core.Order, error) {
	rows, err := r.q.QueryContext(ctx, listOrdersByAccountSQL, accountID)
	if err != nil {
		return nil, fmt.Errorf("orders: list by account: %w", err)
	}
	defer rows.Close()
	out := make([]core.Order, 0)
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("orders: list by account: %w", err)
	}
	return out, nil
}

func scanOrder(row models.ScanRow) (*core.Order, error) {
	var (
		o          core.Order
		ibOrderID  sql.NullInt64
		side       string
		qty        sql.NullString
		limitPrice sql.NullString
		status     string
		errorMsg   sql.NullString
	)
	if err := row.Scan(
		&o.ClientOrderID, &o.AccountID, &o.StrategyID, &ibOrderID,
		&o.Symbol, &side, &o.OrderType, &qty, &limitPrice, &o.TIF,
		&status, &errorMsg, &o.CreatedAt, &o.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if ibOrderID.Valid {
		v := ibOrderID.Int64
		o.IBOrderID = &v
	}
	o.Side = core.OrderSide(side)
	o.Status = core.OrderStatus(status)
	o.ErrorMsg = models.StringPtr(errorMsg)
	var err error
	if o.Qty, err = models.Decimal(qty); err != nil {
		return nil, fmt.Errorf("orders: scan qty: %w", err)
	}
	if o.LimitPrice, err = models.DecimalPtr(limitPrice); err != nil {
		return nil, fmt.Errorf("orders: scan limit_price: %w", err)
	}
	o.CreatedAt = models.TimeUTC(o.CreatedAt)
	o.UpdatedAt = models.TimeUTC(o.UpdatedAt)
	return &o, nil
}

// FillRepo queries the fills table.
type FillRepo struct {
	q Querier
}

// NewFillRepo returns a repository using q (*sql.DB or *sql.Tx).
func NewFillRepo(q Querier) *FillRepo {
	return &FillRepo{q: q}
}

// Get returns the fill with exec_id.
func (r *FillRepo) Get(ctx context.Context, execID string) (*core.Fill, error) {
	f, err := scanFill(r.q.QueryRowContext(ctx, selectFillSQL, execID))
	if err != nil {
		return nil, mapNotFound(err, "fill "+execID)
	}
	return f, nil
}

// Insert adds a new fill.
func (r *FillRepo) Insert(ctx context.Context, f core.Fill) error {
	if _, err := r.q.ExecContext(ctx, insertFillSQL,
		f.ExecID,
		f.ClientOrderID,
		f.AccountID,
		f.Symbol,
		string(f.Side),
		decArg(f.Qty),
		decArg(f.Price),
		decArg(f.Commission),
		timeArg(f.FilledAt),
	); err != nil {
		return fmt.Errorf("fills: insert: %w", err)
	}
	return nil
}

// ListByAccount returns an account's fills ordered by (filled_at, exec_id) ASC.
func (r *FillRepo) ListByAccount(ctx context.Context, accountID string) ([]core.Fill, error) {
	rows, err := r.q.QueryContext(ctx, listFillsByAccountSQL, accountID)
	if err != nil {
		return nil, fmt.Errorf("fills: list by account: %w", err)
	}
	defer rows.Close()
	out := make([]core.Fill, 0)
	for rows.Next() {
		f, err := scanFill(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fills: list by account: %w", err)
	}
	return out, nil
}

func scanFill(row models.ScanRow) (*core.Fill, error) {
	var (
		f          core.Fill
		side       string
		qty        sql.NullString
		price      sql.NullString
		commission sql.NullString
	)
	if err := row.Scan(
		&f.ExecID, &f.ClientOrderID, &f.AccountID, &f.Symbol, &side,
		&qty, &price, &commission, &f.FilledAt,
	); err != nil {
		return nil, err
	}
	f.Side = core.OrderSide(side)
	var err error
	if f.Qty, err = models.Decimal(qty); err != nil {
		return nil, fmt.Errorf("fills: scan qty: %w", err)
	}
	if f.Price, err = models.Decimal(price); err != nil {
		return nil, fmt.Errorf("fills: scan price: %w", err)
	}
	if f.Commission, err = models.Decimal(commission); err != nil {
		return nil, fmt.Errorf("fills: scan commission: %w", err)
	}
	f.FilledAt = models.TimeUTC(f.FilledAt)
	return &f, nil
}

// PositionRepo queries the positions table.
type PositionRepo struct {
	q Querier
}

// NewPositionRepo returns a repository using q (*sql.DB or *sql.Tx).
func NewPositionRepo(q Querier) *PositionRepo {
	return &PositionRepo{q: q}
}

// ListByAccount returns an account's positions ordered by symbol ASC.
func (r *PositionRepo) ListByAccount(ctx context.Context, accountID string) ([]core.Position, error) {
	rows, err := r.q.QueryContext(ctx, selectPositionsByAccountSQL, accountID)
	if err != nil {
		return nil, fmt.Errorf("positions: list by account: %w", err)
	}
	defer rows.Close()
	out := make([]core.Position, 0)
	for rows.Next() {
		p, err := scanPosition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("positions: list by account: %w", err)
	}
	return out, nil
}

// DeleteByAccount removes every position row for accountID and returns the
// number of rows deleted.
func (r *PositionRepo) DeleteByAccount(ctx context.Context, accountID string) (int64, error) {
	res, err := r.q.ExecContext(ctx, deletePositionsByAccountSQL, accountID)
	if err != nil {
		return 0, fmt.Errorf("positions: delete by account: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("positions: delete rows affected: %w", err)
	}
	return n, nil
}

// Upsert inserts or replaces one (account_id, symbol) position.
func (r *PositionRepo) Upsert(ctx context.Context, p core.Position) error {
	if _, err := r.q.ExecContext(ctx, upsertPositionSQL,
		p.AccountID,
		p.Symbol,
		decArg(p.Qty),
		decArg(p.AvgCost),
		decPtrArg(p.MarketPrice),
		decArg(p.UnrealizedPnL),
		timeArg(p.UpdatedAt),
	); err != nil {
		return fmt.Errorf("positions: upsert: %w", err)
	}
	return nil
}

// CountsByAccount returns the number of position rows per account.
func (r *PositionRepo) CountsByAccount(ctx context.Context) (map[string]int, error) {
	return queryCounts(ctx, r.q, positionCountsSQL, "positions: counts")
}

func scanPosition(row models.ScanRow) (*core.Position, error) {
	var (
		p           core.Position
		qty         sql.NullString
		avgCost     sql.NullString
		marketPrice sql.NullString
		unrealized  sql.NullString
	)
	if err := row.Scan(
		&p.AccountID, &p.Symbol, &qty, &avgCost, &marketPrice, &unrealized, &p.UpdatedAt,
	); err != nil {
		return nil, err
	}
	var err error
	if p.Qty, err = models.Decimal(qty); err != nil {
		return nil, fmt.Errorf("positions: scan qty: %w", err)
	}
	if p.AvgCost, err = models.Decimal(avgCost); err != nil {
		return nil, fmt.Errorf("positions: scan avg_cost: %w", err)
	}
	if p.MarketPrice, err = models.DecimalPtr(marketPrice); err != nil {
		return nil, fmt.Errorf("positions: scan market_price: %w", err)
	}
	if p.UnrealizedPnL, err = models.Decimal(unrealized); err != nil {
		return nil, fmt.Errorf("positions: scan unrealized_pnl: %w", err)
	}
	p.UpdatedAt = models.TimeUTC(p.UpdatedAt)
	return &p, nil
}

// AccountSnapshotRepo queries the account_snapshots table.
type AccountSnapshotRepo struct {
	q Querier
}

// NewAccountSnapshotRepo returns a repository using q (*sql.DB or *sql.Tx).
func NewAccountSnapshotRepo(q Querier) *AccountSnapshotRepo {
	return &AccountSnapshotRepo{q: q}
}

// Insert adds one snapshot.
func (r *AccountSnapshotRepo) Insert(ctx context.Context, s core.AccountSnapshot) error {
	if _, err := r.q.ExecContext(ctx, insertAccountSnapshotSQL,
		s.ID,
		s.AccountID,
		decArg(s.NetLiq),
		decArg(s.BuyingPower),
		decArg(s.RealizedPnL),
		decArg(s.UnrealizedPnL),
		timeArg(s.CapturedAt),
	); err != nil {
		return fmt.Errorf("account_snapshots: insert: %w", err)
	}
	return nil
}

// ListByAccount returns an account's snapshots ordered by (captured_at, id)
// ASC.
func (r *AccountSnapshotRepo) ListByAccount(ctx context.Context, accountID string) ([]core.AccountSnapshot, error) {
	rows, err := r.q.QueryContext(ctx, listAccountSnapshotsByAccountSQL, accountID)
	if err != nil {
		return nil, fmt.Errorf("account_snapshots: list by account: %w", err)
	}
	defer rows.Close()
	out := make([]core.AccountSnapshot, 0)
	for rows.Next() {
		s, err := scanAccountSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("account_snapshots: list by account: %w", err)
	}
	return out, nil
}

// LatestByAccount returns the latest snapshot per account.
func (r *AccountSnapshotRepo) LatestByAccount(ctx context.Context) (map[string]core.AccountSnapshot, error) {
	rows, err := r.q.QueryContext(ctx, latestAccountSnapshotsSQL)
	if err != nil {
		return nil, fmt.Errorf("account_snapshots: latest: %w", err)
	}
	defer rows.Close()
	out := make(map[string]core.AccountSnapshot)
	for rows.Next() {
		s, err := scanAccountSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out[s.AccountID] = *s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("account_snapshots: latest: %w", err)
	}
	return out, nil
}

func scanAccountSnapshot(row models.ScanRow) (*core.AccountSnapshot, error) {
	var (
		s           core.AccountSnapshot
		netLiq      sql.NullString
		buyingPower sql.NullString
		realized    sql.NullString
		unrealized  sql.NullString
	)
	if err := row.Scan(
		&s.ID, &s.AccountID, &netLiq, &buyingPower, &realized, &unrealized, &s.CapturedAt,
	); err != nil {
		return nil, err
	}
	var err error
	if s.NetLiq, err = models.Decimal(netLiq); err != nil {
		return nil, fmt.Errorf("account_snapshots: scan net_liq: %w", err)
	}
	if s.BuyingPower, err = models.Decimal(buyingPower); err != nil {
		return nil, fmt.Errorf("account_snapshots: scan buying_power: %w", err)
	}
	if s.RealizedPnL, err = models.Decimal(realized); err != nil {
		return nil, fmt.Errorf("account_snapshots: scan realized_pnl: %w", err)
	}
	if s.UnrealizedPnL, err = models.Decimal(unrealized); err != nil {
		return nil, fmt.Errorf("account_snapshots: scan unrealized_pnl: %w", err)
	}
	s.CapturedAt = models.TimeUTC(s.CapturedAt)
	return &s, nil
}

// LedgerBookRepo groups the read-side ledger book queries that span tables.
type LedgerBookRepo struct {
	q Querier
}

// NewLedgerBookRepo returns a repository using q (*sql.DB or *sql.Tx).
func NewLedgerBookRepo(q Querier) *LedgerBookRepo {
	return &LedgerBookRepo{q: q}
}

// ListAccounts returns every account id present in the ledger book tables,
// sorted ascending.
func (r *LedgerBookRepo) ListAccounts(ctx context.Context) ([]string, error) {
	rows, err := r.q.QueryContext(ctx, listLedgerAccountsSQL)
	if err != nil {
		return nil, fmt.Errorf("ledger book: list accounts: %w", err)
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("ledger book: scan account: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ledger book: list accounts: %w", err)
	}
	return out, nil
}

// OpenOrderCounts returns the number of open orders per account.
func (r *LedgerBookRepo) OpenOrderCounts(ctx context.Context) (map[string]int, error) {
	return queryCounts(ctx, r.q, openOrderCountsSQL, "orders: open counts")
}

func queryCounts(ctx context.Context, q Querier, query, contextName string) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", contextName, err)
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var accountID string
		var n int
		if err := rows.Scan(&accountID, &n); err != nil {
			return nil, fmt.Errorf("%s: scan: %w", contextName, err)
		}
		out[accountID] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", contextName, err)
	}
	return out, nil
}

func int64PtrArg(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
