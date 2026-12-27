package core

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func dec(t *testing.T, s string) decimal.Decimal {
	t.Helper()
	d, err := decimal.NewFromString(s)
	if err != nil {
		t.Fatalf("decimal %q: %v", s, err)
	}
	return d
}

func TestNormalizeOrder(t *testing.T) {
	limit := dec(t, "248.4")
	msg := "not enough margin"
	o, err := NormalizeOrder(Order{
		ClientOrderID: " stratA-20261222-001 ",
		AccountID:     " U111111 ",
		StrategyID:    "strat_a",
		IBOrderID:     func() *int64 { v := int64(4021); return &v }(),
		Symbol:        " aapl ",
		Side:          "buy",
		OrderType:     " limit ",
		Qty:           dec(t, "50.0000004"),
		LimitPrice:    &limit,
		TIF:           "day",
		Status:        "pending",
		ErrorMsg:      &msg,
	})
	if err != nil {
		t.Fatalf("NormalizeOrder: %v", err)
	}
	if o.ClientOrderID != "stratA-20261222-001" || o.AccountID != "U111111" {
		t.Errorf("ids not trimmed: %q %q", o.ClientOrderID, o.AccountID)
	}
	if o.Symbol != "AAPL" || o.Side != OrderSideBuy || o.OrderType != "LIMIT" || o.TIF != "DAY" {
		t.Errorf("not normalized: %+v", o)
	}
	if !o.Qty.Equal(dec(t, "50")) {
		t.Errorf("qty = %s, want 50", o.Qty)
	}
	if o.Status != OrderStatusPending {
		t.Errorf("status = %q, want PENDING", o.Status)
	}
	if o.IBOrderID == nil || *o.IBOrderID != 4021 {
		t.Errorf("ib_order_id = %v, want 4021", o.IBOrderID)
	}

	bad := []struct {
		name  string
		order Order
		field string
	}{
		{"missing client_order_id", Order{AccountID: "a", StrategyID: "s", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "PENDING"}, "client_order_id"},
		{"missing account_id", Order{ClientOrderID: "c", StrategyID: "s", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "PENDING"}, "account_id"},
		{"missing strategy_id", Order{ClientOrderID: "c", AccountID: "a", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "PENDING"}, "strategy_id"},
		{"missing symbol", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "PENDING"}, "symbol"},
		{"bad side", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Symbol: "X", Side: "LONG", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "PENDING"}, "side"},
		{"missing order_type", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Symbol: "X", Side: "BUY", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "PENDING"}, "order_type"},
		{"zero qty", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.Zero, TIF: "DAY", Status: "PENDING"}, "qty"},
		{"negative limit_price", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), LimitPrice: ptrDec(decimal.NewFromInt(-1)), TIF: "DAY", Status: "PENDING"}, "limit_price"},
		{"missing tif", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), Status: "PENDING"}, "tif"},
		{"bad status", Order{ClientOrderID: "c", AccountID: "a", StrategyID: "s", Symbol: "X", Side: "BUY", OrderType: "LIMIT", Qty: decimal.NewFromInt(1), TIF: "DAY", Status: "DONE"}, "status"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NormalizeOrder(tc.order)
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

func TestOrderStatusOpen(t *testing.T) {
	for _, st := range []OrderStatus{OrderStatusPending, OrderStatusSubmitted, OrderStatusPartial} {
		if !st.Open() {
			t.Errorf("%s should be open", st)
		}
	}
	for _, st := range []OrderStatus{OrderStatusFilled, OrderStatusCancelled, OrderStatusRejected} {
		if st.Open() {
			t.Errorf("%s should not be open", st)
		}
	}
}

func TestNormalizeFill(t *testing.T) {
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	f, err := NormalizeFill(Fill{
		ExecID:        " 0001e2b3.65a1b2c3.01.01 ",
		ClientOrderID: "stratA-20261222-001",
		AccountID:     "U111111",
		Symbol:        "aapl",
		Side:          "sell",
		Qty:           dec(t, "50"),
		Price:         dec(t, "248.3900001"),
		Commission:    dec(t, "1.00"),
		FilledAt:      now.Add(-time.Minute),
	}, now)
	if err != nil {
		t.Fatalf("NormalizeFill: %v", err)
	}
	if f.ExecID != "0001e2b3.65a1b2c3.01.01" || f.Symbol != "AAPL" || f.Side != OrderSideSell {
		t.Errorf("not normalized: %+v", f)
	}
	if !f.Price.Equal(dec(t, "248.39")) {
		t.Errorf("price = %s, want 248.39", f.Price)
	}

	base := f
	cases := []struct {
		name  string
		mut   func(*Fill)
		field string
	}{
		{"missing exec_id", func(f *Fill) { f.ExecID = "" }, "exec_id"},
		{"missing client_order_id", func(f *Fill) { f.ClientOrderID = "" }, "client_order_id"},
		{"missing account_id", func(f *Fill) { f.AccountID = "" }, "account_id"},
		{"missing symbol", func(f *Fill) { f.Symbol = "" }, "symbol"},
		{"bad side", func(f *Fill) { f.Side = "LONG" }, "side"},
		{"zero qty", func(f *Fill) { f.Qty = decimal.Zero }, "qty"},
		{"zero price", func(f *Fill) { f.Price = decimal.Zero }, "price"},
		{"negative commission", func(f *Fill) { f.Commission = decimal.NewFromInt(-1) }, "commission"},
		{"zero filled_at", func(f *Fill) { f.FilledAt = time.Time{} }, "filled_at"},
		{"future filled_at", func(f *Fill) { f.FilledAt = now.Add(MaxFutureSkew + time.Hour) }, "filled_at"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.mut(&in)
			_, err := NormalizeFill(in, now)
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

func TestNormalizePosition(t *testing.T) {
	mp := dec(t, "250.0000004")
	p, err := NormalizePosition(Position{
		AccountID:     " U111111 ",
		Symbol:        " aapl ",
		Qty:           dec(t, "50"),
		AvgCost:       dec(t, "248.4"),
		MarketPrice:   &mp,
		UnrealizedPnL: dec(t, "-80"),
	})
	if err != nil {
		t.Fatalf("NormalizePosition: %v", err)
	}
	if p.AccountID != "U111111" || p.Symbol != "AAPL" {
		t.Errorf("not normalized: %+v", p)
	}
	if p.MarketPrice == nil || !p.MarketPrice.Equal(dec(t, "250")) {
		t.Errorf("market_price = %v, want 250", p.MarketPrice)
	}

	_, err = NormalizePosition(Position{AccountID: "a", Symbol: "X", AvgCost: decimal.NewFromInt(-1)})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "avg_cost" {
		t.Errorf("negative avg_cost err = %v, want avg_cost validation", err)
	}
	_, err = NormalizePosition(Position{AccountID: "a", Symbol: "X", MarketPrice: ptrDec(decimal.Zero)})
	if !errors.As(err, &ve) || ve.Field != "market_price" {
		t.Errorf("zero market_price err = %v, want market_price validation", err)
	}
}

func TestNormalizeSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	s, err := NormalizeSnapshot(AccountSnapshot{
		AccountID:     " U111111 ",
		NetLiq:        dec(t, "100000.1234567"),
		BuyingPower:   dec(t, "50000"),
		RealizedPnL:   dec(t, "123.45"),
		UnrealizedPnL: dec(t, "-67.89"),
		CapturedAt:    now.Add(-time.Minute),
	}, now)
	if err != nil {
		t.Fatalf("NormalizeSnapshot: %v", err)
	}
	if s.AccountID != "U111111" {
		t.Errorf("account_id = %q", s.AccountID)
	}
	if !s.NetLiq.Equal(dec(t, "100000.123457")) {
		t.Errorf("net_liq = %s, want 100000.123457", s.NetLiq)
	}

	_, err = NormalizeSnapshot(AccountSnapshot{AccountID: "", CapturedAt: now}, now)
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "account_id" {
		t.Errorf("missing account_id err = %v", err)
	}
	_, err = NormalizeSnapshot(AccountSnapshot{AccountID: "a", CapturedAt: time.Time{}}, now)
	if !errors.As(err, &ve) || ve.Field != "captured_at" {
		t.Errorf("zero captured_at err = %v", err)
	}
	_, err = NormalizeSnapshot(AccountSnapshot{AccountID: "a", CapturedAt: now.Add(MaxFutureSkew + time.Second)}, now)
	if !errors.As(err, &ve) || ve.Field != "captured_at" {
		t.Errorf("future captured_at err = %v", err)
	}
}

func TestNormalizeAccountID(t *testing.T) {
	got, err := NormalizeAccountID(" U111111 ")
	if err != nil || got != "U111111" {
		t.Fatalf("NormalizeAccountID = %q, %v", got, err)
	}
	if _, err := NormalizeAccountID("  "); err == nil {
		t.Fatal("expected error for empty account id")
	}
}

func ptrDec(d decimal.Decimal) *decimal.Decimal { return &d }
