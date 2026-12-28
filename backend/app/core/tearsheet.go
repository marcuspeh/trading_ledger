package core

import (
	"math"
	"sort"
	"time"
	_ "time/tzdata"

	"github.com/shopspring/decimal"
)

// Tearsheet metrics derived from an account's recorded rows. Snapshots are
// downsampled to the last snapshot of each America/New_York calendar day
// (daily closes); returns, volatility, Sharpe, Sortino, CAGR and drawdown are
// computed from that daily equity series. No external cash-flow adjustment is
// applied (the ledger does not record deposits/withdrawals), so flows would
// appear as returns. Metrics are nil when there is insufficient data.

const (
	tradingDaysPerYear = 252
	dayLayout          = "2006-01-02"
)

var newYorkLocation = func() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.UTC
	}
	return loc
}()

// TearsheetMetrics is the derived performance summary for one account.
type TearsheetMetrics struct {
	StartAt              *time.Time
	EndAt                *time.Time
	StartEquity          *decimal.Decimal
	EndEquity            *decimal.Decimal
	TotalReturn          *decimal.Decimal
	MaxDrawdown          *decimal.Decimal
	MaxDrawdownPeakAt    *time.Time
	MaxDrawdownTroughAt  *time.Time
	VolatilityAnnualized *decimal.Decimal
	Sharpe               *decimal.Decimal
	Sortino              *decimal.Decimal
	CAGR                 *decimal.Decimal
	BestDay              *decimal.Decimal
	WorstDay             *decimal.Decimal
	SnapshotCount        int
	TradingDays          int
	OrderCount           int
	FillCount            int
	CommissionTotal      decimal.Decimal
	NotionalTraded       decimal.Decimal
}

type dailyEquityPoint struct {
	day        string
	capturedAt time.Time
	equity     decimal.Decimal
}

// ComputeTearsheet derives basic tearsheet metrics from an account's snapshots,
// orders and fills. It is pure and never fails: unavailable metrics are nil.
func ComputeTearsheet(snapshots []AccountSnapshot, orders []Order, fills []Fill) TearsheetMetrics {
	m := TearsheetMetrics{
		SnapshotCount: len(snapshots),
		OrderCount:    len(orders),
		FillCount:     len(fills),
	}
	for _, f := range fills {
		m.CommissionTotal = m.CommissionTotal.Add(f.Commission)
		m.NotionalTraded = m.NotionalTraded.Add(f.Qty.Mul(f.Price))
	}
	m.CommissionTotal = RoundMoney(m.CommissionTotal)
	m.NotionalTraded = RoundMoney(m.NotionalTraded)
	if len(snapshots) == 0 {
		return m
	}

	sorted := append([]AccountSnapshot(nil), snapshots...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].CapturedAt.Equal(sorted[j].CapturedAt) {
			return sorted[i].CapturedAt.Before(sorted[j].CapturedAt)
		}
		return sorted[i].ID < sorted[j].ID
	})

	// Downsample to the last snapshot of each NY calendar day.
	daily := make([]dailyEquityPoint, 0, len(sorted))
	for _, snap := range sorted {
		day := snap.CapturedAt.In(newYorkLocation).Format(dayLayout)
		point := dailyEquityPoint{day: day, capturedAt: snap.CapturedAt, equity: snap.NetLiq}
		if len(daily) > 0 && daily[len(daily)-1].day == day {
			daily[len(daily)-1] = point
			continue
		}
		daily = append(daily, point)
	}
	m.TradingDays = len(daily)
	startAt := daily[0].capturedAt
	endAt := daily[len(daily)-1].capturedAt
	startEquity := daily[0].equity
	endEquity := daily[len(daily)-1].equity
	m.StartAt = &startAt
	m.EndAt = &endAt
	m.StartEquity = &startEquity
	m.EndEquity = &endEquity
	if len(daily) < 2 {
		return m
	}

	values := make([]float64, len(daily))
	for i, point := range daily {
		values[i] = point.equity.InexactFloat64()
	}
	if values[0] <= 0 {
		return m
	}

	returns := make([]float64, 0, len(values)-1)
	for i := 1; i < len(values); i++ {
		prev := values[i-1]
		if prev <= 0 {
			returns = append(returns, 0)
			continue
		}
		returns = append(returns, values[i]/prev-1)
	}
	n := len(returns)

	m.TotalReturn = roundReturnFloat(values[len(values)-1]/values[0] - 1)

	// Max drawdown (peak-to-trough on equity) with peak/trough timestamps.
	peak := values[0]
	peakAt := daily[0].capturedAt
	worstDrawdown := 0.0
	for i := 1; i < len(values); i++ {
		if values[i] > peak {
			peak = values[i]
			peakAt = daily[i].capturedAt
		}
		drawdown := 0.0
		if peak > 0 {
			drawdown = values[i]/peak - 1
		}
		if drawdown < worstDrawdown {
			worstDrawdown = drawdown
			p := peakAt
			t := daily[i].capturedAt
			m.MaxDrawdownPeakAt = &p
			m.MaxDrawdownTroughAt = &t
		}
	}
	m.MaxDrawdown = roundReturnFloat(worstDrawdown)

	best := returns[0]
	worst := returns[0]
	for _, r := range returns {
		if r > best {
			best = r
		}
		if r < worst {
			worst = r
		}
	}
	m.BestDay = roundReturnFloat(best)
	m.WorstDay = roundReturnFloat(worst)

	if n >= 2 {
		sum := 0.0
		for _, r := range returns {
			sum += r
		}
		mean := sum / float64(n)
		var sumSq float64
		for _, r := range returns {
			d := r - mean
			sumSq += d * d
		}
		stdev := math.Sqrt(sumSq / float64(n-1))
		m.VolatilityAnnualized = roundReturnFloat(stdev * math.Sqrt(tradingDaysPerYear))
		if stdev > 0 {
			m.Sharpe = roundReturnFloat(mean / stdev * math.Sqrt(tradingDaysPerYear))
		}
		var downsideSq float64
		for _, r := range returns {
			d := r - mean
			if d < 0 {
				downsideSq += d * d
			}
		}
		downsideDev := math.Sqrt(downsideSq / float64(n))
		if downsideDev > 0 {
			m.Sortino = roundReturnFloat(mean * math.Sqrt(tradingDaysPerYear) / downsideDev)
		}
	}

	if values[len(values)-1] >= 0 {
		m.CAGR = roundReturnFloat(math.Pow(values[len(values)-1]/values[0], float64(tradingDaysPerYear)/float64(n)) - 1)
	}
	return m
}

func roundReturnFloat(v float64) *decimal.Decimal {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	d := decimal.NewFromFloat(v).Round(ReturnPlaces)
	return &d
}
