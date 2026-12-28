# Ledger Python SDK

Synchronous HTTP client for the Ledger API. Standard library only — no
third-party dependencies. Intended for the Python Execution Worker and other
ledger callers.

## Install

```bash
pip install ./sdk/python
# or, without installing:
PYTHONPATH=sdk/python python your_script.py
```

Requires Python 3.9+.

## Quick start

```python
import tracker

client = tracker.Client.from_env()  # LEDGER_URL, optional LEDGER_TIMEOUT (seconds)

# Record order state before submitting to IBKR (fail closed on error).
client.record_order(
    {
        "client_order_id": "stratA-20261222-001",
        "account_id": "U111111",
        "strategy_id": "strat_a",
        "symbol": "AAPL",
        "side": "BUY",
        "order_type": "LIMIT",
        "qty": 50,
        "limit_price": 248.40,
        "tif": "DAY",
        "status": "SUBMITTED",
    }
)

# Append a fill (idempotent on exec_id).
client.record_fill(
    {
        "exec_id": "0001e2b3.65a1b2c3.01.01",
        "client_order_id": "stratA-20261222-001",
        "ib_order_id": 4021,
        "account_id": "U111111",
        "symbol": "AAPL",
        "side": "BUY",
        "qty": 50,
        "price": 248.39,
        "commission": 1.00,
        "status": "FILLED",
        "filled_at": "2026-12-22T14:31:02Z",
    }
)

# Replace the account's position snapshot.
client.sync_positions(
    "U111111",
    [
        {
            "symbol": "AAPL",
            "qty": 50,
            "avg_cost": 248.40,
            "market_price": 250.00,
            "unrealized_pnl": 80.00,
        }
    ],
)

# Periodic account snapshot.
client.record_snapshot(
    {
        "account_id": "U111111",
        "net_liq": 100000,
        "buying_power": 50000,
        "realized_pnl": 100,
        "unrealized_pnl": 25,
        "captured_at": "2026-12-22T21:00:00Z",
    }
)

# Reads.
summary = client.portfolio_summary()
detail = client.account_detail("U111111")
health = client.health()
```

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `LEDGER_URL` | required | Ledger service root, e.g. `http://ledger:8000`. Empty raises `ValueError`. |
| `LEDGER_TIMEOUT` | `5.0` | Per-request timeout (Go duration syntax such as `2s`/`500ms`, or plain seconds). Invalid values raise `ValueError`. |

`Client(base_url, timeout=5.0)` accepts the same settings directly.

## Methods

| Method | HTTP | API |
|---|---|---|
| `record_order(order)` | `POST` | `/ledger/orders` — idempotent on `client_order_id` (`201` create, `200` replay/update, `409` conflict) |
| `record_fill(fill)` | `POST` | `/ledger/fills` — idempotent on `exec_id` (`201`/`200`, `409` conflict, `404` unknown order) |
| `sync_positions(account_id, positions)` | `POST` | `/ledger/positions/sync` — replaces the account's full position snapshot |
| `record_snapshot(snapshot)` | `POST` | `/ledger/snapshots` |
| `portfolio_summary()` | `GET` | `/ledger/portfolio/summary` |
| `account_detail(account_id)` | `GET` | `/ledger/accounts/{id}/detail` — includes a derived `metrics` tearsheet block |
| `health()` | `GET` | `/health` |

All methods return the decoded JSON response as a `dict` and send the payload
exactly as supplied (the caller owns field names, values and timestamps).

## Errors

- `APIError` (with `status_code` and truncated `body`) for non-2xx responses.
- Network failures raise the underlying `urllib` error; invalid JSON raises
  `ValueError`.

The client does not retry or swallow errors: callers are expected to enforce
fail-closed order recording and durable fill retry/dead-letter handling per
the architecture spec.

## Tests

```bash
cd sdk/python && python3 -m unittest discover -s tests -v
```
