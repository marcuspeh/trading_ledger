package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	"github.com/marcuspeh/trade_recorder/backend/app/services"
)

// Ledger & Control Plane API handlers (architecture spec §4.2, core ledger
// scope): order recording, fill appends, position sync, (211) snapshots and
// the portfolio/account reads. Paths follow the spec exactly (/ledger/...).

// --- request parsing helpers ---

func requiredString(m bodyMap, field string) (string, error) {
	raw, err := requireField(m, field)
	if err != nil {
		return "", err
	}
	return decodeString(raw, field)
}

func requiredDecimal(m bodyMap, field string) (decimal.Decimal, error) {
	raw, err := requireField(m, field)
	if err != nil {
		return decimal.Decimal{}, err
	}
	return decodeDecimal(raw, field)
}

func requiredTime(m bodyMap, field string) (time.Time, error) {
	raw, err := requireField(m, field)
	if err != nil {
		return time.Time{}, err
	}
	return decodeTime(raw, field)
}

func optionalString(m bodyMap, field string) (services.Optional[string], error) {
	raw, ok := m[field]
	if !ok {
		return services.Optional[string]{}, nil
	}
	v, err := decodeString(raw, field)
	if err != nil {
		return services.Optional[string]{}, err
	}
	return services.Some(v), nil
}

func optionalNullableString(m bodyMap, field string) (services.Optional[*string], error) {
	raw, ok := m[field]
	if !ok {
		return services.Optional[*string]{}, nil
	}
	v, err := decodeNullableString(raw, field)
	if err != nil {
		return services.Optional[*string]{}, err
	}
	return services.Some(v), nil
}

func optionalDecimal(m bodyMap, field string) (services.Optional[decimal.Decimal], error) {
	raw, ok := m[field]
	if !ok {
		return services.Optional[decimal.Decimal]{}, nil
	}
	v, err := decodeDecimal(raw, field)
	if err != nil {
		return services.Optional[decimal.Decimal]{}, err
	}
	return services.Some(v), nil
}

func optionalNullableDecimal(m bodyMap, field string) (services.Optional[*decimal.Decimal], error) {
	raw, ok := m[field]
	if !ok {
		return services.Optional[*decimal.Decimal]{}, nil
	}
	v, err := decodeNullableDecimal(raw, field)
	if err != nil {
		return services.Optional[*decimal.Decimal]{}, err
	}
	return services.Some(v), nil
}

func optionalNullableInt64(m bodyMap, field string) (services.Optional[*int64], error) {
	raw, ok := m[field]
	if !ok {
		return services.Optional[*int64]{}, nil
	}
	if isJSONNull(raw) {
		return services.Some[*int64](nil), nil
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return services.Optional[*int64]{}, fieldError(field, "%s must be an integer", field)
	}
	return services.Some(&n), nil
}

func parseSide(s string) core.OrderSide {
	return core.OrderSide(strings.ToUpper(strings.TrimSpace(s)))
}

func parseOrderStatus(s string) core.OrderStatus {
	return core.OrderStatus(strings.ToUpper(strings.TrimSpace(s)))
}

// --- DTOs ---

type ledgerOrderJSON struct {
	ClientOrderID string           `json:"client_order_id"`
	AccountID     string           `json:"account_id"`
	StrategyID    string           `json:"strategy_id"`
	IBOrderID     *int64           `json:"ib_order_id"`
	Symbol        string           `json:"symbol"`
	Side          core.OrderSide   `json:"side"`
	OrderType     string           `json:"order_type"`
	Qty           json.Number      `json:"qty"`
	LimitPrice    *json.Number     `json:"limit_price"`
	TIF           string           `json:"tif"`
	Status        core.OrderStatus `json:"status"`
	ErrorMsg      *string          `json:"error_msg"`
	CreatedAt     string           `json:"created_at"`
	UpdatedAt     string           `json:"updated_at"`
}

func toLedgerOrderJSON(o core.Order) ledgerOrderJSON {
	return ledgerOrderJSON{
		ClientOrderID: o.ClientOrderID,
		AccountID:     o.AccountID,
		StrategyID:    o.StrategyID,
		IBOrderID:     cloneInt64(o.IBOrderID),
		Symbol:        o.Symbol,
		Side:          o.Side,
		OrderType:     o.OrderType,
		Qty:           core.MoneyJSON(o.Qty),
		LimitPrice:    moneyPtr(o.LimitPrice),
		TIF:           o.TIF,
		Status:        o.Status,
		ErrorMsg:      cloneStr(o.ErrorMsg),
		CreatedAt:     jsonTime(o.CreatedAt),
		UpdatedAt:     jsonTime(o.UpdatedAt),
	}
}

