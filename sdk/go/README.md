# Ledger Go SDK

Synchronous HTTP client for the Ledger API. Standard library only.

## Install

```bash
go get github.com/marcuspeh/trade_recorder/sdk/go
```

## Quick start

```go
package main

import (
    "context"
    "log"
    "time"

    ledger "github.com/marcuspeh/trade_recorder/sdk/go"
)

func main() {
    client, err := ledger.NewClientFromEnv() // LEDGER_URL, optional LEDGER_TIMEOUT
    if err != nil {
        log.Fatal(err)
    }
    ctx := context.Background()

    // Record order state before submitting to IBKR (fail closed on error).
    limit := 248.40
    _, err = client.RecordOrder(ctx, ledger.OrderRequest{
        ClientOrderID: "stratA-20261222-001",
        AccountID:     "U111111",
        StrategyID:    "strat_a",
        Symbol:        "AAPL",
        Side:          "BUY",
        OrderType:     "LIMIT",
        Qty:           50,
        LimitPrice:    &limit,
        TIF:           "DAY",
        Status:        "SUBMITTED",
    })
    if err != nil {
        log.Fatalf("record order: %v", err)
    }

    // Append a fill (idempotent on exec_id).
    ibOrderID := int64(4021)
    _, err = client.RecordFill(ctx, ledger.FillRequest{
        ExecID:        "0001e2b3.65a1b2c3.01.01",
        ClientOrderID: "stratA-20261222-001",
        IBOrderID:     &ibOrderID,
        AccountID:     "U111111",
        Symbol:        "AAPL",
        Side:          "BUY",
        Qty:           50,
        Price:         248.39,
        Commission:    1.00,
        Status:        "FILLED",
        FilledAt:      time.Now().UTC(),
    })
    if err != nil {
        log.Fatalf("record fill: %v", err)
    }

    // Replace the account's position snapshot.
    marketPrice := 250.00
    _, err = client.SyncPositions(ctx, "U111111", []ledger.PositionInput{
        {Symbol: "AAPL", Qty: 50, AvgCost: 248.40, MarketPrice: &marketPrice, UnrealizedPnL: 80.00},
    })
    if err != nil {
        log.Fatalf("sync positions: %v", err)
    }

    // Periodic account snapshot.
    _, err = client.RecordSnapshot(ctx, ledger.SnapshotRequest{
        AccountID:     "U111111",
        NetLiq:        100000,
        BuyingPower:   50000,
        RealizedPnL:   100,
        UnrealizedPnL: 25,
        CapturedAt:    time.Now().UTC(),
    })
    if err != nil {
        log.Fatalf("record snapshot: %v", err)
    }

    // Reads.
    summary, _ := client.PortfolioSummary(ctx)
    detail, _ := client.AccountDetail(ctx, "U111111")
    health, _ := client.Health(ctx)
    _, _ = summary, detail, health
}
```

## Configuration

`NewClientFromEnv()` reads:

| Variable | Default | Meaning |
|---|---|---|
| `LEDGER_URL` | required | Ledger service root, e.g. `http://ledger:8000`. Empty returns an error. |
| `LEDGER_TIMEOUT` | `5s` | Per-request timeout (Go duration syntax or plain seconds). Invalid values return an error. |

`NewClient(Config{BaseURL, Timeout, HTTPClient})` accepts the same settings
plus an optional custom `*http.Client` (the per-request timeout still applies
via context). An empty `BaseURL` returns an error.

## Methods

| Method | HTTP | API |
|---|---|---|
| `RecordOrder(ctx, OrderRequest)` | `POST` | `/ledger/orders` — idempotent on `client_order_id` (`201` create, `200` replay/update, `409` conflict) |
| `RecordFill(ctx, FillRequest)` | `POST` | `/ledger/fills` — idempotent on `exec_id` (`201`/`200`, `409` conflict, `404` unknown order) |
| `SyncPositions(ctx, accountID, []PositionInput)` | `POST` | `/ledger/positions/sync` — replaces the account's full position snapshot |
| `RecordSnapshot(ctx, SnapshotRequest)` | `POST` | `/ledger/snapshots` |
| `Health(ctx)` | `GET` | `/health` |
| `PortfolioSummary(ctx)` | `GET` | `/ledger/portfolio/summary` |
| `AccountDetail(ctx, accountID)` | `GET` | `/ledger/accounts/{id}/detail` — includes derived `Metrics` (`TearsheetMetrics`) |

`OrderRequest` fields other than `ClientOrderID` are omitted from JSON when
zero/nil, which is how partial order updates work: send only the fields that
change (for example `OrderRequest{ClientOrderID: id, Status: "SUBMITTED"}`).
Create requests need the identity fields (`AccountID`, `StrategyID`, `Symbol`,
`Side`, `OrderType`, `Qty`, `TIF`).

## Errors

- `*APIError` (with `StatusCode` and truncated `Body`) for non-2xx responses.
- Transport errors are returned as-is; decode failures are wrapped errors.
- The SDK does not retry or swallow errors: callers enforce fail-closed order
  recording and durable fill retry/dead-letter handling per the architecture
  spec.

## Tests

```bash
cd sdk/go && go test ./...
```
