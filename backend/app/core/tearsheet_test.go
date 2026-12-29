package core

import (
	"math"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func snap(id string, at time.Time, netLiq string) AccountSnapshot {
	return AccountSnapshot{ID: id, AccountID: "U111111", NetLiq: decimal.RequireFromString(netLiq), CapturedAt: at}
}

func assertApprox(t *testing.T, name string, got *decimal.Decimal, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s is nil, want %v", name, want)
	}
	g := got.InexactFloat64()
	tol := 1e-9 * math.Max(1, math.Abs(want))
	if math.Abs(g-want) > tol {
		t.Errorf("%s = %v, want %v (tol %v)", name, g, want, tol)
	}
}

func TestComputeTearsheetEmptyAndNoSnapshots(t *testing.T) {
	m := ComputeTearsheet(nil, []Order{{ClientOrderID: "o1"}}, []Fill{
		{ExecID: "e1", Qty: decimal.RequireFromString("50"), Price: decimal.RequireFromString("248.39"), Commission: decimal.RequireFromString("1")},
		{ExecID: "e2", Qty: decimal.RequireFromString("10"), Price: decimal.RequireFromString("400"), Commission: decimal.RequireFromString("0.5")},
	})
	if m.SnapshotCount != 0 || m.TradingDays != 0 {
		t.Errorf("counts = snapshot %d trading %d, want 0/0", m.SnapshotCount, m.TradingDays)
	}
	if m.OrderCount != 1 || m.FillCount != 2 {
		t.Errorf("order/fill counts = %d/%d, want 1/2", m.OrderCount, m.FillCount)
	}
	if !m.CommissionTotal.Equal(decimal.RequireFromString("1.5")) {
		t.Errorf("commission = %s, want 1.5", m.CommissionTotal)
	}
	if !m.NotionalTraded.Equal(decimal.RequireFromString("16419.5")) {
		t.Errorf("notional = %s, want 16419.5", m.NotionalTraded)
	}
	if m.StartAt != nil || m.EndAt != nil || m.StartEquity != nil || m.EndEquity != nil ||
		m.TotalReturn != nil || m.MaxDrawdown != nil || m.VolatilityAnnualized != nil ||
		m.Sharpe != nil || m.Sortino != nil || m.CAGR != nil || m.BestDay != nil || m.WorstDay != nil {
		t.Errorf("expected all derived fields nil without snapshots: %+v", m)
	}
	if m.MaxDrawdownPeakAt != nil || m.MaxDrawdownTroughAt != nil {
		t.Errorf("expected nil drawdown timestamps")
	}
}

func TestComputeTearsheetSingleSnapshot(t *testing.T) {
	at := ts("2026-12-20T19:00:00Z")
	m := ComputeTearsheet([]AccountSnapshot{snap("s1", at, "100000")}, nil, nil)
	if m.SnapshotCount != 1 || m.TradingDays != 1 {
		t.Fatalf("counts = %d/%d, want 1/1", m.SnapshotCount, m.TradingDays)
	}
	if m.StartAt == nil || !m.StartAt.Equal(at) || m.EndAt == nil || !m.EndAt.Equal(at) {
		t.Errorf("start/end = %v / %v", m.StartAt, m.EndAt)
	}
	if m.StartEquity == nil || !m.StartEquity.Equal(decimal.RequireFromString("100000")) {
		t.Errorf("start_equity = %v", m.StartEquity)
	}
	if m.EndEquity == nil || !m.EndEquity.Equal(decimal.RequireFromString("100000")) {
		t.Errorf("end_equity = %v", m.EndEquity)
	}
	if m.TotalReturn != nil || m.MaxDrawdown != nil || m.VolatilityAnnualized != nil ||
		m.Sharpe != nil || m.Sortino != nil || m.CAGR != nil || m.BestDay != nil || m.WorstDay != nil {
		t.Errorf("expected nil derived metrics for a single day: %+v", m)
	}
	if m.MaxDrawdownPeakAt != nil || m.MaxDrawdownTroughAt != nil {
		t.Errorf("expected nil drawdown timestamps")
	}
}

