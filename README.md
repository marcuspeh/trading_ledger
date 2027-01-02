# Ledger & Control Plane API

The ledger service from the algorithmic trading infrastructure architecture:
it records orders, fills, positions and account snapshots written by the
Execution Workers, and serves portfolio rollups and per-account detail for the
Trading Dashboard UI. It never places or modifies orders.

## Architecture

```text
 ibkr_proxy (Python) ──▶ backend (Go, :6313) ──▶ MySQL 8 (`trading_ledger`)
  POST /ledger/orders          /ledger/*, GET /health
  POST /ledger/fills           (JSON, no auth)
  POST /ledger/positions/sync
  POST /ledger/snapshots
                                        ▲
 browser ──▶ frontend nginx ──/api/ proxy (strips /api)──┘
 (Portfolio + account detail)
```

- **`backend/`** — one Go binary. Ledger API, embedded migrations applied on
  startup, structlog JSON stdout logging. No authentication, no Kafka.
- **`frontend/`** — Vite React + TypeScript + Tailwind dashboard served by
  nginx. Displays the portfolio summary (accounts, PnL, equity, status) and
  each account's equity curve, positions, orders and fills.
- **`sdk/python/`** — standard-library-only synchronous Python client
  (`tracker`) for the ledger API, intended for `../ibkr_proxy`.
- **MySQL** — existing shared MySQL 8 instance; schema `trading_ledger`.

## Repository Layout

```text
trading_ledger/
├── docker-compose.yml  # Backend + frontend stack
├── backend/        # Go ledger service (Dockerfile, .env.example, tests/)
├── frontend/       # Vite React dashboard UI (Dockerfile, nginx.conf)
├── sdk/
│   ├── go/         # Go client for the ledger API
│   └── python/     # Python client for the ledger API
├── Makefile        # Convenience commands
└── README.md
```

## API

All routes are at the service root (no `/api/v1` prefix). `GET /health` is the
single health endpoint: it pings MySQL and returns 200 when ready or 503 with
the error envelope when the database is unavailable.

| Route | Purpose |
|---|---|
| `POST /ledger/orders` | Record or update order state, idempotent on `client_order_id`. Returns `201` on create, `200` on replay/update, `409 order_conflict` if immutable fields differ. Omitted fields are unchanged on update; status defaults to `PENDING` on create. |
| `POST /ledger/fills` | Append a fill, idempotent on `exec_id`. Returns `201`/`200`, `409 idempotency_conflict` for a differing replay, `409 fill_order_mismatch` if account/symbol/side disagree with the parent order, `404` for an unknown order. Supplied `status` / `ib_order_id` update the parent order in the same transaction. |
| `POST /ledger/positions/sync` | Replace the full position snapshot for one account (`{account_id, positions}`); omitted symbols are removed. |
| `POST /ledger/snapshots` | Append an account snapshot (`account_id`, `net_liq`, `buying_power`, `realized_pnl`, `unrealized_pnl`, `captured_at`). |
| `GET /ledger/portfolio/summary` | Per-account latest snapshot values, open-order and position counts, `status` (`ok` / `no_snapshot`), and totals across accounts. |
| `GET /ledger/accounts/{id}/detail` | Account detail: snapshot equity curve, orders, fills, positions and a derived `metrics` tearsheet block (daily returns, max drawdown, volatility, Sharpe, Sortino, CAGR, best/worst day, counts, commission, notional); `404` for unknown accounts. |
| `GET /health` | MySQL ping; 200 ready, 503 not ready. |

Detail `metrics` are derived server-side from the account's snapshots/orders/fills: snapshots are downsampled to the last snapshot of each America/New_York calendar day; return-based metrics are `null` when there are fewer than two days of snapshots. No external cash-flow adjustment is applied (the ledger does not record deposits/withdrawals), and no market-data service is called.

Money and quantities are decimal strings on the wire in requests (or JSON
numbers) and emitted as JSON numbers rounded half-up to 6 dp. Timestamps are
RFC 3339 UTC. Errors use `{"error": "...", "message": "...", "details": {...}}`.

