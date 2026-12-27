package tests

import (
	"net/http"
	"testing"
)

// TestIntegrationLedgerBook exercises the account ledger API against real
// MySQL through the production SQLLedgerBookStore and repositories. It skips
// cleanly when the test database is not reachable.
func TestIntegrationLedgerBook(t *testing.T) {
	env := newMySQLEnv(t)

	// Order create + replay + update.
	rec := env.do(http.MethodPost, "/ledger/orders", ledgerOrderBody("stratA-20261222-001"))
	assertStatus(t, rec, http.StatusCreated)
	o := decodeObject(t, rec)
	assertString(t, o, "status", "PENDING")
	assertString(t, o, "symbol", "AAPL")

	rec = env.do(http.MethodPost, "/ledger/orders", ledgerOrderBody("stratA-20261222-001"))
	assertStatus(t, rec, http.StatusOK)

	rec = env.do(http.MethodPost, "/ledger/orders", map[string]any{
		"client_order_id": "stratA-20261222-001",
		"status":          "SUBMITTED",
		"ib_order_id":     4021,
	})
	assertStatus(t, rec, http.StatusOK)
	o = decodeObject(t, rec)
	assertString(t, o, "status", "SUBMITTED")
	assertNum(t, o, "ib_order_id", "4021")

	conflictBody := ledgerOrderBody("stratA-20261222-001")
	conflictBody["qty"] = 51
	rec = env.do(http.MethodPost, "/ledger/orders", conflictBody)
	requireErrorEnvelope(t, rec, http.StatusConflict, "order_conflict")

	// Fill create + replay + order state update.
	rec = env.do(http.MethodPost, "/ledger/fills", ledgerFillBody("exec-1", "stratA-20261222-001"))
	assertStatus(t, rec, http.StatusCreated)
	f := decodeObject(t, rec)
	assertNum(t, f, "qty", "50")
	assertNum(t, f, "price", "248.39")
	assertNum(t, f, "commission", "1")

	rec = env.do(http.MethodPost, "/ledger/fills", ledgerFillBody("exec-1", "stratA-20261222-001"))
	assertStatus(t, rec, http.StatusOK)

	changed := ledgerFillBody("exec-1", "stratA-20261222-001")
	changed["price"] = 248.41
	rec = env.do(http.MethodPost, "/ledger/fills", changed)
	requireErrorEnvelope(t, rec, http.StatusConflict, "idempotency_conflict")

	rec = env.do(http.MethodPost, "/ledger/fills", ledgerFillBody("exec-2", "missing-order"))
	requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")

	mismatch := ledgerFillBody("exec-3", "stratA-20261222-001")
	mismatch["side"] = "SELL"
	rec = env.do(http.MethodPost, "/ledger/fills", mismatch)
	requireErrorEnvelope(t, rec, http.StatusConflict, "fill_order_mismatch")

	// Order must now be FILLED with the ib_order_id from the fill.
	rec = env.do(http.MethodGet, "/ledger/accounts/U111111/detail", nil)
	assertStatus(t, rec, http.StatusOK)
	detail := decodeObject(t, rec)
	orders := asSlice(t, detail["orders"], "orders")
	if len(orders) != 1 {
		t.Fatalf("orders len = %d, want 1", len(orders))
	}
	o = asMap(t, orders[0], "orders[0]")
	assertString(t, o, "status", "FILLED")
	assertNum(t, o, "ib_order_id", "4021")
	if fills := asSlice(t, detail["fills"], "fills"); len(fills) != 1 {
		t.Fatalf("fills len = %d, want 1", len(fills))
	}

	// Positions sync replaces the snapshot.
	rec = env.do(http.MethodPost, "/ledger/positions/sync", map[string]any{
		"account_id": "U111111",
		"positions": []map[string]any{
			{"symbol": "aapl", "qty": 50, "avg_cost": 248.4, "market_price": 250.0, "unrealized_pnl": 80.0},
			{"symbol": "msft", "qty": 10, "avg_cost": 400.0},
		},
	})
	assertStatus(t, rec, http.StatusOK)
	sync := decodeObject(t, rec)
	assertNum(t, sync, "synced", "2")
	assertNum(t, sync, "removed", "0")

	rec = env.do(http.MethodPost, "/ledger/positions/sync", map[string]any{
		"account_id": "U111111",
		"positions": []map[string]any{
			{"symbol": "aapl", "qty": 40, "avg_cost": 248.4},
		},
	})
	assertStatus(t, rec, http.StatusOK)
	sync = decodeObject(t, rec)
	assertNum(t, sync, "synced", "1")
	assertNum(t, sync, "removed", "2")

	// Snapshots: latest wins in the summary, ascending in the detail curve.
	rec = env.do(http.MethodPost, "/ledger/snapshots", map[string]any{
		"account_id": "U111111", "net_liq": 100000, "buying_power": 50000,
		"realized_pnl": 100, "unrealized_pnl": 20, "captured_at": "2026-12-20T18:30:00Z",
	})
	assertStatus(t, rec, http.StatusCreated)
	rec = env.do(http.MethodPost, "/ledger/snapshots", map[string]any{
		"account_id": "U111111", "net_liq": 101000, "buying_power": 51000,
		"realized_pnl": 150, "unrealized_pnl": 25, "captured_at": "2026-12-20T19:30:00Z",
	})
	assertStatus(t, rec, http.StatusCreated)

	rec = env.do(http.MethodGet, "/ledger/portfolio/summary", nil)
	assertStatus(t, rec, http.StatusOK)
	summary := decodeObject(t, rec)
	accounts := asSlice(t, summary["accounts"], "accounts")
	if len(accounts) != 1 {
		t.Fatalf("accounts len = %d, want 1", len(accounts))
	}
	a := asMap(t, accounts[0], "accounts[0]")
	assertString(t, a, "account_id", "U111111")
	assertString(t, a, "status", "ok")
	assertNum(t, a, "net_liq", "101000")
	assertString(t, a, "last_snapshot_at", "2026-12-20T19:30:00Z")
	assertNum(t, a, "open_orders", "0")
	assertNum(t, a, "positions", "1")
	totals := asMap(t, summary["totals"], "totals")
	assertNum(t, totals, "net_liq", "101000")
	assertNum(t, totals, "realized_pnl", "150")

	rec = env.do(http.MethodGet, "/ledger/accounts/U111111/detail", nil)
	assertStatus(t, rec, http.StatusOK)
	detail = decodeObject(t, rec)
	snaps := asSlice(t, detail["snapshots"], "snapshots")
	if len(snaps) != 2 {
		t.Fatalf("snapshots len = %d, want 2", len(snaps))
	}
	assertString(t, asMap(t, snaps[0], "snapshots[0]"), "captured_at", "2026-12-20T18:30:00Z")
	assertString(t, asMap(t, snaps[1], "snapshots[1]"), "captured_at", "2026-12-20T19:30:00Z")
	positions := asSlice(t, detail["positions"], "positions")
	if len(positions) != 1 {
		t.Fatalf("positions len = %d, want 1", len(positions))
	}
	assertNum(t, asMap(t, positions[0], "positions[0]"), "qty", "40")

	rec = env.do(http.MethodGet, "/ledger/accounts/U999999/detail", nil)
	requireErrorEnvelope(t, rec, http.StatusNotFound, "not_found")
}
