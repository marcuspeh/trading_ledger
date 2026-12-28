package services

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	ledgerstore "github.com/marcuspeh/trade_recorder/backend/internal/store"
)

// LedgerBookStore and LedgerBookTx are the account-ledger persistence ports
// (defined in internal/store so the in-memory test implementation can share
// them without an import cycle).
type (
	LedgerBookStore = ledgerstore.LedgerBookStore
	LedgerBookTx    = ledgerstore.LedgerBookTx
)

// ledgerTxAttempts bounds the retry loop when a concurrent create transaction
// inserts the same primary key first; the retry then takes the replay/update
// path instead of failing the request.
const ledgerTxAttempts = 3

// LedgerBookConfig configures LedgerBookService. Zero values select production
// defaults: time.Now, slog.Default, and monotonic ULID ids from crypto/rand.
type LedgerBookConfig struct {
	Now    func() time.Time
	Logger *slog.Logger
	NewID  func(now time.Time) (string, error)
}

// LedgerBookService implements the account ledger from the architecture spec
// §4.2/§5: order recording (idempotent on client_order_id), fill appends
// (idempotent on exec_id), bulk position sync, periodic account snapshots and
// the portfolio summary / account detail reads. SQL is abstracted behind
// LedgerBookStore (SQLLedgerBookStore in production, in-memory in tests).
type LedgerBookService struct {
	store     LedgerBookStore
	now       func() time.Time
	logger    *slog.Logger
	newIDFunc func(now time.Time) (string, error)
	entropy   *ulid.LockedMonotonicReader
}