type ledgerFillJSON struct {
	ExecID        string         `json:"exec_id"`
	ClientOrderID string         `json:"client_order_id"`
	AccountID     string         `json:"account_id"`
	Symbol        string         `json:"symbol"`
	Side          core.OrderSide `json:"side"`
	Qty           json.Number    `json:"qty"`
	Price         json.Number    `json:"price"`
	Commission    json.Number    `json:"commission"`
	FilledAt      string         `json:"filled_at"`
}

func toLedgerFillJSON(f core.Fill) ledgerFillJSON {
	return ledgerFillJSON{
		ExecID:        f.ExecID,
		ClientOrderID: f.ClientOrderID,
		AccountID:     f.AccountID,
		Symbol:        f.Symbol,
		Side:          f.Side,
		Qty:           core.MoneyJSON(f.Qty),
		Price:         core.MoneyJSON(f.Price),
		Commission:    core.MoneyJSON(f.Commission),
		FilledAt:      jsonTime(f.FilledAt),
	}
}

type ledgerPositionJSON struct {
	AccountID     string       `json:"account_id"`
	Symbol        string       `json:"symbol"`
	Qty           json.Number  `json:"qty"`
	AvgCost       json.Number  `json:"avg_cost"`
	MarketPrice   *json.Number `json:"market_price"`
	UnrealizedPnL json.Number  `json:"unrealized_pnl"`
	UpdatedAt     string       `json:"updated_at"`
}

func toLedgerPositionJSON(p core.Position) ledgerPositionJSON {
	return ledgerPositionJSON{
		AccountID:     p.AccountID,
		Symbol:        p.Symbol,
		Qty:           core.MoneyJSON(p.Qty),
		AvgCost:       core.MoneyJSON(p.AvgCost),
		MarketPrice:   moneyPtr(p.MarketPrice),
		UnrealizedPnL: core.MoneyJSON(p.UnrealizedPnL),
		UpdatedAt:     jsonTime(p.UpdatedAt),
	}
}

type ledgerSnapshotJSON struct {
	ID            string      `json:"id"`
	AccountID     string      `json:"account_id"`
	NetLiq        json.Number `json:"net_liq"`
	BuyingPower   json.Number `json:"buying_power"`
	RealizedPnL   json.Number `json:"realized_pnl"`
	UnrealizedPnL json.Number `json:"unrealized_pnl"`
	CapturedAt    string      `json:"captured_at"`
}

func toLedgerSnapshotJSON(s core.AccountSnapshot) ledgerSnapshotJSON {
	return ledgerSnapshotJSON{
		ID:            s.ID,
		AccountID:     s.AccountID,
		NetLiq:        core.MoneyJSON(s.NetLiq),
		BuyingPower:   core.MoneyJSON(s.BuyingPower),
		RealizedPnL:   core.MoneyJSON(s.RealizedPnL),
		UnrealizedPnL: core.MoneyJSON(s.UnrealizedPnL),
		CapturedAt:    jsonTime(s.CapturedAt),
	}
}

type positionSyncJSON struct {
	AccountID string `json:"account_id"`
	Synced    int    `json:"synced"`
	Removed   int64  `json:"removed"`
}

type ledgerAccountSummaryJSON struct {
	AccountID      string       `json:"account_id"`
	NetLiq         *json.Number `json:"net_liq"`
	BuyingPower    *json.Number `json:"buying_power"`
	RealizedPnL    *json.Number `json:"realized_pnl"`
	UnrealizedPnL  *json.Number `json:"unrealized_pnl"`
	LastSnapshotAt *string      `json:"last_snapshot_at"`
	OpenOrders     int          `json:"open_orders"`
	Positions      int          `json:"positions"`
	Status         string       `json:"status"`
}

type portfolioTotalsJSON struct {
	NetLiq        json.Number `json:"net_liq"`
	BuyingPower   json.Number `json:"buying_power"`
	RealizedPnL   json.Number `json:"realized_pnl"`
	UnrealizedPnL json.Number `json:"unrealized_pnl"`
}

type portfolioSummaryJSON struct {
	Accounts []ledgerAccountSummaryJSON `json:"accounts"`
	Totals   portfolioTotalsJSON        `json:"totals"`
}

