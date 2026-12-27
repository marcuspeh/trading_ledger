package services

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	"github.com/marcuspeh/trade_recorder/backend/internal/memstore"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

type ledgerBookHarness struct {
	t     *testing.T
	now   time.Time
	store *memstore.LedgerBook
	svc   *LedgerBookService
}

func newLedgerBookHarness(t *testing.T) *ledgerBookHarness {
	t.Helper()
	h := &ledgerBookHarness{
		t:   t,
		now: time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC),
	}
	h.store = memstore.NewLedgerBook()
	h.svc = NewLedgerBookService(h.store, LedgerBookConfig{
		Now:    func() time.Time { return h.now },
		Logger: discardLogger(),
	})
	return h
}

func (h *ledgerBookHarness) advance(d time.Duration) { h.now = h.now.Add(d) }

func mustDecSvc(t *testing.T, s string) decimal.Decimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	if err != nil {
		t.Fatalf("decimal %q: %v", s, err)
	}
	return d
}

func fullOrderUpsert(t *testing.T, clientOrderID string) OrderUpsert {
	t.Helper()
	lp := mustDecSvc(t, "248.4")
	return OrderUpsert{
		ClientOrderID: clientOrderID,
		AccountID:     Some("U111111"),
		StrategyID:    Some("strat_a"),
		Symbol:        Some("aapl"),
		Side:          Some(core.OrderSideBuy),
		OrderType:     Some("limit"),
		Qty:           Some(mustDecSvc(t, "50")),
		LimitPrice:    Some(&lp),
		TIF:           Some("day"),
	}
}

func TestLedgerBookServiceRecordOrderLifecycle(t *testing.T) {
	h := newLedgerBookHarness(t)
	ctx := context.Background()

	in := fullOrderUpsert(t, "stratA-20261222-001")
	order, created, err := h.svc.RecordOrder(ctx, in)
	if err != nil {
		t.Fatalf("RecordOrder create: %v", err)
	}
	if !created {
		t.Fatal("created = false, want true")
	}
	if order.Symbol != "AAPL" || order.OrderType != "LIMIT" || order.TIF != "DAY" || order.Side != core.OrderSideBuy {
		t.Errorf("not normalized: %+v", order)
	}
	if order.Status != core.OrderStatusPending {
		t.Errorf("status = %q, want default PENDING", order.Status)
	}
	if !order.Qty.Equal(mustDecSvc(t, "50")) {
		t.Errorf("qty = %s", order.Qty)
	}
	if order.LimitPrice == nil || !order.LimitPrice.Equal(mustDecSvc(t, "248.4")) {
		t.Errorf("limit_price = %v", order.LimitPrice)
	}
	createdAt, updatedAt := order.CreatedAt, order.UpdatedAt

	// Identical replay is idempotent and does not touch timestamps.
	h.advance(time.Minute)
	replay, created, err := h.svc.RecordOrder(ctx, in)
	if err != nil {
		t.Fatalf("RecordOrder replay: %v", err)
	}
	if created {
		t.Fatal("replay created = true, want false")
	}
	if !replay.CreatedAt.Equal(createdAt) || !replay.UpdatedAt.Equal(updatedAt) {
		t.Errorf("replay timestamps changed: %v %v", replay.CreatedAt, replay.UpdatedAt)
	}

	// Updating mutable state applies only the supplied fields.
	ibID := int64(4021)
	msg := "partial fill"
	h.advance(time.Minute)
	upd := OrderUpsert{
		ClientOrderID: in.ClientOrderID,
		IBOrderID:     Some(&ibID),
		Status:        Some(core.OrderStatusPartial),
		ErrorMsg:      Some(&msg),
	}
	updated, created, err := h.svc.RecordOrder(ctx, upd)
	if err != nil {
		t.Fatalf("RecordOrder update: %v", err)
	}
	if created {
		t.Fatal("update created = true")
	}
	if updated.Status != core.OrderStatusPartial || updated.IBOrderID == nil || *updated.IBOrderID != 4021 {
		t.Errorf("update not applied: %+v", updated)
	}
	if updated.ErrorMsg == nil || *updated.ErrorMsg != msg {
		t.Errorf("error_msg = %v", updated.ErrorMsg)
	}
	if !updated.CreatedAt.Equal(createdAt) || !updated.UpdatedAt.Equal(h.now) {
		t.Errorf("timestamps: created=%v updated=%v now=%v", updated.CreatedAt, updated.UpdatedAt, h.now)
	}
	if updated.Symbol != "AAPL" || updated.AccountID != "U111111" {
		t.Errorf("omitted fields changed: %+v", updated)
	}

	// Clearing error_msg with explicit null works.
	cleared, _, err := h.svc.RecordOrder(ctx, OrderUpsert{
		ClientOrderID: in.ClientOrderID,
		ErrorMsg:      Some[*string](nil),
	})
	if err != nil {
		t.Fatalf("RecordOrder clear error: %v", err)
	}
	if cleared.ErrorMsg != nil {
		t.Errorf("error_msg not cleared: %v", *cleared.ErrorMsg)
	}

	// Changing an immutable field conflicts.
	bad := fullOrderUpsert(t, "stratA-20261222-001")
	bad.Qty = Some(mustDecSvc(t, "51"))
	_, _, err = h.svc.RecordOrder(ctx, bad)
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "order_conflict" {
		t.Fatalf("immutable change err = %v, want order_conflict", err)
	}
	if conflict.Details["field"] != "qty" {
		t.Errorf("conflict field = %v, want qty", conflict.Details["field"])
	}
	if stored, _ := h.store.ListOrdersByAccount(ctx, "U111111"); len(stored) != 1 || !stored[0].Qty.Equal(mustDecSvc(t, "50")) {
		t.Errorf("conflicting update mutated stored order: %+v", stored)
	}
}

