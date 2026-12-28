package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ledger "github.com/marcuspeh/trade_recorder/sdk/go"
)

type recordedRequest struct {
	Method   string
	Path     string
	Header   http.Header
	Body     []byte
	BodyJSON map[string]any
}

type response struct {
	status int
	body   string
}

type testServer struct {
	server *httptest.Server
	mu     sync.Mutex

	requests  []recordedRequest
	responses []response
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	ts := &testServer{}
	ts.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &parsed)
		}
		ts.mu.Lock()
		ts.requests = append(ts.requests, recordedRequest{
			Method:   r.Method,
			Path:     r.URL.EscapedPath(),
			Header:   r.Header.Clone(),
			Body:     raw,
			BodyJSON: parsed,
		})
		resp := response{status: http.StatusOK, body: "{}"}
		if len(ts.responses) > 0 {
			resp = ts.responses[0]
			ts.responses = ts.responses[1:]
		}
		ts.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.status)
		_, _ = io.WriteString(w, resp.body)
	}))
	t.Cleanup(ts.server.Close)
	return ts
}

func (ts *testServer) addResponse(status int, body string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.responses = append(ts.responses, response{status: status, body: body})
}

func (ts *testServer) requestList() []recordedRequest {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return append([]recordedRequest(nil), ts.requests...)
}

func newClient(t *testing.T, ts *testServer) *ledger.Client {
	t.Helper()
	client, err := ledger.NewClient(ledger.Config{BaseURL: ts.server.URL + "/", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client
}

func TestRecordOrder(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusCreated, `{
		"client_order_id": "stratA-20261222-001",
		"account_id": "U111111",
		"strategy_id": "strat_a",
		"ib_order_id": null,
		"symbol": "AAPL",
		"side": "BUY",
		"order_type": "LIMIT",
		"qty": 50,
		"limit_price": 248.4,
		"tif": "DAY",
		"status": "PENDING",
		"error_msg": null,
		"created_at": "2026-12-22T14:30:00Z",
		"updated_at": "2026-12-22T14:30:00Z"
	}`)
	client := newClient(t, ts)
	limit := 248.4
	order, err := client.RecordOrder(context.Background(), ledger.OrderRequest{
		ClientOrderID: "stratA-20261222-001",
		AccountID:     "U111111",
		StrategyID:    "strat_a",
		Symbol:        "AAPL",
		Side:          "BUY",
		OrderType:     "LIMIT",
		Qty:           50,
		LimitPrice:    &limit,
		TIF:           "DAY",
	})
	if err != nil {
		t.Fatalf("RecordOrder: %v", err)
	}
	if order.Status != "PENDING" || order.Qty != 50 || order.LimitPrice == nil || *order.LimitPrice != 248.4 {
		t.Fatalf("unexpected order: %+v", order)
	}
	if order.CreatedAt != time.Date(2026, 12, 22, 14, 30, 0, 0, time.UTC) {
		t.Fatalf("created_at = %v", order.CreatedAt)
	}

	reqs := ts.requestList()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(reqs))
	}
	req := reqs[0]
	if req.Method != http.MethodPost || req.Path != "/ledger/orders" {
		t.Fatalf("request = %s %s", req.Method, req.Path)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := req.Header.Get("Accept"); got != "application/json" {
		t.Fatalf("Accept = %q", got)
	}
	if req.BodyJSON["client_order_id"] != "stratA-20261222-001" || req.BodyJSON["limit_price"] != 248.4 {
		t.Fatalf("body = %s", string(req.Body))
	}
	if _, ok := req.BodyJSON["status"]; ok {
		t.Fatalf("omitted status was serialized: %s", string(req.Body))
	}
}

