# trade_tracker Python SDK

Plain HTTP client for the `trade_tracker` API. Standard library only — it
defines its own wire types and has no third-party dependencies. Mirrors the Go
SDK in [`sdk/go`](../go/README.md).

## Install

```bash
pip install ./sdk/python
# or, without installing:
PYTHONPATH=sdk/python python your_script.py
```

Requires Python 3.9+.

## Quick start

```python
from datetime import datetime, timezone

import tracker

client = tracker.Client.from_env()
try:
    # PUT /api/v1/trackers/{key}
    client.upsert_tracker(
        "live-my-strategy",
        tracker.TrackerUpsertRequest(
            mode="live",
            name="My Strategy",
            started_at=datetime.now(timezone.utc),
            meta={"symbols": ["AAPL", "MSFT"]},
        ),
    )

    # Seed open positions at startup (synchronous).
    open_entries = client.list_open_entries("tracker-id")

    # POST /api/v1/trackers/{id}/entries — captures the server entry id.
    def on_entry(resp: tracker.EntryResponse, err):
        if err is not None:
            return
        print("entry", resp.id, "warnings", resp.warnings)
        # remember order_ref -> resp.id for later update_levels

    client.create_entry(
        "tracker-id",
        tracker.EntryRequest(
            symbol="AAPL",
            side="LONG",
            quantity=10,
            price=123.45,
            executed_at=datetime.now(timezone.utc),
            stop_loss=120.25,
            take_profit=140.0,
            order_ref="order-1",
            external_id="fill-1",
        ),
        on_entry,
    )

    # POST /api/v1/trackers/{id}/exits
    client.create_exit(
        "tracker-id",
        tracker.ExitRequest(
            quantity=10,
            price=130,
            executed_at=datetime.now(timezone.utc),
            order_ref="order-1",
            symbol="AAPL",
            external_id="fill-2",
            # reason omitted for bracket exit legs; send "MANUAL" for plain exits.
        ),
    )

    # PATCH /api/v1/entries/{id} — set current levels (None clears that level).
    client.update_levels("entry-id", 120.25, 140.0)
finally:
    client.close()
```

## Configuration

Environment variables (read by `Client.from_env()`):

| Variable | Default | Meaning |
|---|---|---|
| `TRACKER_URL` | empty (disabled) | Tracker service root, e.g. `http://trade_tracker:8000`. Empty disables the client. |
| `TRACKER_KEY` | empty | Optional key sent as `X-API-Key` on every request. The current API has no authentication and ignores it; reserved for future use. |
| `TRACKER_TIMEOUT` | `5s` | Per-HTTP-request timeout (Go duration syntax such as `2s` or `500ms`, or plain seconds). |

`Client(Config(...))` accepts the same settings plus operational knobs (zero or
empty values select the defaults):

| `Config` field | Default | Meaning |
|---|---|---|
| `base_url` | empty (disabled) | Tracker service root. Empty = disabled no-op client; no worker thread is started. |
| `key` | empty | Sent as `X-API-Key` when non-empty. |
| `timeout` | `5.0` | Per-request timeout in seconds (every attempt and `list_open_entries`). |
| `actor` | `framework` | Sent as `X-Actor` (`api`, `ui` or `framework`). |
| `queue_size` | `1024` | Async queue capacity. |
| `max_attempts` | `10` | Total attempts per event, including the first. |
| `retry_base` | `1.0` | Delay in seconds before the first retry; doubles each retry. |
| `retry_max` | `60.0` | Cap on retry delay in seconds. |
| `logger` | `logging.getLogger("tracker")` | Receives queue-full, retry and drop logs. |

Every request sends `Content-Type: application/json`, `Accept:
application/json`, and `X-Actor` (plus `X-API-Key` when `key` is set).

## Async delivery semantics

`upsert_tracker`, `create_entry`, `create_exit` and `update_levels` enqueue an
event and return without blocking the caller. A single worker thread processes
events in FIFO submit order (entry → exits → level updates), retrying the same
event head-of-line before moving on so submit order is preserved.

- **Retries:** exponential backoff `retry_base` doubling up to `retry_max`
  (default 1s → 60s), up to `max_attempts` attempts (default 10).
- **Retryable:** network/transport errors, HTTP 408, 429 and 5xx.
- **Not retried:** other 4xx (including 409 `external_id` mismatch or
  soft-deleted record), malformed 2xx response bodies, local request errors
  (e.g. malformed `TRACKER_URL` or a non-serializable payload) — dropped after
  one attempt.