func TestLedgerBookServiceRecordOrderValidation(t *testing.T) {
	h := newLedgerBookHarness(t)
	ctx := context.Background()

	cases := []struct {
		name  string
		in    OrderUpsert
		field string
	}{
		{"missing client_order_id", OrderUpsert{}, "client_order_id"},
		{"missing account_id", func() OrderUpsert { o := fullOrderUpsert(t, "c1"); o.AccountID = Optional[string]{}; return o }(), "account_id"},
		{"missing strategy_id", func() OrderUpsert { o := fullOrderUpsert(t, "c2"); o.StrategyID = Optional[string]{}; return o }(), "strategy_id"},
		{"missing symbol", func() OrderUpsert { o := fullOrderUpsert(t, "c3"); o.Symbol = Optional[string]{}; return o }(), "symbol"},
		{"missing side", func() OrderUpsert { o := fullOrderUpsert(t, "c4"); o.Side = Optional[core.OrderSide]{}; return o }(), "side"},
		{"missing order_type", func() OrderUpsert { o := fullOrderUpsert(t, "c5"); o.OrderType = Optional[string]{}; return o }(), "order_type"},
		{"missing qty", func() OrderUpsert { o := fullOrderUpsert(t, "c6"); o.Qty = Optional[decimal.Decimal]{}; return o }(), "qty"},
		{"missing tif", func() OrderUpsert { o := fullOrderUpsert(t, "c7"); o.TIF = Optional[string]{}; return o }(), "tif"},
		{"bad status", func() OrderUpsert {
			o := fullOrderUpsert(t, "c8")
			o.Status = Some(core.OrderStatus("DONE"))
			return o
		}(), "status"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := h.svc.RecordOrder(ctx, tc.in)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want *ValidationError", err)
			}
			if ve.Field != tc.field {
				t.Errorf("field = %q, want %q", ve.Field, tc.field)
			}
		})
	}
}