// NewLedgerBookService builds a LedgerBookService over store.
func NewLedgerBookService(store LedgerBookStore, cfg LedgerBookConfig) *LedgerBookService {
	if store == nil {
		panic("services: nil LedgerBookStore")
	}
	s := &LedgerBookService{
		store:     store,
		now:       cfg.Now,
		logger:    cfg.Logger,
		newIDFunc: cfg.NewID,
		entropy: &ulid.LockedMonotonicReader{
			MonotonicReader: ulid.Monotonic(rand.Reader, 0),
		},
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	return s
}

func (s *LedgerBookService) newID(now time.Time) (string, error) {
	if s.newIDFunc != nil {
		return s.newIDFunc(now)
	}
	id, err := ulid.New(ulid.Timestamp(now), s.entropy)
	if err != nil {
		return "", fmt.Errorf("services: generate ulid: %w", err)
	}
	return id.String(), nil
}

// withTxRetry runs fn in a store transaction, retrying a bounded number of
// times when a concurrent insert beats it to the primary key.
func (s *LedgerBookService) withTxRetry(ctx context.Context, fn func(tx LedgerBookTx) error) error {
	var err error
	for attempt := 0; attempt < ledgerTxAttempts; attempt++ {
		err = s.store.WithTx(ctx, fn)
		if !errors.Is(err, ledgerstore.ErrDuplicate) {
			return err
		}
	}
	return err
}

// normalizeTime stores timestamps at DATETIME(3) millisecond precision in UTC
// so values written to MySQL and values compared for idempotent replays agree.
func normalizeTime(t time.Time) time.Time {
	return t.UTC().Round(time.Millisecond)
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneDecPtr(p *decimal.Decimal) *decimal.Decimal {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func decPtrEqual(a, b *decimal.Decimal) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func strPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func cloneOrder(o core.Order) core.Order {
	o.IBOrderID = cloneInt64Ptr(o.IBOrderID)
	o.LimitPrice = cloneDecPtr(o.LimitPrice)
	o.ErrorMsg = cloneStringPtr(o.ErrorMsg)
	return o
}

// RecordOrder records a new order or updates an existing order's mutable state
// (POST /ledger/orders). It is idempotent on client_order_id: replaying the
// same order returns the stored row with created=false (200); the first write
// returns created=true (201). Reusing a client_order_id with different
// immutable fields returns a 409 ConflictError.
func (s *LedgerBookService) RecordOrder(ctx context.Context, in OrderUpsert) (*core.Order, bool, error) {
	now := normalizeTime(s.now())
	clientOrderID := strings.TrimSpace(in.ClientOrderID)
	if clientOrderID == "" {
		return nil, false, validationError("client_order_id", "client_order_id is required")
	}

	var result *core.Order
	created := false
	err := s.withTxRetry(ctx, func(tx LedgerBookTx) error {
		// Reset per attempt in case a duplicate-key retry re-enters.
		result = nil
		created = false

		existing, err := tx.GetOrderForUpdate(ctx, clientOrderID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}

		if existing == nil {
			o := core.Order{
				ClientOrderID: clientOrderID,
				Status:        core.OrderStatusPending,
			}
			if in.AccountID.Set {
				o.AccountID = in.AccountID.Value
			}
			if in.StrategyID.Set {
				o.StrategyID = in.StrategyID.Value
			}
			if in.IBOrderID.Set {
				o.IBOrderID = cloneInt64Ptr(in.IBOrderID.Value)
			}
			if in.Symbol.Set {
				o.Symbol = in.Symbol.Value
			}
			if in.Side.Set {
				o.Side = in.Side.Value
			}
			if in.OrderType.Set {
				o.OrderType = in.OrderType.Value
			}
			if in.Qty.Set {
				o.Qty = in.Qty.Value
			}
			if in.LimitPrice.Set {
				o.LimitPrice = cloneDecPtr(in.LimitPrice.Value)
			}
			if in.TIF.Set {
				o.TIF = in.TIF.Value
			}
			if in.Status.Set {
				o.Status = in.Status.Value
			}
			if in.ErrorMsg.Set {
				o.ErrorMsg = cloneStringPtr(in.ErrorMsg.Value)
			}
			norm, err := core.NormalizeOrder(o)
			if err != nil {
				return mapCoreError(err)
			}
			norm.CreatedAt = now
			norm.UpdatedAt = now
			if err := tx.InsertOrder(ctx, norm); err != nil {
				return err
			}
			result = &norm
			created = true
			return nil
		}

		if err := checkOrderImmutable(*existing, in); err != nil {
			return err
		}

		updated := cloneOrder(*existing)
		changed := false

		if in.Status.Set {
			st := core.OrderStatus(strings.ToUpper(strings.TrimSpace(string(in.Status.Value))))
			if !st.Valid() {
				return validationError("status", "status must be PENDING, SUBMITTED, PARTIAL, FILLED, CANCELLED or REJECTED")
			}
			if updated.Status != st {
				updated.Status = st
				changed = true
			}
		}
		if in.IBOrderID.Set {
			newIB := cloneInt64Ptr(in.IBOrderID.Value)
			if !int64PtrEqual(newIB, updated.IBOrderID) {
				updated.IBOrderID = newIB
				changed = true
			}
		}
		if in.ErrorMsg.Set {
			newMsg := cloneStringPtr(in.ErrorMsg.Value)
			if !strPtrEqual(newMsg, updated.ErrorMsg) {
				updated.ErrorMsg = newMsg
				changed = true
			}
		}

		if !changed {
			result = existing
			return nil
		}
		updated.UpdatedAt = now
		if err := tx.UpdateOrder(ctx, updated); err != nil {
			return err
		}
		result = &updated
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return result, created, nil
}

// checkOrderImmutable verifies that every supplied immutable identity field
// matches the stored order. It returns a ConflictError naming the first
// differing field, or nil.
func checkOrderImmutable(existing core.Order, in OrderUpsert) error {
	conflict := func(field string) error {
		return &ConflictError{
			Code:    "order_conflict",
			Message: fmt.Sprintf("client_order_id already exists with a different %s", field),
			Details: map[string]any{"client_order_id": existing.ClientOrderID, "field": field},
		}
	}
	if in.AccountID.Set && strings.TrimSpace(in.AccountID.Value) != existing.AccountID {
		return conflict("account_id")
	}
	if in.StrategyID.Set && strings.TrimSpace(in.StrategyID.Value) != existing.StrategyID {
		return conflict("strategy_id")
	}
	if in.Symbol.Set && strings.ToUpper(strings.TrimSpace(in.Symbol.Value)) != existing.Symbol {
		return conflict("symbol")
	}
	if in.Side.Set {
		side := core.OrderSide(strings.ToUpper(strings.TrimSpace(string(in.Side.Value))))
		if side != existing.Side {
			return conflict("side")
		}
	}
	if in.OrderType.Set && strings.ToUpper(strings.TrimSpace(in.OrderType.Value)) != existing.OrderType {
		return conflict("order_type")
	}
	if in.Qty.Set && !core.RoundMoney(in.Qty.Value).Equal(existing.Qty) {
		return conflict("qty")
	}
	if in.LimitPrice.Set {
		var lp *decimal.Decimal
		if in.LimitPrice.Value != nil {
			v := core.RoundMoney(*in.LimitPrice.Value)
			lp = &v
		}
		if !decPtrEqual(lp, existing.LimitPrice) {
			return conflict("limit_price")
		}
	}
	if in.TIF.Set && strings.ToUpper(strings.TrimSpace(in.TIF.Value)) != existing.TIF {
		return conflict("tif")
	}
	return nil
}

// RecordFill appends a fill (POST /ledger/fills), idempotent on exec_id. The
// parent order must exist; the fill's account_id, symbol and side must match
// it. Supplied ib_order_id / status update the parent order's state in the
// same transaction. A replay with identical fields returns the stored fill
// with created=false (200); a differing payload for the same exec_id returns
// 409.
func (s *LedgerBookService) RecordFill(ctx context.Context, in FillInput) (*core.Fill, bool, error) {
	now := normalizeTime(s.now())
	var status *core.OrderStatus
	if in.Status != nil {
		st := core.OrderStatus(strings.ToUpper(strings.TrimSpace(string(*in.Status))))
		if !st.Valid() {
			return nil, false, validationError("status", "status must be PENDING, SUBMITTED, PARTIAL, FILLED, CANCELLED or REJECTED")
		}
		status = &st
	}
	f, err := core.NormalizeFill(core.Fill{
		ExecID:        in.ExecID,
		ClientOrderID: in.ClientOrderID,
		AccountID:     in.AccountID,
		Symbol:        in.Symbol,
		Side:          in.Side,
		Qty:           in.Qty,
		Price:         in.Price,
		Commission:    in.Commission,
		FilledAt:      in.FilledAt,
	}, now)
	if err != nil {
		return nil, false, mapCoreError(err)
	}
	f.FilledAt = normalizeTime(f.FilledAt)
	ibOrderID := cloneInt64Ptr(in.IBOrderID)

	var result *core.Fill
	created := false
	err = s.withTxRetry(ctx, func(tx LedgerBookTx) error {
		result = nil
		created = false

		existing, err := tx.GetFill(ctx, f.ExecID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if existing != nil {
			if !fillFingerprintEqual(*existing, f) {
				return &ConflictError{
					Code:    "idempotency_conflict",
					Message: "exec_id was already used with a different request",
					Details: map[string]any{"exec_id": f.ExecID},
				}
			}
			result = existing
			return nil
		}

		order, err := tx.GetOrderForUpdate(ctx, f.ClientOrderID)
		if err != nil {
			return wrapNotFound(err, "order", f.ClientOrderID)
		}
		if order.AccountID != f.AccountID || order.Symbol != f.Symbol || order.Side != f.Side {
			return &ConflictError{
				Code:    "fill_order_mismatch",
				Message: "fill does not match its order's account_id, symbol or side",
				Details: map[string]any{"client_order_id": order.ClientOrderID},
			}
		}
		if err := tx.InsertFill(ctx, f); err != nil {
			return err
		}

		changed := false
		if ibOrderID != nil && !int64PtrEqual(order.IBOrderID, ibOrderID) {
			order.IBOrderID = cloneInt64Ptr(ibOrderID)
			changed = true
		}
		if status != nil && order.Status != *status {
			order.Status = *status
			changed = true
		}
		if changed {
			order.UpdatedAt = now
			if err := tx.UpdateOrder(ctx, *order); err != nil {
				return err
			}
		}
		stored := f
		result = &stored
		created = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return result, created, nil
}

func fillFingerprintEqual(a, b core.Fill) bool {
	return a.ExecID == b.ExecID &&
		a.ClientOrderID == b.ClientOrderID &&
		a.AccountID == b.AccountID &&
		a.Symbol == b.Symbol &&
		a.Side == b.Side &&
		a.Qty.Equal(b.Qty) &&
		a.Price.Equal(b.Price) &&
		a.Commission.Equal(b.Commission) &&
		a.FilledAt.Equal(b.FilledAt)
}

// SyncPositions replaces the full position snapshot for one account (POST
// /ledger/positions/sync). Positions absent from the payload are deleted; each
// supplied row is upserted. Duplicate symbols in one payload are rejected.
func (s *LedgerBookService) SyncPositions(ctx context.Context, in PositionSyncInput) (*PositionSyncResult, error) {
	accountID, err := core.NormalizeAccountID(in.AccountID)
	if err != nil {
		return nil, mapCoreError(err)
	}
	now := normalizeTime(s.now())

	positions := make([]core.Position, 0, len(in.Positions))
	seen := make(map[string]struct{}, len(in.Positions))
	for _, item := range in.Positions {
		p, err := core.NormalizePosition(core.Position{
			AccountID:     accountID,
			Symbol:        item.Symbol,
			Qty:           item.Qty,
			AvgCost:       item.AvgCost,
			MarketPrice:   item.MarketPrice,
			UnrealizedPnL: item.UnrealizedPnL,
			UpdatedAt:     now,
		})
		if err != nil {
			return nil, mapCoreError(err)
		}
		if _, dup := seen[p.Symbol]; dup {
			return nil, validationError("positions", fmt.Sprintf("duplicate symbol %q in positions", p.Symbol))
		}
		seen[p.Symbol] = struct{}{}
		positions = append(positions, p)
	}

	var removed int64
	err = s.store.WithTx(ctx, func(tx LedgerBookTx) error {
		var err error
		removed, err = tx.DeletePositionsByAccount(ctx, accountID)
		if err != nil {
			return err
		}
		for i := range positions {
			if err := tx.UpsertPosition(ctx, positions[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &PositionSyncResult{
		AccountID: accountID,
		Synced:    len(positions),
		Removed:   removed,
	}, nil
}

// RecordSnapshot inserts one account snapshot (POST /ledger/snapshots).
func (s *LedgerBookService) RecordSnapshot(ctx context.Context, in SnapshotInput) (*core.AccountSnapshot, error) {
	now := normalizeTime(s.now())
	snap, err := core.NormalizeSnapshot(core.AccountSnapshot{
		AccountID:     in.AccountID,
		NetLiq:        in.NetLiq,
		BuyingPower:   in.BuyingPower,
		RealizedPnL:   in.RealizedPnL,
		UnrealizedPnL: in.UnrealizedPnL,
		CapturedAt:    in.CapturedAt,
	}, now)
	if err != nil {
		return nil, mapCoreError(err)
	}
	snap.CapturedAt = normalizeTime(snap.CapturedAt)
	id, err := s.newID(now)
	if err != nil {
		return nil, err
	}
	snap.ID = id
	err = s.store.WithTx(ctx, func(tx LedgerBookTx) error {
		return tx.InsertSnapshot(ctx, snap)
	})
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

// PortfolioSummary aggregates the latest snapshot, PnL, equity, open-order
// count, position count and status for every account in the ledger book (GET
// /ledger/portfolio/summary).
func (s *LedgerBookService) PortfolioSummary(ctx context.Context) (*PortfolioSummary, error) {
	accounts, err := s.store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	latest, err := s.store.LatestSnapshots(ctx)
	if err != nil {
		return nil, err
	}
	openOrders, err := s.store.OpenOrderCounts(ctx)
	if err != nil {
		return nil, err
	}
	positionCounts, err := s.store.PositionCounts(ctx)
	if err != nil {
		return nil, err
	}

	result := &PortfolioSummary{Accounts: make([]AccountSummary, 0, len(accounts))}
	var totals PortfolioTotals
	for _, accountID := range accounts {
		a := AccountSummary{
			AccountID:  accountID,
			OpenOrders: openOrders[accountID],
			Positions:  positionCounts[accountID],
			Status:     AccountStatusNoSnapshot,
		}
		if snap, ok := latest[accountID]; ok {
			a.NetLiq = cloneDecPtr(&snap.NetLiq)
			a.BuyingPower = cloneDecPtr(&snap.BuyingPower)
			a.RealizedPnL = cloneDecPtr(&snap.RealizedPnL)
			a.UnrealizedPnL = cloneDecPtr(&snap.UnrealizedPnL)
			captured := snap.CapturedAt
			a.LastSnapshotAt = &captured
			a.Status = AccountStatusOK
			totals.NetLiq = totals.NetLiq.Add(snap.NetLiq)
			totals.BuyingPower = totals.BuyingPower.Add(snap.BuyingPower)
			totals.RealizedPnL = totals.RealizedPnL.Add(snap.RealizedPnL)
			totals.UnrealizedPnL = totals.UnrealizedPnL.Add(snap.UnrealizedPnL)
		}
		result.Accounts = append(result.Accounts, a)
	}
	result.Totals = totals
	return result, nil
}

// AccountDetail returns one account's snapshot equity curve, orders, fills and
// positions (GET /ledger/accounts/{id}/detail). It returns ErrNotFound when
// the account has no rows in any ledger book table.
func (s *LedgerBookService) AccountDetail(ctx context.Context, accountID string) (*AccountDetail, error) {
	id := strings.TrimSpace(accountID)
	if id == "" {
		return nil, ErrNotFound
	}
	snapshots, err := s.store.ListSnapshotsByAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	orders, err := s.store.ListOrdersByAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	fills, err := s.store.ListFillsByAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	positions, err := s.store.ListPositionsByAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(snapshots) == 0 && len(orders) == 0 && len(fills) == 0 && len(positions) == 0 {
		return nil, fmt.Errorf("%w: account %s", ErrNotFound, id)
	}
	return &AccountDetail{
		AccountID: id,
		Snapshots: snapshots,
		Orders:    orders,
		Fills:     fills,
		Positions: positions,
		Metrics:   core.ComputeTearsheet(snapshots, orders, fills),
	}, nil
}