type ledgerMetricsJSON struct {
	StartAt              *string      `json:"start_at"`
	EndAt                *string      `json:"end_at"`
	StartEquity          *json.Number `json:"start_equity"`
	EndEquity            *json.Number `json:"end_equity"`
	TotalReturn          *json.Number `json:"total_return"`
	MaxDrawdown          *json.Number `json:"max_drawdown"`
	MaxDrawdownPeakAt    *string      `json:"max_drawdown_peak_at"`
	MaxDrawdownTroughAt  *string      `json:"max_drawdown_trough_at"`
	VolatilityAnnualized *json.Number `json:"volatility_annualized"`
	Sharpe               *json.Number `json:"sharpe"`
	Sortino              *json.Number `json:"sortino"`
	CAGR                 *json.Number `json:"cagr"`
	BestDay              *json.Number `json:"best_day"`
	WorstDay             *json.Number `json:"worst_day"`
	SnapshotCount        int          `json:"snapshot_count"`
	TradingDays          int          `json:"trading_days"`
	OrderCount           int          `json:"order_count"`
	FillCount            int          `json:"fill_count"`
	CommissionTotal      json.Number  `json:"commission_total"`
	NotionalTraded       json.Number  `json:"notional_traded"`
}

func toLedgerMetricsJSON(m core.TearsheetMetrics) ledgerMetricsJSON {
	return ledgerMetricsJSON{
		StartAt:              jsonTimePtr(m.StartAt),
		EndAt:                jsonTimePtr(m.EndAt),
		StartEquity:          moneyPtr(m.StartEquity),
		EndEquity:            moneyPtr(m.EndEquity),
		TotalReturn:          ratioPtr(m.TotalReturn),
		MaxDrawdown:          ratioPtr(m.MaxDrawdown),
		MaxDrawdownPeakAt:    jsonTimePtr(m.MaxDrawdownPeakAt),
		MaxDrawdownTroughAt:  jsonTimePtr(m.MaxDrawdownTroughAt),
		VolatilityAnnualized: ratioPtr(m.VolatilityAnnualized),
		Sharpe:               ratioPtr(m.Sharpe),
		Sortino:              ratioPtr(m.Sortino),
		CAGR:                 ratioPtr(m.CAGR),
		BestDay:              ratioPtr(m.BestDay),
		WorstDay:             ratioPtr(m.WorstDay),
		SnapshotCount:        m.SnapshotCount,
		TradingDays:          m.TradingDays,
		OrderCount:           m.OrderCount,
		FillCount:            m.FillCount,
		CommissionTotal:      core.MoneyJSON(m.CommissionTotal),
		NotionalTraded:       core.MoneyJSON(m.NotionalTraded),
	}
}

type accountDetailJSON struct {
	AccountID string               `json:"account_id"`
	Snapshots []ledgerSnapshotJSON `json:"snapshots"`
	Orders    []ledgerOrderJSON    `json:"orders"`
	Fills     []ledgerFillJSON     `json:"fills"`
	Positions []ledgerPositionJSON `json:"positions"`
	Metrics   ledgerMetricsJSON    `json:"metrics"`
}

// --- handlers ---

