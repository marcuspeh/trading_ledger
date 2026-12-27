import json
import logging
import threading
import time
import unittest
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import tracker
from tracker import (
    APIError,
    Client,
    ClosedError,
    Config,
    Entry,
    EntryRequest,
    EntryResponse,
    ExitRequest,
    ExitResponse,
    QueueFullError,
    Tracker,
    TrackerUpsertRequest,
)


class _Handler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def _handle(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        server = self.server
        with server.lock:
            parsed = None
            if raw:
                try:
                    parsed = json.loads(raw.decode("utf-8"))
                except Exception:
                    parsed = None
            record = {
                "method": self.command,
                "path": self.path,
                "headers": {k.lower(): v for k, v in self.headers.items()},
                "body": raw,
                "json": parsed,
            }
            server.requests.append(record)
            if server.responses:
                behavior = server.responses.pop(0)
            else:
                behavior = {"status": 200, "body": {}}
            on_request = server.on_request
        if on_request is not None:
            on_request(record)
        delay = behavior.get("delay", 0)
        if delay:
            time.sleep(delay)
        if behavior.get("close"):
            self.close_connection = True
            try:
                self.connection.close()
            except OSError:
                pass
            return
        status = behavior.get("status", 200)
        body = behavior.get("body", {})
        if isinstance(body, (bytes, bytearray)):
            payload = bytes(body)
        elif isinstance(body, str):
            payload = body.encode("utf-8")
        else:
            payload = json.dumps(body).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        try:
            self.wfile.write(payload)
        except (BrokenPipeError, ConnectionResetError):
            pass

    do_GET = _handle
    do_POST = _handle
    do_PUT = _handle
    do_PATCH = _handle
    do_DELETE = _handle


class _TestServer(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self):
        ThreadingHTTPServer.__init__(self, ("127.0.0.1", 0), _Handler)
        self.lock = threading.Lock()
        self.requests = []
        self.responses = []
        self.on_request = None


class _Recorder:
    def __init__(self):
        self._cond = threading.Condition()
        self._calls = []

    def callback(self, resp, err):
        with self._cond:
            self._calls.append((resp, err))
            self._cond.notify_all()

    def wait(self, count=1, timeout=3.0):
        with self._cond:
            ok = self._cond.wait_for(lambda: len(self._calls) >= count, timeout)
            if not ok:
                raise AssertionError("timed out waiting for %d callbacks; got %d" % (count, len(self._calls)))
            return list(self._calls)


def _tracker_body(tracker_id="trk-1", key="live-my-strategy"):
    return {
        "id": tracker_id,
        "key": key,
        "mode": "live",
        "name": "My Strategy",
        "strategy_name": "strat_a",
        "run_id": "run-1",
        "broker_account": "U111111",
        "base_currency": "USD",
        "started_at": "2026-12-20T19:00:00Z",
        "ended_at": None,
        "meta": {"symbols": ["AAPL"]},
        "notes": None,
        "tags": ["a"],
        "archived": False,
        "created_at": "2026-12-20T19:00:00.123Z",
        "updated_at": "2026-12-20T19:00:00Z",
    }


def _entry_body(entry_id="entry-1", external_id="fill-1"):
    return {
        "id": entry_id,
        "tracker_id": "trk-1",
        "external_id": external_id,
        "order_ref": "order-1",
        "symbol": "AAPL",
        "side": "LONG",
        "quantity": 10,
        "remaining_quantity": 10,
        "entry_price": 123.45,
        "entry_time": "2026-12-20T19:05:00Z",
        "commission": 1.5,
        "initial_sl": 120.25,
        "initial_tp": 140.0,
        "current_sl": 120.25,
        "current_tp": 140.0,
        "status": "OPEN",
        "source": "live",
        "notes": "",
        "tags": ["x"],
        "planned_rr": 2.5,
        "created_at": "2026-12-20T19:05:00Z",
        "updated_at": "2026-12-20T19:05:00Z",
        "warnings": ["MISSING_TP"],
    }


def _exit_body():
    return {
        "allocations": [
            {
                "id": "exit-1",
                "tracker_id": "trk-1",
                "entry_id": "entry-1",
                "external_id": "fill-2",
                "quantity": 10,
                "price": 130,
                "exit_time": "2026-12-20T19:10:00Z",
                "commission": 0.5,
                "reason": "TP",
                "reason_source": "INFERRED",
                "source": "live",
                "realized_pnl": 65.5,
                "realized_r": 2.5,
                "notes": "",
                "created_at": "2026-12-20T19:10:00Z",
                "updated_at": "2026-12-20T19:10:00Z",
            }
        ],
        "created": True,
    }


def _upsert_req():
    return TrackerUpsertRequest(
        mode="live",
        name="My Strategy",
        started_at=datetime(2026, 12, 20, 19, 0, tzinfo=timezone.utc),
        meta={"symbols": ["AAPL"]},
    )


def _entry_req(external_id="fill-1"):
    return EntryRequest(
        symbol="AAPL",
        side="LONG",
        quantity=10,
        price=123.45,
        executed_at=datetime(2026, 12, 20, 19, 5, tzinfo=timezone.utc),
        commission=1.5,
        stop_loss=120.25,
        take_profit=140.0,
        order_ref="order-1",
        external_id=external_id,
        tags=["tag"],
    )


class ClientTestCase(unittest.TestCase):
    def setUp(self):
        self.server = _TestServer()
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.base_url = "http://127.0.0.1:%d" % self.server.server_address[1]
        self.logger = logging.getLogger("tracker-test-" + self.id())
        self.logger.addHandler(logging.NullHandler())
        self.logger.propagate = False

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2.0)

    def make_client(self, **overrides):
        fields = dict(
            base_url=self.base_url,
            timeout=2.0,
            retry_base=0.005,
            retry_max=0.02,
            logger=self.logger,
        )
        fields.update(overrides)
        client = Client(Config(**fields))
        self.addCleanup(client.close, 0.5)
        return client

    def requests_snapshot(self):
        with self.server.lock:
            return list(self.server.requests)