## Database

Schema lives in one migration:
`backend/app/database/migrations/001_initial_schema.sql` — `orders`, `fills`,
`positions`, `account_snapshots`. Migrations run automatically on backend
startup; create the `trading_ledger` database and user beforehand (migrations do
not create databases).

## Prerequisites

- **Go 1.24+** (backend).
- **Node.js 20+ with npm** (frontend).
- **Python 3.9+** (Python SDK; standard library only).
- **Docker Engine + Compose v2** (container runbook and integration tests).
- **MySQL 8** with the `trading_ledger` schema and a dedicated user.
- **Tailscale** (recommended) for private phone access to the dashboard.

## Configuration

Backend (`backend/.env.example`):

| Variable | Default | Description |
|---|---|---|
| `TRADE_TRACKER_PORT` | `6313` | HTTP listen port. |
| `MYSQL_HOST` / `MYSQL_PORT` | `localhost` / `3306` | MySQL address. |
| `MYSQL_USER` / `MYSQL_PASSWORD` | `trading_ledger` / `password` | MySQL credentials. |
| `MYSQL_DATABASE` | `trading_ledger` | Schema name. |
| `LOG_LEVEL` | `INFO` | `DEBUG`, `INFO`, `WARN` or `ERROR`. |

Frontend (`frontend/.env.example`):

| Variable | Default | Description |
|---|---|---|
| `BACKEND_UPSTREAM` | `http://trade_tracker:6313/` | Backend URL nginx proxies `/api/*` to, with `/api` replaced by `/` (runtime). Keep the trailing slash. |
| `VITE_API_URL` | `/api` | API base URL baked into the build (relative, same origin). |
| `VITE_DEV_API_TARGET` | `http://localhost:6313` | Dev-server proxy target (strips `/api`). |

SDK: `LEDGER_URL` (required, e.g. `http://trade_tracker:6313`) and
`LEDGER_TIMEOUT` (default `5s` / `5.0`). See
[`sdk/python/README.md`](sdk/python/README.md).

## Running

```bash
# Backend (uses backend/.env if present)
make dev-backend

# Frontend dev server (proxies /api to localhost:6313, stripping /api)
make dev-frontend
```

Containers (one compose file at the repo root builds both services):

```bash
docker network create trading-net   # shared with MySQL
cp .env.example .env                # then edit MYSQL_* etc.
docker compose up -d --build        # starts backend + frontend
```

The frontend is published on host port 5173 (all interfaces, matching
`config_store`). The backend is not published to the host; it is reachable
only on `trading-net` as `trade_tracker:6313`. The backend image healthchecks
`GET /health`; the frontend nginx proxies `/api/*` to `BACKEND_UPSTREAM`,
stripping the `/api` prefix.

## Dashboard

- **Portfolio** (`/`) — totals for net liquidation, buying power, realized and
  unrealized PnL, plus an accounts table (status, net liq, buying power, PnL,
  open orders, positions, last snapshot).
- **Account detail** (`/accounts/:id`) — latest snapshot tiles, equity curve
  from `account_snapshots`, and positions, orders and fills tables.

## Testing

```bash
make test              # Go backend tests, frontend vitest, Python SDK tests
make test-integration  # starts MySQL test container, runs DB integration tests, tears down
make lint
```

## Operational Notes

- **No authentication:** the frontend is published on host port 5173 on all
  interfaces (matching `config_store`); restrict access with an upstream proxy
  or firewall. The backend is not published to the host and is only reachable
  on `trading-net`.
- **Backend rebuilds:** the Go binary is compiled into the image; rebuild
  (`docker compose up -d --build`) after code changes.
- **Not included (deferred by the architecture spec):** `/control/*/halt` and
  `/resume` proxies, auth tokens, Kafka producers/consumers, and the other
  infrastructure services (Config Manager, Market Data Service, Logger
  Service, Execution Workers, IBKR gateway).