func TestRecordFill(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusCreated, `{
		"exec_id": "0001e2b3.65a1b2c3.01.01",
		"client_order_id": "stratA-20261222-001",
		"account_id": "U111111",
		"symbol": "AAPL",
		"side": "BUY",
		"qty": 50,
		"price": 248.39,
		"commission": 1,
		"filled_at": "2026-12-22T14:31:02Z"
	}`)
	client := newClient(t, ts)
	ibID := int64(4021)
	fill, err := client.RecordFill(context.Background(), ledger.FillRequest{
		ExecID:        "0001e2b3.65a1b2c3.01.01",
		ClientOrderID: "stratA-20261222-001",
		IBOrderID:     &ibID,
		AccountID:     "U111111",
		Symbol:        "AAPL",
		Side:          "BUY",
		Qty:           50,
		Price:         248.39,
		Commission:    1.00,
		Status:        "FILLED",
		FilledAt:      time.Date(2026, 12, 22, 14, 31, 2, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("RecordFill: %v", err)
	}
	if fill.ExecID != "0001e2b3.65a1b2c3.01.01" || fill.Price != 248.39 || fill.Commission != 1 {
		t.Fatalf("unexpected fill: %+v", fill)
	}
	if fill.FilledAt != time.Date(2026, 12, 22, 14, 31, 2, 0, time.UTC) {
		t.Fatalf("filled_at = %v", fill.FilledAt)
	}

	req := ts.requestList()[0]
	if req.Method != http.MethodPost || req.Path != "/ledger/fills" {
		t.Fatalf("request = %s %s", req.Method, req.Path)
	}
	want := map[string]any{
		"exec_id":         "0001e2b3.65a1b2c3.01.01",
		"client_order_id": "stratA-20261222-001",
		"ib_order_id":     float64(4021),
		"account_id":      "U111111",
		"symbol":          "AAPL",
		"side":            "BUY",
		"qty":             float64(50),
		"price":           248.39,
		"commission":      float64(1),
		"status":          "FILLED",
		"filled_at":       "2026-12-22T14:31:02Z",
	}
	for k, v := range want {
		if req.BodyJSON[k] != v {
			t.Errorf("body[%q] = %v, want %v; body=%s", k, req.BodyJSON[k], v, string(req.Body))
		}
	}
}

func TestSyncPositions(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusOK, `{"account_id":"U111111","synced":2,"removed":1}`)
	client := newClient(t, ts)
	mp := 250.0
	result, err := client.SyncPositions(context.Background(), "U111111", []ledger.PositionInput{
		{Symbol: "AAPL", Qty: 50, AvgCost: 248.4, MarketPrice: &mp, UnrealizedPnL: 80},
		{Symbol: "MSFT", Qty: 10, AvgCost: 400},
	})
	if err != nil {
		t.Fatalf("SyncPositions: %v", err)
	}
	if result.AccountID != "U111111" || result.Synced != 2 || result.Removed != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}

	req := ts.requestList()[0]
	if req.Method != http.MethodPost || req.Path != "/ledger/positions/sync" {
		t.Fatalf("request = %s %s", req.Method, req.Path)
	}
	if req.BodyJSON["account_id"] != "U111111" {
		t.Fatalf("body = %s", string(req.Body))
	}
	positions, ok := req.BodyJSON["positions"].([]any)
	if !ok || len(positions) != 2 {
		t.Fatalf("positions = %#v", req.BodyJSON["positions"])
	}
	first := positions[0].(map[string]any)
	if first["symbol"] != "AAPL" || first["market_price"] != 250.0 || first["unrealized_pnl"] != 80.0 {
		t.Fatalf("first position = %v", first)
	}
	second := positions[1].(map[string]any)
	if _, ok := second["market_price"]; ok {
		t.Fatalf("nil market_price serialized: %v", second)
	}
}