- **Failure handling:** after a permanent failure or exhausted retries the
  event is logged at error level (including the `external_id`, or tracker key /
  entry id for events without one) and dropped. Errors are never raised to the
  caller and never block trading.
- **Full buffer:** if the queue is full the event is logged at error level with
  its `external_id` and dropped immediately; the caller never blocks.
- **Callbacks:** the optional `on_done(resp, err)` callback is invoked exactly
  once with either the parsed response (`err is None`) or an error (`APIError`
  for HTTP failures, `QueueFullError`, `ClosedError`). When the event completes
  it runs on the worker thread; when dropped before queueing (queue full,
  client closed, payload serialization failure) it runs synchronously on the
  calling thread. On a disabled client callbacks are never invoked. Keep
  callbacks fast and non-blocking, and never call `close`/`shutdown` from a
  worker callback.
- **Disabled client** (`base_url` / `TRACKER_URL` empty): all async methods are
  no-ops and `list_open_entries` returns `[]`; no worker thread is started and
  no network calls are made.

### Idempotency and dedupe

The SDK never changes an event's payload between retry attempts. Set
`external_id` from the fill identity on entries and exits:

- `create_entry` / `create_exit`: the server deduplicates by
  `(tracker, external_id)`. Retrying after a lost response returns the existing
  record (`200`, same ids) rather than creating a duplicate. Reusing an
  `external_id` with different economic fields, or one belonging to a
  soft-deleted record, returns `409` — the SDK logs and drops it without
  retrying.
- `upsert_tracker` is naturally idempotent, but `PUT /trackers/{key}` overwrites
  all framework-owned fields with the payload (only user-owned `notes`, `tags`,
  `archived` are preserved). Always send the complete `TrackerUpsertRequest`.
- `update_levels` always sends both `stop_loss` and `take_profit`; `None`
  encodes as JSON `null` (clears that level). The server only appends SL/TP
  history when a level changes, so retries are idempotent.

### Shutdown

- `shutdown(timeout=None)` stops accepting new events, drains queued events
  with normal retry behavior, and waits for the worker thread. With a timeout,
  events still queued when it expires are dropped (callbacks receive
  `ClosedError`), pending retries are canceled, and `False` is returned.
- `close(timeout=5.0)` calls `shutdown` with a timeout.
- Events submitted after shutdown are dropped and reported to their callbacks
  with `ClosedError`.

## Methods

| Method | Request | Delivery | API |
|---|---|---|---|
| `upsert_tracker(key, req, on_done=None)` | `TrackerUpsertRequest` | async | `PUT /api/v1/trackers/{key}` |
| `create_entry(tracker_id, req, on_done=None)` | `EntryRequest` | async | `POST /api/v1/trackers/{id}/entries` |
| `create_exit(tracker_id, req, on_done=None)` | `ExitRequest` | async | `POST /api/v1/trackers/{id}/exits` |
| `update_levels(entry_id, stop_loss, take_profit, on_done=None)` | levels | async | `PATCH /api/v1/entries/{id}` |
| `list_open_entries(tracker_id)` | — | sync | `GET /api/v1/trackers/{id}/entries?status=OPEN,PARTIALLY_CLOSED` |
| `enabled` (property) | — | — | whether the client is enabled and not shut down |

### Types and decimals

All types are dataclasses matching the API wire field names (`TrackerUpsertRequest`,
`Tracker`, `EntryRequest`, `Entry`, `EntryResponse`, `ExitRequest`, `Exit`,
`ExitResponse`, `UpdateLevelsRequest`). `EntryResponse` subclasses `Entry` and
flattens the response, adding `warnings`.

Decimal fields are `float`: requests encode JSON numbers and responses decode
the server's JSON numbers (6 decimal places for money, 12 for returns). As with
the Go SDK, typical prices/quantities round-trip exactly through `float64`, but
values needing more than ~15 significant digits cannot be represented exactly.
Nullable levels and returns are `Optional[float]` (`None` = unset/null).
Timestamps accept `datetime` (naive treated as UTC) or RFC3339 strings on
requests, and are returned as UTC `datetime` on responses.

## Tests

```bash
cd sdk/python && python3 -m unittest discover -s tests -v
```