func TestLedgerBookServiceRecordFill(t *testing.T) {
	h := newLedgerBookHarness(t)
	ctx := context.Background()

	if _, _, err := h.svc.RecordOrder(ctx, fullOrderUpsert(t, "ord-1")); err != nil {
		t.Fatalf("seed order: %v", err)
	}

	filled := core.OrderStatusFilled
	ibID := int64(4021)
	fillIn := FillInput{
		ExecID:        "exec-1",
		ClientOrderID: "ord-1",
		IBOrderID:     &ibID,
		AccountID:     "U111111",
		Symbol:        "aapl",
		Side:          core.OrderSideBuy,
		Qty:           mustDecSvc(t, "50"),
		Price:         mustDecSvc(t, "248.39"),
		Commission:    mustDecSvc(t, "1.00"),
		Status:        &filled,
		FilledAt:      h.now.Add(-time.Minute),
	}
	fill, created, err := h.svc.RecordFill(ctx, fillIn)
	if err != nil {
		t.Fatalf("RecordFill: %v", err)
	}
	if !created {
		t.Fatal("created = false, want true")
	}
	if fill.Symbol != "AAPL" || !fill.Qty.Equal(mustDecSvc(t, "50")) || !fill.Price.Equal(mustDecSvc(t, "248.39")) {
		t.Errorf("fill not normalized: %+v", fill)
	}
	detail, err := h.svc.AccountDetail(ctx, "U111111")
	if err != nil {
		t.Fatalf("AccountDetail: %v", err)
	}
	if len(detail.Orders) != 1 || detail.Orders[0].Status != core.OrderStatusFilled {
		t.Errorf("order status not updated from fill: %+v", detail.Orders)
	}
	if detail.Orders[0].IBOrderID == nil || *detail.Orders[0].IBOrderID != 4021 {
		t.Errorf("order ib_order_id not updated from fill: %+v", detail.Orders[0])
	}

	// Replay identical fill is idempotent.
	fillIn.FilledAt = fillIn.FilledAt.UTC()
	replay, created, err := h.svc.RecordFill(ctx, fillIn)
	if err != nil {
		t.Fatalf("replay fill: %v", err)
	}
	if created || replay.ExecID != "exec-1" {
		t.Errorf("replay = created %v fill %+v", created, replay)
	}

	// Same exec_id with different economics conflicts.
	changed := fillIn
	changed.Price = mustDecSvc(t, "248.40")
	_, _, err = h.svc.RecordFill(ctx, changed)
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "idempotency_conflict" {
		t.Fatalf("fill fingerprint conflict err = %v", err)
	}

	// Unknown parent order.
	missing := fillIn
	missing.ExecID = "exec-2"
	missing.ClientOrderID = "does-not-exist"
	_, _, err = h.svc.RecordFill(ctx, missing)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("missing order err = %v, want ErrNotFound", err)
	}

	// Fill that disagrees with its order is a conflict.
	mismatch := fillIn
	mismatch.ExecID = "exec-3"
	mismatch.Symbol = "MSFT"
	_, _, err = h.svc.RecordFill(ctx, mismatch)
	if !errors.As(err, &conflict) || conflict.Code != "fill_order_mismatch" {
		t.Errorf("fill mismatch err = %v, want fill_order_mismatch", err)
	}

	// Validation errors.
	badCases := []struct {
		name  string
		mut   func(*FillInput)
		field string
	}{
		{"missing exec_id", func(f *FillInput) { f.ExecID = "" }, "exec_id"},
		{"zero qty", func(f *FillInput) { f.Qty = decimal.Zero }, "qty"},
		{"zero price", func(f *FillInput) { f.Price = decimal.Zero }, "price"},
		{"negative commission", func(f *FillInput) { f.Commission = decimal.NewFromInt(-1) }, "commission"},
		{"future filled_at", func(f *FillInput) { f.FilledAt = h.now.Add(core.MaxFutureSkew + time.Hour) }, "filled_at"},
		{"bad status", func(f *FillInput) { s := core.OrderStatus("BOGUS"); f.Status = &s }, "status"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			in := fillIn
			in.ExecID = "bad-" + tc.name
			tc.mut(&in)
			_, _, err := h.svc.RecordFill(ctx, in)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want *ValidationError", err)
			}
			if ve.Field != tc.field {
				t.Errorf("field = %q, want %q", ve.Field, tc.field)
			}
		})
	}
}