func TestRecordSnapshot(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusCreated, `{
		"id":"01J0000000000000000000000",
		"account_id":"U111111",
		"net_liq":100000,
		"buying_power":50000,
		"realized_pnl":100,
		"unrealized_pnl":25,
		"captured_at":"2026-12-22T21:00:00Z"
	}`)
	client := newClient(t, ts)
	captured := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	snap, err := client.RecordSnapshot(context.Background(), ledger.SnapshotRequest{
		AccountID:     "U111111",
		NetLiq:        100000,
		BuyingPower:   50000,
		RealizedPnL:   100,
		UnrealizedPnL: 25,
		CapturedAt:    captured,
	})
	if err != nil {
		t.Fatalf("RecordSnapshot: %v", err)
	}
	if snap.ID != "01J0000000000000000000000" || snap.NetLiq != 100000 || snap.CapturedAt != captured {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	req := ts.requestList()[0]
	if req.Method != http.MethodPost || req.Path != "/ledger/snapshots" {
		t.Fatalf("request = %s %s", req.Method, req.Path)
	}
	if req.BodyJSON["net_liq"] != 100000.0 || req.BodyJSON["captured_at"] != "2026-12-22T21:00:00Z" {
		t.Fatalf("body = %s", string(req.Body))
	}
	if _, ok := req.BodyJSON["id"]; ok {
		t.Fatalf("id serialized in snapshot request: %s", string(req.Body))
	}
}

func TestReadEndpoints(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusOK, `{"status":"ready"}`)
	ts.addResponse(http.StatusOK, `{
		"accounts":[
			{"account_id":"U111111","net_liq":101000,"buying_power":51000,"realized_pnl":150,"unrealized_pnl":25,
			 "last_snapshot_at":"2026-12-22T19:45:00Z","open_orders":1,"positions":2,"status":"ok"},
			{"account_id":"U222222","net_liq":null,"buying_power":null,"realized_pnl":null,"unrealized_pnl":null,
			 "last_snapshot_at":null,"open_orders":0,"positions":0,"status":"no_snapshot"}
		],
		"totals":{"net_liq":101000,"buying_power":51000,"realized_pnl":150,"unrealized_pnl":25}
	}`)
	ts.addResponse(http.StatusOK, `{
		"account_id":"U 111",
		"snapshots":[{"id":"s1","account_id":"U 111","net_liq":100,"buying_power":50,"realized_pnl":1,"unrealized_pnl":2,"captured_at":"2026-12-22T19:00:00Z"}],
		"orders":[],
		"fills":[{"exec_id":"e1","client_order_id":"c1","account_id":"U 111","symbol":"AAPL","side":"BUY","qty":1,"price":2,"commission":0,"filled_at":"2026-12-22T19:00:00Z"}],
		"positions":[],
		"metrics":{"start_at":"2026-12-22T19:00:00Z","end_at":"2026-12-22T19:00:00Z","start_equity":100,"end_equity":100,
			"total_return":null,"max_drawdown":null,"snapshot_count":1,"trading_days":1,"order_count":0,"fill_count":1,
			"commission_total":0,"notional_traded":2}
	}`)
	client := newClient(t, ts)
	ctx := context.Background()

	health, err := client.Health(ctx)
	if err != nil || health.Status != "ready" {
		t.Fatalf("Health = %+v, %v", health, err)
	}
	summary, err := client.PortfolioSummary(ctx)
	if err != nil {
		t.Fatalf("PortfolioSummary: %v", err)
	}
	if len(summary.Accounts) != 2 || summary.Accounts[0].Status != "ok" || summary.Accounts[0].NetLiq == nil || *summary.Accounts[0].NetLiq != 101000 {
		t.Fatalf("accounts = %+v", summary.Accounts)
	}
	if summary.Accounts[1].NetLiq != nil || summary.Accounts[1].LastSnapshotAt != nil || summary.Accounts[1].Status != "no_snapshot" {
		t.Fatalf("second account = %+v", summary.Accounts[1])
	}
	if summary.Totals.NetLiq != 101000 || summary.Totals.RealizedPnL != 150 {
		t.Fatalf("totals = %+v", summary.Totals)
	}
	detail, err := client.AccountDetail(ctx, "U 111")
	if err != nil {
		t.Fatalf("AccountDetail: %v", err)
	}
	if detail.AccountID != "U 111" || len(detail.Snapshots) != 1 || len(detail.Fills) != 1 || detail.Fills[0].ExecID != "e1" {
		t.Fatalf("detail = %+v", detail)
	}
	if detail.Metrics.SnapshotCount != 1 || detail.Metrics.TradingDays != 1 || detail.Metrics.FillCount != 1 || detail.Metrics.NotionalTraded != 2 {
		t.Fatalf("metrics = %+v", detail.Metrics)
	}
	if detail.Metrics.TotalReturn != nil {
		t.Fatalf("total_return = %v, want nil", *detail.Metrics.TotalReturn)
	}

	reqs := ts.requestList()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	if reqs[0].Method != http.MethodGet || reqs[0].Path != "/health" {
		t.Errorf("health request = %s %s", reqs[0].Method, reqs[0].Path)
	}
	if reqs[1].Method != http.MethodGet || reqs[1].Path != "/ledger/portfolio/summary" {
		t.Errorf("summary request = %s %s", reqs[1].Method, reqs[1].Path)
	}
	if reqs[2].Method != http.MethodGet || reqs[2].Path != "/ledger/accounts/U%20111/detail" {
		t.Errorf("detail request = %s %s", reqs[2].Method, reqs[2].Path)
	}
}

