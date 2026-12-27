import unittest
from datetime import datetime, timedelta, timezone

from tracker import types
from tracker.types import (
    Entry,
    EntryRequest,
    EntryResponse,
    ExitRequest,
    ExitResponse,
    Tracker,
    TrackerUpsertRequest,
    UpdateLevelsRequest,
)


class TimestampTests(unittest.TestCase):
    def test_format_timestamp(self):
        utc = timezone.utc
        self.assertEqual(
            types.format_timestamp(datetime(2026, 12, 20, 19, 0, tzinfo=utc)),
            "2026-12-20T19:00:00Z",
        )
        self.assertEqual(
            types.format_timestamp(datetime(2026, 12, 20, 20, 0, tzinfo=timezone(timedelta(hours=1)))),
            "2026-12-20T19:00:00Z",
        )
        # Naive datetimes are treated as UTC.
        self.assertEqual(
            types.format_timestamp(datetime(2026, 12, 20, 19, 0)),
            "2026-12-20T19:00:00Z",
        )
        self.assertEqual(
            types.format_timestamp(datetime(2026, 12, 20, 19, 0, 0, 123000, tzinfo=utc)),
            "2026-12-20T19:00:00.123000Z",
        )
        self.assertEqual(types.format_timestamp("2026-12-20T19:00:00Z"), "2026-12-20T19:00:00Z")
        with self.assertRaises(TypeError):
            types.format_timestamp(123)

    def test_parse_timestamp(self):
        utc = timezone.utc
        expected = datetime(2026, 12, 20, 19, 0, tzinfo=utc)
        self.assertEqual(types.parse_timestamp("2026-12-20T19:00:00Z"), expected)
        self.assertEqual(types.parse_timestamp("2026-12-20T20:00:00+01:00"), expected)
        self.assertEqual(
            types.parse_timestamp("2026-12-20T19:00:00.123456789Z"),
            datetime(2026, 12, 20, 19, 0, 0, 123456, tzinfo=utc),
        )
        self.assertIsNone(types.parse_timestamp(None))
        self.assertIsNone(types.parse_timestamp(""))
        self.assertIsNone(types.parse_timestamp("not-a-time"))


class RequestSerializationTests(unittest.TestCase):
    def test_tracker_upsert_request_to_dict(self):
        req = TrackerUpsertRequest(
            mode="live",
            name="My Strategy",
            started_at=datetime(2026, 12, 20, 19, 0, tzinfo=timezone.utc),
            meta={"symbols": ["AAPL"]},
        )
        self.assertEqual(
            req.to_dict(),
            {
                "mode": "live",
                "name": "My Strategy",
                "started_at": "2026-12-20T19:00:00Z",
                "meta": {"symbols": ["AAPL"]},
            },
        )

        full = TrackerUpsertRequest(
            mode="backtest",
            name="BT",
            started_at="2026-12-01T00:00:00Z",
            strategy_name="strat_a",
            run_id="run-1",
            broker_account="U111111",
            base_currency="USD",
            ended_at=datetime(2026, 12, 20, 19, 0, tzinfo=timezone.utc),
            meta={},
        )
        self.assertEqual(
            full.to_dict(),
            {
                "mode": "backtest",
                "name": "BT",
                "started_at": "2026-12-01T00:00:00Z",
                "strategy_name": "strat_a",
                "run_id": "run-1",
                "broker_account": "U111111",
                "base_currency": "USD",
                "ended_at": "2026-12-20T19:00:00Z",
                "meta": {},
            },
        )

    def test_entry_request_to_dict(self):
        req = EntryRequest(
            symbol="AAPL",
            side="LONG",
            quantity=10,
            price=123.45,
            executed_at="2026-12-20T19:05:00Z",
            stop_loss=120.25,
            order_ref="order-1",
            external_id="fill-1",
            tags=["x"],
        )
        self.assertEqual(
            req.to_dict(),
            {
                "symbol": "AAPL",
                "side": "LONG",
                "quantity": 10,
                "price": 123.45,
                "executed_at": "2026-12-20T19:05:00Z",
                "stop_loss": 120.25,
                "order_ref": "order-1",
                "external_id": "fill-1",
                "tags": ["x"],
            },
        )
        # Zero commission and empty optional strings are omitted; tags=[] omitted.
        req2 = EntryRequest(
            symbol="MSFT",
            side="SHORT",
            quantity=1,
            price=2,
            executed_at="2026-12-20T19:05:00Z",
            tags=[],
        )
        self.assertEqual(
            req2.to_dict(),
            {
                "symbol": "MSFT",
                "side": "SHORT",
                "quantity": 1,
                "price": 2,
                "executed_at": "2026-12-20T19:05:00Z",
            },
        )

    def test_exit_request_and_update_levels_to_dict(self):
        exit_req = ExitRequest(
            quantity=10,
            price=130,
            executed_at="2026-12-20T19:10:00Z",
            symbol="AAPL",
            external_id="fill-2",
        )
        self.assertEqual(
            exit_req.to_dict(),
            {
                "quantity": 10,
                "price": 130,
                "executed_at": "2026-12-20T19:10:00Z",
                "external_id": "fill-2",
                "symbol": "AAPL",
            },
        )
        self.assertEqual(
            UpdateLevelsRequest(stop_loss=None, take_profit=140.0).to_dict(),
            {"stop_loss": None, "take_profit": 140.0},
        )
        self.assertEqual(
            UpdateLevelsRequest().to_dict(),
            {"stop_loss": None, "take_profit": None},
        )