func TestLedgerBookServiceSyncPositions(t *testing.T) {
	h := newLedgerBookHarness(t)
	ctx := context.Background()

	mp := mustDecSvc(t, "250")
	res, err := h.svc.SyncPositions(ctx, PositionSyncInput{
		AccountID: "U111111",
		Positions: []PositionSyncItem{
			{Symbol: " msft ", Qty: mustDecSvc(t, "10"), AvgCost: mustDecSvc(t, "400"), MarketPrice: &mp, UnrealizedPnL: mustDecSvc(t, "5")},
			{Symbol: "aapl", Qty: mustDecSvc(t, "50"), AvgCost: mustDecSvc(t, "248.4")},
		},
	})
	if err != nil {
		t.Fatalf("SyncPositions: %v", err)
	}
	if res.AccountID != "U111111" || res.Synced != 2 || res.Removed != 0 {
		t.Errorf("result = %+v", res)
	}
	positions, err := h.svc.store.ListPositionsByAccount(ctx, "U111111")
	if err != nil {
		t.Fatalf("list positions: %v", err)
	}
	if len(positions) != 2 || positions[0].Symbol != "AAPL" || positions[1].Symbol != "MSFT" {
		t.Errorf("positions = %+v", positions)
	}
	if positions[0].UpdatedAt != h.now {
		t.Errorf("updated_at = %v, want %v", positions[0].UpdatedAt, h.now)
	}
	if positions[0].MarketPrice != nil || positions[1].MarketPrice == nil || !positions[1].MarketPrice.Equal(mp) {
		t.Errorf("market prices = %+v", positions)
	}

	// A second sync replaces the snapshot (omitted symbols are removed).
	res, err = h.svc.SyncPositions(ctx, PositionSyncInput{
		AccountID: "U111111",
		Positions: []PositionSyncItem{
			{Symbol: "aapl", Qty: mustDecSvc(t, "40"), AvgCost: mustDecSvc(t, "248.4")},
		},
	})
	if err != nil {
		t.Fatalf("SyncPositions replace: %v", err)
	}
	if res.Synced != 1 || res.Removed != 2 {
		t.Errorf("replace result = %+v", res)
	}
	positions, _ = h.svc.store.ListPositionsByAccount(ctx, "U111111")
	if len(positions) != 1 || positions[0].Symbol != "AAPL" || !positions[0].Qty.Equal(mustDecSvc(t, "40")) {
		t.Errorf("positions after replace = %+v", positions)
	}

	// An empty snapshot clears the account.
	res, err = h.svc.SyncPositions(ctx, PositionSyncInput{AccountID: "U111111"})
	if err != nil {
		t.Fatalf("SyncPositions clear: %v", err)
	}
	if res.Synced != 0 || res.Removed != 1 {
		t.Errorf("clear result = %+v", res)
	}

	// Validation: missing account_id, duplicate symbols, negative avg_cost.
	if _, err := h.svc.SyncPositions(ctx, PositionSyncInput{}); err == nil {
		t.Error("expected error for missing account_id")
	}
	_, err = h.svc.SyncPositions(ctx, PositionSyncInput{
		AccountID: "U111111",
		Positions: []PositionSyncItem{
			{Symbol: "aapl", Qty: decimal.NewFromInt(1), AvgCost: decimal.NewFromInt(1)},
			{Symbol: "AAPL", Qty: decimal.NewFromInt(1), AvgCost: decimal.NewFromInt(1)},
		},
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "positions" {
		t.Errorf("duplicate symbol err = %v", err)
	}
	_, err = h.svc.SyncPositions(ctx, PositionSyncInput{
		AccountID: "U111111",
		Positions: []PositionSyncItem{
			{Symbol: "aapl", Qty: decimal.NewFromInt(1), AvgCost: decimal.NewFromInt(-1)},
		},
	})
	if !errors.As(err, &ve) || ve.Field != "avg_cost" {
		t.Errorf("negative avg_cost err = %v", err)
	}
}

func TestLedgerBookServiceSnapshotsSummaryAndDetail(t *testing.T) {
	h := newLedgerBookHarness(t)
	ctx := context.Background()

	// Account acct-a: two orders (one open, one filled), one fill, two
	// positions, two snapshots.
	openOrder := fullOrderUpsert(t, "a-open")
	openOrder.AccountID = Some("acct-a")
	if _, _, err := h.svc.RecordOrder(ctx, openOrder); err != nil {
		t.Fatalf("seed order a-open: %v", err)
	}
	if _, _, err := h.svc.RecordOrder(ctx, OrderUpsert{
		ClientOrderID: "a-open",
		Status:        Some(core.OrderStatusSubmitted),
	}); err != nil {
		t.Fatalf("update a-open: %v", err)
	}
	filledOrder := fullOrderUpsert(t, "a-filled")
	filledOrder.AccountID = Some("acct-a")
	if _, _, err := h.svc.RecordOrder(ctx, filledOrder); err != nil {
		t.Fatalf("seed order a-filled: %v", err)
	}
	filled := core.OrderStatusFilled
	if _, _, err := h.svc.RecordFill(ctx, FillInput{
		ExecID: "exec-a", ClientOrderID: "a-filled", AccountID: "acct-a",
		Symbol: "aapl", Side: core.OrderSideBuy, Qty: mustDecSvc(t, "50"),
		Price: mustDecSvc(t, "248.39"), FilledAt: h.now.Add(-2 * time.Minute), Status: &filled,
	}); err != nil {
		t.Fatalf("seed fill: %v", err)
	}

	// Use a clean, distinct account for the summary assertions.
	if _, err := h.svc.SyncPositions(ctx, PositionSyncInput{
		AccountID: "acct-a",
		Positions: []PositionSyncItem{
			{Symbol: "aapl", Qty: mustDecSvc(t, "50"), AvgCost: mustDecSvc(t, "248.4")},
			{Symbol: "msft", Qty: mustDecSvc(t, "10"), AvgCost: mustDecSvc(t, "400")},
		},
	}); err != nil {
		t.Fatalf("seed positions: %v", err)
	}
	snap1Time := h.now.Add(-time.Hour)
	snap1, err := h.svc.RecordSnapshot(ctx, SnapshotInput{
		AccountID: "acct-a", NetLiq: mustDecSvc(t, "100000"), BuyingPower: mustDecSvc(t, "50000"),
		RealizedPnL: mustDecSvc(t, "100"), UnrealizedPnL: mustDecSvc(t, "20"), CapturedAt: snap1Time,
	})
	if err != nil {
		t.Fatalf("snapshot 1: %v", err)
	}
	h.advance(time.Minute)
	snap2Time := h.now.Add(-10 * time.Minute)
	snap2, err := h.svc.RecordSnapshot(ctx, SnapshotInput{
		AccountID: "acct-a", NetLiq: mustDecSvc(t, "101000"), BuyingPower: mustDecSvc(t, "51000"),
		RealizedPnL: mustDecSvc(t, "150"), UnrealizedPnL: mustDecSvc(t, "25"), CapturedAt: snap2Time,
	})
	if err != nil {
		t.Fatalf("snapshot 2: %v", err)
	}
	if snap1.ID == snap2.ID || len(snap1.ID) != 26 {
		t.Errorf("snapshot ids = %q %q", snap1.ID, snap2.ID)
	}

	// Account B: only an order, no snapshot.
	orderB := fullOrderUpsert(t, "b-order")
	orderB.AccountID = Some("acct-b")
	if _, _, err := h.svc.RecordOrder(ctx, orderB); err != nil {
		t.Fatalf("seed order b: %v", err)
	}

	summary, err := h.svc.PortfolioSummary(ctx)
	if err != nil {
		t.Fatalf("PortfolioSummary: %v", err)
	}
	if len(summary.Accounts) != 2 {
		t.Fatalf("accounts = %d, want 2 (acct-a, acct-b)", len(summary.Accounts))
	}
	if summary.Accounts[0].AccountID != "acct-a" || summary.Accounts[1].AccountID != "acct-b" {
		t.Errorf("accounts not sorted: %+v", summary.Accounts)
	}
	a := summary.Accounts[0]
	if a.Status != AccountStatusOK {
		t.Errorf("acct-a status = %q, want ok", a.Status)
	}
	if a.NetLiq == nil || !a.NetLiq.Equal(mustDecSvc(t, "101000")) {
		t.Errorf("acct-a net_liq = %v, want 101000 (latest snapshot)", a.NetLiq)
	}
	if a.LastSnapshotAt == nil || !a.LastSnapshotAt.Equal(snap2Time) {
		t.Errorf("acct-a last_snapshot_at = %v, want %v", a.LastSnapshotAt, snap2Time)
	}
	if a.OpenOrders != 1 || a.Positions != 2 {
		t.Errorf("acct-a counts = open %d positions %d, want 1/2", a.OpenOrders, a.Positions)
	}
	b := summary.Accounts[1]
	if b.Status != AccountStatusNoSnapshot || b.NetLiq != nil || b.BuyingPower != nil || b.LastSnapshotAt != nil {
		t.Errorf("acct-b summary = %+v, want no_snapshot with nil money", b)
	}
	if b.OpenOrders != 1 || b.Positions != 0 {
		t.Errorf("acct-b counts = %+v", b)
	}
	// Totals include acct-a's latest snapshot plus any snapshot on U111111 (none).
	if !summary.Totals.NetLiq.Equal(mustDecSvc(t, "101000")) ||
		!summary.Totals.RealizedPnL.Equal(mustDecSvc(t, "150")) ||
		!summary.Totals.UnrealizedPnL.Equal(mustDecSvc(t, "25")) ||
		!summary.Totals.BuyingPower.Equal(mustDecSvc(t, "51000")) {
		t.Errorf("totals = %+v", summary.Totals)
	}

	// Account detail: snapshots form the ascending equity curve; lists are complete.
	detail, err := h.svc.AccountDetail(ctx, "acct-a")
	if err != nil {
		t.Fatalf("AccountDetail: %v", err)
	}
	if len(detail.Snapshots) != 2 || !detail.Snapshots[0].CapturedAt.Equal(snap1Time) || !detail.Snapshots[1].CapturedAt.Equal(snap2Time) {
		t.Errorf("snapshots = %+v", detail.Snapshots)
	}
	if len(detail.Orders) != 2 || len(detail.Fills) != 1 || len(detail.Positions) != 2 {
		t.Errorf("detail counts orders=%d fills=%d positions=%d, want 2/1/2",
			len(detail.Orders), len(detail.Fills), len(detail.Positions))
	}
	if _, err := h.svc.AccountDetail(ctx, "no-such-account"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown account err = %v, want ErrNotFound", err)
	}
}

func TestLedgerBookServiceRecordSnapshotValidation(t *testing.T) {
	h := newLedgerBookHarness(t)
	ctx := context.Background()
	_, err := h.svc.RecordSnapshot(ctx, SnapshotInput{
		AccountID: "acct-a", NetLiq: decimal.NewFromInt(1), BuyingPower: decimal.NewFromInt(1),
		CapturedAt: h.now.Add(core.MaxFutureSkew + time.Hour),
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "captured_at" {
		t.Errorf("future captured_at err = %v", err)
	}
	_, err = h.svc.RecordSnapshot(ctx, SnapshotInput{
		AccountID: "", NetLiq: decimal.NewFromInt(1), BuyingPower: decimal.NewFromInt(1), CapturedAt: h.now,
	})
	if !errors.As(err, &ve) || ve.Field != "account_id" {
		t.Errorf("missing account_id err = %v", err)
	}
}