class RequestTests(ClientTestCase):
    def test_upsert_tracker(self):
        self.server.responses.append({"body": _tracker_body(key="live/my strat")})
        client = self.make_client(key="secret")
        rec = _Recorder()
        client.upsert_tracker("live/my strat", _upsert_req(), rec.callback)
        calls = rec.wait(1)
        resp, err = calls[0]
        self.assertIsNone(err)
        self.assertIsInstance(resp, Tracker)
        self.assertEqual(resp.id, "trk-1")
        self.assertEqual(resp.started_at, datetime(2026, 12, 20, 19, 0, tzinfo=timezone.utc))
        self.assertEqual(resp.created_at.microsecond, 123000)
        self.assertEqual(resp.notes, "")
        self.assertTrue(client.enabled)

        reqs = self.requests_snapshot()
        self.assertEqual(len(reqs), 1)
        self.assertEqual(reqs[0]["method"], "PUT")
        self.assertEqual(reqs[0]["path"], "/api/v1/trackers/live%2Fmy%20strat")
        self.assertEqual(reqs[0]["headers"]["x-actor"], "framework")
        self.assertEqual(reqs[0]["headers"]["x-api-key"], "secret")
        self.assertEqual(reqs[0]["headers"]["content-type"], "application/json")
        self.assertEqual(
            reqs[0]["json"],
            {
                "mode": "live",
                "name": "My Strategy",
                "started_at": "2026-12-20T19:00:00Z",
                "meta": {"symbols": ["AAPL"]},
            },
        )

    def test_create_entry_exit_update_levels_and_list_open_entries(self):
        self.server.responses.extend(
            [
                {"body": _entry_body()},
                {"body": _exit_body()},
                {"body": {"id": "entry-1", "current_sl": 120.25, "current_tp": None, "warnings": []}},
                {"body": {"entries": [_entry_body()]}},
            ]
        )
        client = self.make_client()

        entry_rec = _Recorder()
        client.create_entry("trk-1", _entry_req(), entry_rec.callback)
        resp, err = entry_rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertIsInstance(resp, EntryResponse)
        self.assertIsInstance(resp, Entry)
        self.assertEqual(resp.id, "entry-1")
        self.assertEqual(resp.warnings, ["MISSING_TP"])
        self.assertEqual(resp.current_sl, 120.25)
        self.assertEqual(resp.current_tp, 140.0)
        body = self.requests_snapshot()[0]["json"]
        self.assertEqual(body["external_id"], "fill-1")
        self.assertEqual(body["stop_loss"], 120.25)
        self.assertEqual(body["commission"], 1.5)
        self.assertEqual(body["tags"], ["tag"])
        self.assertNotIn("notes", body)

        exit_rec = _Recorder()
        client.create_exit(
            "trk-1",
            ExitRequest(
                quantity=10,
                price=130,
                executed_at=datetime(2026, 12, 20, 19, 10, tzinfo=timezone.utc),
                external_id="fill-2",
                order_ref="order-1",
                symbol="AAPL",
            ),
            exit_rec.callback,
        )
        resp, err = exit_rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertIsInstance(resp, ExitResponse)
        self.assertTrue(resp.created)
        self.assertEqual(len(resp.allocations), 1)
        self.assertEqual(resp.allocations[0].id, "exit-1")
        self.assertEqual(resp.allocations[0].price, 130)
        self.assertEqual(resp.allocations[0].commission, 0.5)
        self.assertEqual(resp.allocations[0].realized_r, 2.5)
        exit_body = self.requests_snapshot()[1]["json"]
        self.assertNotIn("reason", exit_body)
        self.assertNotIn("commission", exit_body)

        levels_rec = _Recorder()
        client.update_levels("entry-1", 120.25, None, levels_rec.callback)
        resp, err = levels_rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertEqual(resp.id, "entry-1")
        self.assertEqual(resp.current_sl, 120.25)
        self.assertIsNone(resp.current_tp)
        self.assertEqual(resp.warnings, [])
        level_req = self.requests_snapshot()[2]
        self.assertEqual(level_req["method"], "PATCH")
        self.assertEqual(level_req["path"], "/api/v1/entries/entry-1")
        self.assertEqual(level_req["json"], {"stop_loss": 120.25, "take_profit": None})

        entries = client.list_open_entries("trk-1")
        self.assertEqual(len(entries), 1)
        self.assertIsInstance(entries[0], Entry)
        self.assertEqual(entries[0].id, "entry-1")
        list_req = self.requests_snapshot()[3]
        self.assertEqual(list_req["method"], "GET")
        self.assertEqual(
            list_req["path"],
            "/api/v1/trackers/trk-1/entries?status=OPEN%2CPARTIALLY_CLOSED",
        )

    def test_serialization_failure_runs_callback_synchronously(self):
        client = self.make_client()
        rec = _Recorder()
        bad_req = TrackerUpsertRequest(mode="live", name="x", started_at=123)
        client.upsert_tracker("k", bad_req, rec.callback)
        calls = rec.wait(1, timeout=0.2)
        resp, err = calls[0]
        self.assertIsInstance(resp, Tracker)
        self.assertEqual(resp.id, "")
        self.assertIsInstance(err, TypeError)
        self.assertEqual(self.requests_snapshot(), [])