class ResponseDecodingTests(unittest.TestCase):
    def test_tracker_from_dict(self):
        t = Tracker.from_dict(
            {
                "id": "trk-1",
                "key": "live-x",
                "mode": "live",
                "name": "My Strategy",
                "strategy_name": None,
                "notes": None,
                "tags": ["a", "b"],
                "meta": {"k": 1},
                "started_at": "2026-12-20T19:00:00Z",
                "ended_at": None,
                "created_at": "2026-12-20T19:00:00.123Z",
                "updated_at": "2026-12-20T19:00:01Z",
                "archived": True,
                "unknown_field": "ignored",
            }
        )
        self.assertEqual(t.id, "trk-1")
        self.assertEqual(t.strategy_name, "")
        self.assertEqual(t.notes, "")
        self.assertEqual(t.tags, ["a", "b"])
        self.assertEqual(t.meta, {"k": 1})
        self.assertEqual(t.started_at, datetime(2026, 12, 20, 19, 0, tzinfo=timezone.utc))
        self.assertIsNone(t.ended_at)
        self.assertEqual(t.created_at.microsecond, 123000)
        self.assertTrue(t.archived)

    def test_entry_response_from_dict(self):
        resp = EntryResponse.from_dict(
            {
                "id": "entry-1",
                "tracker_id": "trk-1",
                "symbol": "AAPL",
                "side": "LONG",
                "quantity": 10,
                "remaining_quantity": 10,
                "entry_price": 123.45,
                "entry_time": "2026-12-20T19:05:00Z",
                "commission": 1.5,
                "initial_sl": 120.25,
                "initial_tp": None,
                "current_sl": 120.25,
                "current_tp": None,
                "status": "OPEN",
                "planned_rr": 2.5,
                "tags": ["x"],
                "warnings": ["MISSING_TP"],
            }
        )
        self.assertIsInstance(resp, Entry)
        self.assertEqual(resp.id, "entry-1")
        self.assertEqual(resp.quantity, 10)
        self.assertEqual(resp.initial_sl, 120.25)
        self.assertIsNone(resp.initial_tp)
        self.assertIsNone(resp.current_tp)
        self.assertEqual(resp.planned_rr, 2.5)
        self.assertEqual(resp.warnings, ["MISSING_TP"])
        self.assertEqual(resp.entry_time, datetime(2026, 12, 20, 19, 5, tzinfo=timezone.utc))

    def test_exit_response_from_dict(self):
        resp = ExitResponse.from_dict(
            {
                "allocations": [
                    {
                        "id": "exit-1",
                        "entry_id": "entry-1",
                        "quantity": 10,
                        "price": 130,
                        "exit_time": "2026-12-20T19:10:00Z",
                        "commission": 0.5,
                        "reason": "TP",
                        "reason_source": "INFERRED",
                        "realized_pnl": 65.5,
                        "realized_r": None,
                    }
                ],
                "created": True,
            }
        )
        self.assertTrue(resp.created)
        self.assertEqual(len(resp.allocations), 1)
        alloc = resp.allocations[0]
        self.assertEqual(alloc.id, "exit-1")
        self.assertEqual(alloc.price, 130)
        self.assertEqual(alloc.commission, 0.5)
        self.assertEqual(alloc.reason, "TP")
        self.assertEqual(alloc.realized_pnl, 65.5)
        self.assertIsNone(alloc.realized_r)


if __name__ == "__main__":
    unittest.main()