func TestAPIError(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusConflict, `{"error":"order_conflict","message":"client_order_id already exists with a different qty"}`)
	client := newClient(t, ts)
	_, err := client.RecordOrder(context.Background(), ledger.OrderRequest{ClientOrderID: "c1"})
	var apiErr *ledger.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *APIError", err)
	}
	if apiErr.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", apiErr.StatusCode)
	}
	if !strings.Contains(apiErr.Body, "order_conflict") {
		t.Fatalf("body = %q", apiErr.Body)
	}
}

func TestDecodeError(t *testing.T) {
	ts := newTestServer(t)
	ts.addResponse(http.StatusOK, "not-json")
	client := newClient(t, ts)
	if _, err := client.Health(context.Background()); err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("err = %v, want decode error", err)
	}
}

func TestNewClientValidationAndEnv(t *testing.T) {
	if _, err := ledger.NewClient(ledger.Config{}); err == nil {
		t.Fatal("expected error for empty base URL")
	}
	ts := newTestServer(t)
	ts.addResponse(http.StatusOK, `{"status":"ready"}`)
	t.Setenv("LEDGER_URL", ts.server.URL+"/")
	t.Setenv("LEDGER_TIMEOUT", "2.5")
	client, err := ledger.NewClientFromEnv()
	if err != nil {
		t.Fatalf("NewClientFromEnv: %v", err)
	}
	if health, err := client.Health(context.Background()); err != nil || health.Status != "ready" {
		t.Fatalf("Health = %+v, %v", health, err)
	}

	t.Setenv("LEDGER_URL", "")
	if _, err := ledger.NewClientFromEnv(); err == nil {
		t.Fatal("expected error for empty LEDGER_URL")
	}
	t.Setenv("LEDGER_URL", ts.server.URL)
	t.Setenv("LEDGER_TIMEOUT", "not-a-duration")
	if _, err := ledger.NewClientFromEnv(); err == nil {
		t.Fatal("expected error for invalid LEDGER_TIMEOUT")
	}
}

func TestAccountIDValidation(t *testing.T) {
	ts := newTestServer(t)
	client := newClient(t, ts)
	if _, err := client.AccountDetail(context.Background(), "  "); err == nil {
		t.Fatal("AccountDetail: expected error for empty account_id")
	}
	if _, err := client.SyncPositions(context.Background(), "", nil); err == nil {
		t.Fatal("SyncPositions: expected error for empty account_id")
	}
	if reqs := ts.requestList(); len(reqs) != 0 {
		t.Fatalf("requests = %d, want 0", len(reqs))
	}
}