func TestComputeTearsheetDownsamplesToNYDays(t *testing.T) {
	// 2026-12-20T19:00Z and 2026-12-21T03:00Z are both NY calendar day
	// 2026-12-20 (14:00 and 22:00 EST); 2026-12-21T15:00Z is 2026-12-21.
	snaps := []AccountSnapshot{
		snap("s1", ts("2026-12-20T19:00:00Z"), "100"),
		snap("s2", ts("2026-12-21T03:00:00Z"), "104"),
		snap("s3", ts("2026-12-21T15:00:00Z"), "110"),
	}
	m := ComputeTearsheet(snaps, nil, nil)
	if m.SnapshotCount != 3 || m.TradingDays != 2 {
		t.Fatalf("snapshot/trading days = %d/%d, want 3/2", m.SnapshotCount, m.TradingDays)
	}
	// Last snapshot of first NY day is s2 at 03:00Z.
	if m.StartAt == nil || !m.StartAt.Equal(ts("2026-12-21T03:00:00Z")) {
		t.Errorf("start_at = %v", m.StartAt)
	}
	if m.EndAt == nil || !m.EndAt.Equal(ts("2026-12-21T15:00:00Z")) {
		t.Errorf("end_at = %v", m.EndAt)
	}
	if m.StartEquity == nil || !m.StartEquity.Equal(decimal.RequireFromString("104")) {
		t.Errorf("start_equity = %v, want 104", m.StartEquity)
	}
	if m.EndEquity == nil || !m.EndEquity.Equal(decimal.RequireFromString("110")) {
		t.Errorf("end_equity = %v, want 110", m.EndEquity)
	}
	wantReturn := 110.0/104.0 - 1
	assertApprox(t, "total_return", m.TotalReturn, wantReturn)
	assertApprox(t, "best_day", m.BestDay, wantReturn)
	assertApprox(t, "worst_day", m.WorstDay, wantReturn)
	assertApprox(t, "max_drawdown", m.MaxDrawdown, 0)
	if m.MaxDrawdownPeakAt != nil || m.MaxDrawdownTroughAt != nil {
		t.Errorf("no drawdown should have nil peak/trough, got %v/%v", m.MaxDrawdownPeakAt, m.MaxDrawdownTroughAt)
	}
	// One daily return: sample stdev / Sharpe / Sortino / CAGR are undefined.
	if m.VolatilityAnnualized != nil || m.Sharpe != nil || m.Sortino != nil || m.CAGR != nil {
		t.Errorf("expected nil annualized metrics for one return: %+v", m)
	}
}

