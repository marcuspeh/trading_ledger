package tests

import (
	"net/http"
	"testing"
)

func ledgerOrderBody(id string) map[string]any {
	return map[string]any{
		"client_order_id": id,
		"account_id":      "U111111",
		"strategy_id":     "strat_a",
		"symbol":          "aapl",
		"side":            "BUY",
		"order_type":      "LIMIT",
		"qty":             50,
		"limit_price":     248.4,
		"tif":             "DAY",
	}
}

func ledgerFillBody(execID, orderID string) map[string]any {
	return map[string]any{
		"exec_id":         execID,
		"client_order_id": orderID,
		"ib_order_id":     4021,
		"account_id":      "U111111",
		"symbol":          "aapl",
		"side":            "BUY",
		"qty":             50,
		"price":           248.39,
		"commission":      1.0,
		"status":          "FILLED",
		"filled_at":       "2026-12-20T19:00:00Z",
	}
}

func TestLedgerBookAPIFlow(t *testing.T) {
	env := newTestEnv(t)

	// --- orders ---
	rec := env.do(http.MethodPost, "/ledger/orders", ledgerOrderBody("stratA-20261222-001"))
	assertStatus(t, rec, http.StatusCreated)
	order := decodeObject(t, rec)
	assertString(t, order, "client_order_id", "stratA-20261222-001")
	assertString(t, order, "account_id", "U111111")
	assertString(t, order, "strategy_id", "strat_a")
	assertString(t, order, "symbol", "AAPL")
	assertString(t, order, "side", "BUY")
	assertString(t, order, "order_type", "LIMIT")
	assertString(t, order, "tif", "DAY")
	assertString(t, order, "status", "PENDING")
	assertNum(t, order, "qty", "50")
	assertNum(t, order, "limit_price", "248.4")
	assertNull(t, order, "ib_order_id")
	assertNull(t, order, "error_msg")
	createdAt := assertNotNilString(t, order, "created_at")
	_ = createdAt

	// Identical replay: 200 and unchanged row.
	rec = env.do(http.MethodPost, "/ledger/orders", ledgerOrderBody("stratA-20261222-001"))
	assertStatus(t, rec, http.StatusOK)
	replay := decodeObject(t, rec)
	assertString(t, replay, "status", "PENDING")
	if replay["created_at"] != createdAt {
		t.Errorf("replay changed created_at: %v != %s", replay["created_at"], createdAt)
	}

	// State update (status + ib_order_id) with omitted fields preserved.
	rec = env.do(http.MethodPost, "/ledger/orders", map[string]any{
		"client_order_id": "stratA-20261222-001",
		"status":          "submitted",
		"ib_order_id":     4021,
	})
	assertStatus(t, rec, http.StatusOK)
	updated := decodeObject(t, rec)
	assertString(t, updated, "status", "SUBMITTED")
	assertNum(t, updated, "ib_order_id", "4021")
	assertString(t, updated, "symbol", "AAPL")
	assertString(t, updated, "account_id", "U111111")

	// Immutable field change conflicts.
	conflictBody := ledgerOrderBody("stratA-20261222-001")
	conflictBody["qty"] = 51
	rec = env.do(http.MethodPost, "/ledger/orders", conflictBody)
	envl := requireErrorEnvelope(t, rec, http.StatusConflict, "order_conflict")
	details := requireDetails(t, envl)
	assertString(t, details, "field", "qty")

	// Validation and decode errors.
	missingAccount := ledgerOrderBody("ord-no-account")
	delete(missingAccount, "account_id")
	rec = env.do(http.MethodPost, "/ledger/orders", missingAccount)
	requireValidationError(t, rec, "account_id")

	unknownField := ledgerOrderBody("ord-unknown")
	unknownField["bogus"] = 1
	rec = env.do(http.MethodPost, "/ledger/orders", unknownField)
	requireValidationError(t, rec, "bogus")

	rec = env.do(http.MethodPost, "/ledger/orders", `{"client_order_id":`)
	requireValidationError(t, rec, "body")

	// --- fills ---
	rec = env.do(http.MethodPost, "/ledger/fills", ledgerFillBody("exec-1", "stratA-20261222-001"))
	assertStatus(t, rec, http.StatusCreated)
	fill := decodeObject(t, rec)
	assertString(t, fill, "exec_id", "exec-1")
	assertString(t, fill, "client_order_id", "stratA-20261222-001")
	assertString(t, fill, "account_id", "U111111")
	assertString(t, fill, "symbol", "AAPL")
	assertString(t, fill, "side", "BUY")
	assertNum(t, fill, "qty", "50")
	assertNum(t, fill, "price", "248.39")
	assertNum(t, fill, "commission", "1")
	assertString(t, fill, "filled_at", "2026-12-20T19:00:00Z")

	// Replay: 200, same fill.
	rec = env.do(http.MethodPost, "/ledger/fills", ledgerFillBody("exec-1", "stratA-20261222-001"))
	assertStatus(t, rec, http.StatusOK)

	// Same exec_id, different price: 409.
	changed := ledgerFillBody("exec-1", "stratA-20261222-001")
	changed["price"] = 248.40 + 0.01
	rec = env.do(http.MethodPost, "/ledger/fills", changed)
	envl = requireErrorEnvelope(t, rec, http.StatusConflict, "idempotency_conflict")
	requireDetails(t, envl)

	// Fill for an unknown order: 404.
	rec = env.do(http.MethodPost, "/ledger/fills", ledgerFillBody("exec-2", "no-such-order"))
	requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")

	// Fill that disagrees with the order's side: 409.
	mismatch := ledgerFillBody("exec-3", "stratA-20261222-001")
	mismatch["side"] = "SELL"
	rec = env.do(http.MethodPost, "/ledger/fills", mismatch)
	envl = requireErrorEnvelope(t, rec, http.StatusConflict, "fill_order_mismatch")
	requireDetails(t, envl)

	// Fill validation.
	badFill := ledgerFillBody("exec-4", "stratA-20261222-001")
	badFill["qty"] = 0
	rec = env.do(http.MethodPost, "/ledger/fills", badFill)
	requireValidationError(t, rec, "qty")

	// A second open order so the summary reports open_orders.
	rec = env.do(http.MethodPost, "/ledger/orders", ledgerOrderBody("stratA-20261222-002"))
	assertStatus(t, rec, http.StatusCreated)

	// --- positions sync ---
	rec = env.do(http.MethodPost, "/ledger/positions/sync", map[string]any{
		"account_id": "U111111",
		"positions": []map[string]any{
			{"symbol": "aapl", "qty": 50, "avg_cost": 248.4, "market_price": 250.0, "unrealized_pnl": 80.0},
		},
	})
	assertStatus(t, rec, http.StatusOK)
	sync := decodeObject(t, rec)
	assertString(t, sync, "account_id", "U111111")
	assertNum(t, sync, "synced", "1")
	assertNum(t, sync, "removed", "0")

	rec = env.do(http.MethodPost, "/ledger/positions/sync", map[string]any{
		"account_id": "U111111",
		"positions": []map[string]any{
			{"symbol": "aapl", "qty": 50, "avg_cost": 248.4, "market_price": 250.0, "unrealized_pnl": 80.0},
			{"symbol": "msft", "qty": 10, "avg_cost": 400.0},
		},
	})
	assertStatus(t, rec, http.StatusOK)
	sync = decodeObject(t, rec)
	assertNum(t, sync, "synced", "2")
	assertNum(t, sync, "removed", "1")

	rec = env.do(http.MethodPost, "/ledger/positions/sync", `{"account_id":"U111111","positions":"nope"}`)
	requireValidationError(t, rec, "positions")

	rec = env.do(http.MethodPost, "/ledger/positions/sync", map[string]any{
		"account_id": "U111111",
		"positions": []map[string]any{
			{"symbol": "aapl", "qty": 1, "avg_cost": 1},
			{"symbol": "AAPL", "qty": 1, "avg_cost": 1},
		},
	})
	requireValidationError(t, rec, "positions")

	rec = env.do(http.MethodPost, "/ledger/positions/sync", map[string]any{
		"account_id": "U111111",
		"positions":  []map[string]any{{"symbol": "aapl", "qty": 1, "avg_cost": -1}},
	})
	requireValidationError(t, rec, "avg_cost")

	// --- snapshots ---
	rec = env.do(http.MethodPost, "/ledger/snapshots", map[string]any{
		"account_id": "U111111", "net_liq": 100000, "buying_power": 50000,
		"realized_pnl": 100, "unrealized_pnl": 20, "captured_at": "2026-12-20T19:30:00Z",
	})
	assertStatus(t, rec, http.StatusCreated)
	snap1 := decodeObject(t, rec)
	assertNotNilString(t, snap1, "id")
	assertString(t, snap1, "account_id", "U111111")
	assertNum(t, snap1, "net_liq", "100000")
	assertNum(t, snap1, "buying_power", "50000")
	assertNum(t, snap1, "realized_pnl", "100")
	assertNum(t, snap1, "unrealized_pnl", "20")
	assertString(t, snap1, "captured_at", "2026-12-20T19:30:00Z")

	rec = env.do(http.MethodPost, "/ledger/snapshots", map[string]any{
		"account_id": "U111111", "net_liq": 101000, "buying_power": 51000,
		"realized_pnl": 150, "unrealized_pnl": 25, "captured_at": "2026-12-20T19:45:00Z",
	})
	assertStatus(t, rec, http.StatusCreated)

	rec = env.do(http.MethodPost, "/ledger/snapshots", map[string]any{
		"account_id": "U111111", "net_liq": 1, "buying_power": 1,
		"captured_at": "2026-12-25T00:00:00Z",
	})
	requireValidationError(t, rec, "captured_at")

	// Account with only an order (no snapshot) appears with null money.
	otherOrder := ledgerOrderBody("other-1")
	otherOrder["account_id"] = "U222222"
	rec = env.do(http.MethodPost, "/ledger/orders", otherOrder)
	assertStatus(t, rec, http.StatusCreated)

	// --- portfolio summary ---
	rec = env.do(http.MethodGet, "/ledger/portfolio/summary", nil)
	assertStatus(t, rec, http.StatusOK)
	summary := decodeObject(t, rec)
	accounts := asSlice(t, summary["accounts"], "accounts")
	if len(accounts) != 2 {
		t.Fatalf("accounts len = %d, want 2", len(accounts))
	}
	first := asMap(t, accounts[0], "accounts[0]")
	assertString(t, first, "account_id", "U111111")
	assertString(t, first, "status", "ok")
	assertNum(t, first, "net_liq", "101000")
	assertNum(t, first, "buying_power", "51000")
	assertNum(t, first, "realized_pnl", "150")
	assertNum(t, first, "unrealized_pnl", "25")
	assertString(t, first, "last_snapshot_at", "2026-12-20T19:45:00Z")
	assertNum(t, first, "open_orders", "1")
	assertNum(t, first, "positions", "2")

	second := asMap(t, accounts[1], "accounts[1]")
	assertString(t, second, "account_id", "U222222")
	assertString(t, second, "status", "no_snapshot")
	assertNull(t, second, "net_liq")
	assertNull(t, second, "buying_power")
	assertNull(t, second, "realized_pnl")
	assertNull(t, second, "unrealized_pnl")
	assertNull(t, second, "last_snapshot_at")
	assertNum(t, second, "open_orders", "1")
	assertNum(t, second, "positions", "0")

	totals := asMap(t, summary["totals"], "totals")
	assertNum(t, totals, "net_liq", "101000")
	assertNum(t, totals, "buying_power", "51000")
	assertNum(t, totals, "realized_pnl", "150")
	assertNum(t, totals, "unrealized_pnl", "25")

	// --- account detail ---
	rec = env.do(http.MethodGet, "/ledger/accounts/U111111/detail", nil)
	assertStatus(t, rec, http.StatusOK)
	detail := decodeObject(t, rec)
	assertString(t, detail, "account_id", "U111111")
	snaps := asSlice(t, detail["snapshots"], "snapshots")
	if len(snaps) != 2 {
		t.Fatalf("snapshots len = %d, want 2", len(snaps))
	}
	assertString(t, asMap(t, snaps[0], "snapshots[0]"), "captured_at", "2026-12-20T19:30:00Z")
	assertString(t, asMap(t, snaps[1], "snapshots[1]"), "captured_at", "2026-12-20T19:45:00Z")

	orders := asSlice(t, detail["orders"], "orders")
	if len(orders) != 2 {
		t.Fatalf("orders len = %d, want 2", len(orders))
	}
	fillStatus := map[string]string{}
	for _, raw := range orders {
		o := asMap(t, raw, "order")
		fillStatus[assertStringField(t, o, "client_order_id")] = assertStringField(t, o, "status")
	}
	if fillStatus["stratA-20261222-001"] != "FILLED" || fillStatus["stratA-20261222-002"] != "PENDING" {
		t.Errorf("order statuses = %v", fillStatus)
	}

	fills := asSlice(t, detail["fills"], "fills")
	if len(fills) != 1 {
		t.Fatalf("fills len = %d, want 1", len(fills))
	}
	assertString(t, asMap(t, fills[0], "fills[0]"), "exec_id", "exec-1")

	positions := asSlice(t, detail["positions"], "positions")
	if len(positions) != 2 {
		t.Fatalf("positions len = %d, want 2", len(positions))
	}
	pos0 := asMap(t, positions[0], "positions[0]")
	assertString(t, pos0, "symbol", "AAPL")
	assertNum(t, pos0, "qty", "50")
	assertNum(t, pos0, "avg_cost", "248.4")
	assertNum(t, pos0, "market_price", "250")
	assertNum(t, pos0, "unrealized_pnl", "80")
	pos1 := asMap(t, positions[1], "positions[1]")
	assertString(t, pos1, "symbol", "MSFT")
	assertNull(t, pos1, "market_price")

	// Derived tearsheet metrics: both snapshots are the same NY day, so the
	// daily series collapses to the last snapshot of the day and daily-return
	// metrics are null while counts/totals are computed.
	metrics := asMap(t, detail["metrics"], "metrics")
	assertString(t, metrics, "start_at", "2026-12-20T19:45:00Z")
	assertString(t, metrics, "end_at", "2026-12-20T19:45:00Z")
	assertNum(t, metrics, "start_equity", "101000")
	assertNum(t, metrics, "end_equity", "101000")
	assertNull(t, metrics, "total_return")
	assertNull(t, metrics, "max_drawdown")
	assertNull(t, metrics, "max_drawdown_peak_at")
	assertNull(t, metrics, "max_drawdown_trough_at")
	assertNull(t, metrics, "volatility_annualized")
	assertNull(t, metrics, "sharpe")
	assertNull(t, metrics, "sortino")
	assertNull(t, metrics, "cagr")
	assertNull(t, metrics, "best_day")
	assertNull(t, metrics, "worst_day")
	assertNum(t, metrics, "snapshot_count", "2")
	assertNum(t, metrics, "trading_days", "1")
	assertNum(t, metrics, "order_count", "2")
	assertNum(t, metrics, "fill_count", "1")
	assertNum(t, metrics, "commission_total", "1")
	assertNum(t, metrics, "notional_traded", "12419.5")

	rec = env.do(http.MethodGet, "/ledger/accounts/U999999/detail", nil)
	requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")
}