class RetryTests(ClientTestCase):
    def test_retry_on_5xx_then_success(self):
        self.server.responses.extend(
            [
                {"status": 500, "body": {"error": "boom"}},
                {"body": _tracker_body()},
            ]
        )
        client = self.make_client()
        rec = _Recorder()
        client.upsert_tracker("k", _upsert_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertEqual(resp.id, "trk-1")
        reqs = self.requests_snapshot()
        self.assertEqual(len(reqs), 2)
        self.assertEqual(reqs[0]["body"], reqs[1]["body"])
        self.assertEqual(reqs[0]["path"], reqs[1]["path"])

    def test_permanent_4xx_is_not_retried(self):
        self.server.responses.append({"status": 409, "body": {"error": "idempotency_conflict"}})
        client = self.make_client()
        rec = _Recorder()
        client.create_entry("trk-1", _entry_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsInstance(resp, EntryResponse)
        self.assertEqual(resp.id, "")
        self.assertIsInstance(err, APIError)
        self.assertEqual(err.status_code, 409)
        self.assertIn("idempotency_conflict", err.body)
        self.assertEqual(len(self.requests_snapshot()), 1)

    def test_retry_exhaustion(self):
        self.server.responses.extend(
            [
                {"status": 500, "body": {"error": "a"}},
                {"status": 500, "body": {"error": "b"}},
                {"status": 500, "body": {"error": "c"}},
            ]
        )
        client = self.make_client(max_attempts=3)
        rec = _Recorder()
        client.create_entry("trk-1", _entry_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsInstance(resp, EntryResponse)
        self.assertIsInstance(err, APIError)
        self.assertEqual(err.status_code, 500)
        self.assertEqual(len(self.requests_snapshot()), 3)

    def test_decode_error_is_not_retried(self):
        self.server.responses.append({"body": "not-json{"})
        client = self.make_client(max_attempts=3)
        rec = _Recorder()
        client.create_entry("trk-1", _entry_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsInstance(resp, EntryResponse)
        self.assertIsNotNone(err)
        self.assertNotIsInstance(err, APIError)
        self.assertEqual(len(self.requests_snapshot()), 1)

    def test_connection_close_is_retried(self):
        self.server.responses.extend(
            [
                {"close": True},
                {"body": _tracker_body()},
            ]
        )
        client = self.make_client()
        rec = _Recorder()
        client.upsert_tracker("k", _upsert_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertEqual(resp.id, "trk-1")
        self.assertEqual(len(self.requests_snapshot()), 2)

    def test_retry_preserves_fifo_order(self):
        self.server.responses.extend(
            [
                {"status": 500, "body": {"error": "once"}},
                {"body": _entry_body("entry-1", "fill-1")},
                {"body": _entry_body("entry-2", "fill-2")},
            ]
        )
        client = self.make_client()
        rec = _Recorder()
        client.create_entry("trk-1", _entry_req("fill-1"), rec.callback)
        client.create_entry("trk-1", _entry_req("fill-2"), rec.callback)
        calls = rec.wait(2)
        self.assertEqual(calls[0][0].id, "entry-1")
        self.assertEqual(calls[1][0].id, "entry-2")
        ext_ids = [r["json"]["external_id"] for r in self.requests_snapshot()]
        self.assertEqual(ext_ids, ["fill-1", "fill-1", "fill-2"])


class QueueAndShutdownTests(ClientTestCase):
    def test_queue_full_drops_synchronously(self):
        self.server.responses.extend(
            [
                {"delay": 0.25, "body": _tracker_body("trk-1", "k1")},
                {"body": _tracker_body("trk-2", "k2")},
            ]
        )
        request_seen = threading.Event()
        self.server.on_request = lambda record: request_seen.set()
        client = self.make_client(queue_size=1, max_attempts=1)

        rec1 = _Recorder()
        client.upsert_tracker("k1", _upsert_req(), rec1.callback)
        self.assertTrue(request_seen.wait(2.0), "worker never started the first request")

        rec2 = _Recorder()
        client.upsert_tracker("k2", _upsert_req(), rec2.callback)

        rec3 = _Recorder()
        client.upsert_tracker("k3", _upsert_req(), rec3.callback)
        # The queue-full callback runs synchronously on the calling thread.
        calls3 = rec3.wait(1, timeout=0.2)
        self.assertIsInstance(calls3[0][0], Tracker)
        self.assertEqual(calls3[0][0].id, "")
        self.assertIsInstance(calls3[0][1], QueueFullError)

        self.assertIsNone(rec1.wait(1, timeout=3.0)[0][1])
        self.assertIsNone(rec2.wait(1, timeout=3.0)[0][1])
        keys = [r["json"].get("name") for r in self.requests_snapshot()]
        self.assertEqual(len(keys), 2)

    def test_shutdown_drains_and_rejects_after_close(self):
        self.server.responses.extend(
            [
                {"body": _tracker_body("trk-1", "k1")},
                {"body": _tracker_body("trk-2", "k2")},
            ]
        )
        client = self.make_client()
        rec = _Recorder()
        client.upsert_tracker("k1", _upsert_req(), rec.callback)
        client.upsert_tracker("k2", _upsert_req(), rec.callback)
        self.assertTrue(client.close(timeout=2.0))
        calls = rec.wait(2, timeout=0.2)
        self.assertIsNone(calls[0][1])
        self.assertIsNone(calls[1][1])
        self.assertFalse(client.enabled)
        self.assertEqual(len(self.requests_snapshot()), 2)

        late = _Recorder()
        client.upsert_tracker("late", _upsert_req(), late.callback)
        calls = late.wait(1, timeout=0.2)
        self.assertIsInstance(calls[0][1], ClosedError)
        self.assertEqual(len(self.requests_snapshot()), 2)
        # Closing again is harmless.
        self.assertTrue(client.close(timeout=0.1))


class EnvAndDisabledTests(ClientTestCase):
    def test_disabled_client_is_noop(self):
        client = Client.from_env({"TRACKER_URL": ""})
        self.assertFalse(client.enabled)
        calls = []
        client.upsert_tracker("k", _upsert_req(), lambda resp, err: calls.append((resp, err)))
        self.assertEqual(calls, [])
        self.assertEqual(client.list_open_entries("trk-1"), [])
        self.assertTrue(client.close())

    def test_from_env_reads_url_key_and_timeout(self):
        self.server.responses.append({"body": _tracker_body()})
        client = Client.from_env(
            {
                "TRACKER_URL": self.base_url + "/",
                "TRACKER_KEY": " envkey ",
                "TRACKER_TIMEOUT": "500ms",
            }
        )
        self.addCleanup(client.close, 0.5)
        self.assertTrue(client.enabled)
        rec = _Recorder()
        client.upsert_tracker("k", _upsert_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertEqual(resp.id, "trk-1")
        req = self.requests_snapshot()[0]
        self.assertEqual(req["headers"]["x-api-key"], "envkey")
        self.assertEqual(req["headers"]["x-actor"], "framework")

    def test_from_env_invalid_timeout_falls_back(self):
        self.server.responses.append({"body": _tracker_body()})
        client = Client.from_env(
            {"TRACKER_URL": self.base_url, "TRACKER_TIMEOUT": "not-a-duration"}
        )
        self.addCleanup(client.close, 0.5)
        rec = _Recorder()
        client.upsert_tracker("k", _upsert_req(), rec.callback)
        resp, err = rec.wait(1)[0]
        self.assertIsNone(err)
        self.assertEqual(resp.id, "trk-1")


if __name__ == "__main__":
    unittest.main()