func TestComputeTearsheetMultiDay(t *testing.T) {
	snaps := []AccountSnapshot{
		snap("s1", ts("2026-12-01T21:00:00Z"), "100"),
		snap("s2", ts("2026-12-02T21:00:00Z"), "110"),
		snap("s3", ts("2026-12-03T21:00:00Z"), "99"),
		snap("s4", ts("2026-12-04T21:00:00Z"), "108.9"),
	}
	orders := []Order{{ClientOrderID: "o1"}, {ClientOrderID: "o2"}}
	fills := []Fill{
		{ExecID: "e1", Qty: decimal.RequireFromString("50"), Price: decimal.RequireFromString("248.39"), Commission: decimal.RequireFromString("1")},
	}
	m := ComputeTearsheet(snaps, orders, fills)

	if m.SnapshotCount != 4 || m.TradingDays != 4 || m.OrderCount != 2 || m.FillCount != 1 {
		t.Fatalf("counts = snapshot %d trading %d orders %d fills %d", m.SnapshotCount, m.TradingDays, m.OrderCount, m.FillCount)
	}
	if !m.CommissionTotal.Equal(decimal.RequireFromString("1")) {
		t.Errorf("commission = %s", m.CommissionTotal)
	}
	if !m.NotionalTraded.Equal(decimal.RequireFromString("12419.5")) {
		t.Errorf("notional = %s", m.NotionalTraded)
	}
	assertApprox(t, "total_return", m.TotalReturn, 0.089)
	assertApprox(t, "max_drawdown", m.MaxDrawdown, -0.1)
	assertApprox(t, "best_day", m.BestDay, 0.1)
	assertApprox(t, "worst_day", m.WorstDay, -0.1)

	if m.MaxDrawdownPeakAt == nil || !m.MaxDrawdownPeakAt.Equal(ts("2026-12-02T21:00:00Z")) {
		t.Errorf("drawdown peak = %v", m.MaxDrawdownPeakAt)
	}
	if m.MaxDrawdownTroughAt == nil || !m.MaxDrawdownTroughAt.Equal(ts("2026-12-03T21:00:00Z")) {
		t.Errorf("drawdown trough = %v", m.MaxDrawdownTroughAt)
	}

	// Independent reference computation for the annualized statistics.
	rets := []float64{0.1, -0.1, 0.1}
	mean := (rets[0] + rets[1] + rets[2]) / 3
	var sumSq float64
	for _, r := range rets {
		d := r - mean
		sumSq += d * d
	}
	stdev := math.Sqrt(sumSq / 2)
	var downSq float64
	for _, r := range rets {
		if r < 0 {
			downSq += r * r
		}
	}
	downDev := math.Sqrt(downSq / 3)
	sqrt252 := math.Sqrt(252)
	assertApprox(t, "volatility", m.VolatilityAnnualized, stdev*sqrt252)
	assertApprox(t, "sharpe", m.Sharpe, mean/stdev*sqrt252)
	assertApprox(t, "sortino", m.Sortino, mean*sqrt252/downDev)
	assertApprox(t, "cagr", m.CAGR, math.Pow(108.9/100, 252.0/3)-1)

	// Input order should not matter.
	shuffled := []AccountSnapshot{snaps[2], snaps[0], snaps[3], snaps[1]}
	m2 := ComputeTearsheet(shuffled, orders, fills)
	assertApprox(t, "shuffled total_return", m2.TotalReturn, 0.089)
	assertApprox(t, "shuffled max_drawdown", m2.MaxDrawdown, -0.1)
}

func TestComputeTearsheetFlatSeriesHasNoSharpeOrSortino(t *testing.T) {
	snaps := []AccountSnapshot{
		snap("s1", ts("2026-12-01T21:00:00Z"), "100"),
		snap("s2", ts("2026-12-02T21:00:00Z"), "100"),
		snap("s3", ts("2026-12-03T21:00:00Z"), "100"),
	}
	m := ComputeTearsheet(snaps, nil, nil)
	assertApprox(t, "total_return", m.TotalReturn, 0)
	assertApprox(t, "volatility", m.VolatilityAnnualized, 0)
	if m.Sharpe != nil {
		t.Errorf("sharpe = %v, want nil for zero volatility", m.Sharpe)
	}
	if m.Sortino != nil {
		t.Errorf("sortino = %v, want nil for no downside deviation", m.Sortino)
	}
}

func TestComputeTearsheetAllPositiveReturnsHasNilSortino(t *testing.T) {
	snaps := []AccountSnapshot{
		snap("s1", ts("2026-12-01T21:00:00Z"), "100"),
		snap("s2", ts("2026-12-02T21:00:00Z"), "110"),
		snap("s3", ts("2026-12-03T21:00:00Z"), "111.1"),
		snap("s4", ts("2026-12-04T21:00:00Z"), "122.21"),
	}
	m := ComputeTearsheet(snaps, nil, nil)
	if m.Sortino != nil {
		t.Errorf("sortino = %v, want nil when all daily returns are positive (MAR=0)", m.Sortino)
	}
	if m.Sharpe == nil {
		t.Fatal("sharpe is nil, want computed")
	}
}

func TestComputeTearsheetNonPositiveIntermediateEquityReturnsNilMetrics(t *testing.T) {
	snaps := []AccountSnapshot{
		snap("s1", ts("2026-12-01T21:00:00Z"), "100"),
		snap("s2", ts("2026-12-02T21:00:00Z"), "0"),
		snap("s3", ts("2026-12-03T21:00:00Z"), "50"),
	}
	m := ComputeTearsheet(snaps, nil, nil)
	if m.TotalReturn != nil || m.MaxDrawdown != nil || m.VolatilityAnnualized != nil ||
		m.Sharpe != nil || m.Sortino != nil || m.CAGR != nil {
		t.Errorf("expected nil return metrics when an intermediate equity <= 0: %+v", m)
	}
}