// recordOrder handles POST /ledger/orders: record or update an order state,
// idempotent on client_order_id (201 created, 200 replayed/updated).
func (h *handler) recordOrder(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(w, r,
		"client_order_id", "account_id", "strategy_id", "ib_order_id", "symbol",
		"side", "order_type", "qty", "limit_price", "tif", "status", "error_msg")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	clientOrderID, err := requiredString(body, "client_order_id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	in := services.OrderUpsert{ClientOrderID: clientOrderID}

	if in.AccountID, err = optionalString(body, "account_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.StrategyID, err = optionalString(body, "strategy_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.IBOrderID, err = optionalNullableInt64(body, "ib_order_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.Symbol, err = optionalString(body, "symbol"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if raw, ok := body["side"]; ok {
		s, err := decodeString(raw, "side")
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		in.Side = services.Some(parseSide(s))
	}
	if in.OrderType, err = optionalString(body, "order_type"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.Qty, err = optionalDecimal(body, "qty"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.LimitPrice, err = optionalNullableDecimal(body, "limit_price"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.TIF, err = optionalString(body, "tif"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if raw, ok := body["status"]; ok {
		s, err := decodeString(raw, "status")
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		in.Status = services.Some(parseOrderStatus(s))
	}
	if in.ErrorMsg, err = optionalNullableString(body, "error_msg"); err != nil {
		h.writeError(w, r, err)
		return
	}

	order, created, err := h.ledgerBook.RecordOrder(r.Context(), in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, toLedgerOrderJSON(*order))
}

// recordFill handles POST /ledger/fills: append a fill, idempotent on exec_id
// (201 created, 200 replay).
func (h *handler) recordFill(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(w, r,
		"exec_id", "client_order_id", "ib_order_id", "account_id", "symbol",
		"side", "qty", "price", "commission", "status", "filled_at")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var in services.FillInput
	if in.ExecID, err = requiredString(body, "exec_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.ClientOrderID, err = requiredString(body, "client_order_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.AccountID, err = requiredString(body, "account_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.Symbol, err = requiredString(body, "symbol"); err != nil {
		h.writeError(w, r, err)
		return
	}
	s, err := requiredString(body, "side")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	in.Side = parseSide(s)
	if in.Qty, err = requiredDecimal(body, "qty"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.Price, err = requiredDecimal(body, "price"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if comm, err := optionalDecimal(body, "commission"); err != nil {
		h.writeError(w, r, err)
		return
	} else if comm.Set {
		in.Commission = comm.Value
	} else {
		in.Commission = decimal.Zero
	}
	ibOrderID, err := optionalNullableInt64(body, "ib_order_id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if ibOrderID.Set {
		in.IBOrderID = ibOrderID.Value
	}
	if raw, ok := body["status"]; ok {
		st, err := decodeString(raw, "status")
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		v := parseOrderStatus(st)
		in.Status = &v
	}
	if in.FilledAt, err = requiredTime(body, "filled_at"); err != nil {
		h.writeError(w, r, err)
		return
	}

	fill, created, err := h.ledgerBook.RecordFill(r.Context(), in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, toLedgerFillJSON(*fill))
}

var positionFieldAllowlist = map[string]struct{}{
	"symbol": {}, "qty": {}, "avg_cost": {}, "market_price": {}, "unrealized_pnl": {},
}

// syncPositions handles POST /ledger/positions/sync: replace the full position
// snapshot for an account.
func (h *handler) syncPositions(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(w, r, "account_id", "positions")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	accountID, err := requiredString(body, "account_id")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	rawPositions, err := requireField(body, "positions")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if isJSONNull(rawPositions) {
		h.writeError(w, r, fieldError("positions", "positions must be an array"))
		return
	}
	var items []json.RawMessage
	if err := json.Unmarshal(rawPositions, &items); err != nil {
		h.writeError(w, r, fieldError("positions", "positions must be an array of objects"))
		return
	}
	in := services.PositionSyncInput{
		AccountID: accountID,
		Positions: make([]services.PositionSyncItem, 0, len(items)),
	}
	for i, itemRaw := range items {
		var itemBody map[string]json.RawMessage
		if err := json.Unmarshal(itemRaw, &itemBody); err != nil || itemBody == nil {
			h.writeError(w, r, fieldError("positions", "positions[%d] must be an object", i))
			return
		}
		for name := range itemBody {
			if _, ok := positionFieldAllowlist[name]; !ok {
				h.writeError(w, r, fieldError("positions", "positions[%d]: unknown field %q", i, name))
				return
			}
		}
		item, err := parsePositionSyncItem(bodyMap(itemBody), i)
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		in.Positions = append(in.Positions, item)
	}

	result, err := h.ledgerBook.SyncPositions(r.Context(), in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, positionSyncJSON{
		AccountID: result.AccountID,
		Synced:    result.Synced,
		Removed:   result.Removed,
	})
}

func parsePositionSyncItem(m bodyMap, index int) (services.PositionSyncItem, error) {
	var item services.PositionSyncItem
	symbol, err := requiredString(m, "symbol")
	if err != nil {
		return item, wrapPositionFieldError(index, "symbol", err)
	}
	item.Symbol = symbol
	if item.Qty, err = requiredDecimal(m, "qty"); err != nil {
		return item, wrapPositionFieldError(index, "qty", err)
	}
	if item.AvgCost, err = requiredDecimal(m, "avg_cost"); err != nil {
		return item, wrapPositionFieldError(index, "avg_cost", err)
	}
	if raw, ok := m["market_price"]; ok {
		mp, err := decodeNullableDecimal(raw, "market_price")
		if err != nil {
			return item, wrapPositionFieldError(index, "market_price", err)
		}
		item.MarketPrice = mp
	}
	if raw, ok := m["unrealized_pnl"]; ok {
		up, err := decodeDecimal(raw, "unrealized_pnl")
		if err != nil {
			return item, wrapPositionFieldError(index, "unrealized_pnl", err)
		}
		item.UnrealizedPnL = up
	}
	return item, nil
}

func wrapPositionFieldError(index int, field string, err error) error {
	if ve, ok := err.(*services.ValidationError); ok {
		return fieldError("positions", "positions[%s].%s: %s", strconv.Itoa(index), field, ve.Message)
	}
	return err
}

// recordSnapshot handles POST /ledger/snapshots: record one periodic account
// snapshot (net_liq, buying_power, realized/unrealized PnL).
func (h *handler) recordSnapshot(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(w, r,
		"account_id", "net_liq", "buying_power", "realized_pnl", "unrealized_pnl", "captured_at")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var in services.SnapshotInput
	if in.AccountID, err = requiredString(body, "account_id"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.NetLiq, err = requiredDecimal(body, "net_liq"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if in.BuyingPower, err = requiredDecimal(body, "buying_power"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if realized, err := optionalDecimal(body, "realized_pnl"); err != nil {
		h.writeError(w, r, err)
		return
	} else if realized.Set {
		in.RealizedPnL = realized.Value
	} else {
		in.RealizedPnL = decimal.Zero
	}
	if unrealized, err := optionalDecimal(body, "unrealized_pnl"); err != nil {
		h.writeError(w, r, err)
		return
	} else if unrealized.Set {
		in.UnrealizedPnL = unrealized.Value
	} else {
		in.UnrealizedPnL = decimal.Zero
	}
	if in.CapturedAt, err = requiredTime(body, "captured_at"); err != nil {
		h.writeError(w, r, err)
		return
	}

	snap, err := h.ledgerBook.RecordSnapshot(r.Context(), in)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLedgerSnapshotJSON(*snap))
}

// portfolioSummary handles GET /ledger/portfolio/summary.
func (h *handler) portfolioSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.ledgerBook.PortfolioSummary(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := portfolioSummaryJSON{
		Accounts: make([]ledgerAccountSummaryJSON, 0, len(summary.Accounts)),
		Totals: portfolioTotalsJSON{
			NetLiq:        core.MoneyJSON(summary.Totals.NetLiq),
			BuyingPower:   core.MoneyJSON(summary.Totals.BuyingPower),
			RealizedPnL:   core.MoneyJSON(summary.Totals.RealizedPnL),
			UnrealizedPnL: core.MoneyJSON(summary.Totals.UnrealizedPnL),
		},
	}
	for _, a := range summary.Accounts {
		row := ledgerAccountSummaryJSON{
			AccountID:     a.AccountID,
			NetLiq:        moneyPtr(a.NetLiq),
			BuyingPower:   moneyPtr(a.BuyingPower),
			RealizedPnL:   moneyPtr(a.RealizedPnL),
			UnrealizedPnL: moneyPtr(a.UnrealizedPnL),
			OpenOrders:    a.OpenOrders,
			Positions:     a.Positions,
			Status:        a.Status,
		}
		if a.LastSnapshotAt != nil {
			s := jsonTime(*a.LastSnapshotAt)
			row.LastSnapshotAt = &s
		}
		out.Accounts = append(out.Accounts, row)
	}
	writeJSON(w, http.StatusOK, out)
}

// accountDetail handles GET /ledger/accounts/{id}/detail.
func (h *handler) accountDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := h.ledgerBook.AccountDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	out := accountDetailJSON{
		AccountID: detail.AccountID,
		Snapshots: make([]ledgerSnapshotJSON, 0, len(detail.Snapshots)),
		Orders:    make([]ledgerOrderJSON, 0, len(detail.Orders)),
		Fills:     make([]ledgerFillJSON, 0, len(detail.Fills)),
		Positions: make([]ledgerPositionJSON, 0, len(detail.Positions)),
		Metrics:   toLedgerMetricsJSON(detail.Metrics),
	}
	for _, s := range detail.Snapshots {
		out.Snapshots = append(out.Snapshots, toLedgerSnapshotJSON(s))
	}
	for _, o := range detail.Orders {
		out.Orders = append(out.Orders, toLedgerOrderJSON(o))
	}
	for _, f := range detail.Fills {
		out.Fills = append(out.Fills, toLedgerFillJSON(f))
	}
	for _, p := range detail.Positions {
		out.Positions = append(out.Positions, toLedgerPositionJSON(p))
	}
	writeJSON(w, http.StatusOK, out)
}

// --- small local helpers ---

func jsonTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func jsonTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := jsonTime(*t)
	return &s
}

func moneyPtr(d *decimal.Decimal) *json.Number {
	if d == nil {
		return nil
	}
	n := core.MoneyJSON(*d)
	return &n
}

func ratioPtr(d *decimal.Decimal) *json.Number {
	if d == nil {
		return nil
	}
	n := core.ReturnJSON(*d)
	return &n
}

func cloneInt64(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
