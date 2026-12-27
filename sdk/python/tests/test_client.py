import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from tracker import APIError, Client


class _Handler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def _handle(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        server = self.server
        with server.lock:
            parsed = json.loads(raw.decode("utf-8")) if raw else None
            server.requests.append(
                {
                    "method": self.command,
                    "path": self.path,
                    "headers": {k.lower(): v for k, v in self.headers.items()},
                    "json": parsed,
                }
            )
            behavior = server.responses.pop(0) if server.responses else {"status": 200, "body": {}}
        status = behavior.get("status", 200)
        body = behavior.get("body", {})
        payload = body.encode("utf-8") if isinstance(body, str) else json.dumps(body).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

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


class ClientTests(unittest.TestCase):
    def setUp(self):
        self.server = _TestServer()
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.base_url = "http://127.0.0.1:%d" % self.server.server_address[1]

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2.0)

    def client(self, **kwargs):
        return Client(self.base_url, **kwargs)

    def requests(self):
        with self.server.lock:
            return list(self.server.requests)

    def test_record_order_and_callback_payload(self):
        self.server.responses.append(
            {
                "status": 201,
                "body": {
                    "client_order_id": "stratA-20261222-001",
                    "account_id": "U111111",
                    "strategy_id": "strat_a",
                    "symbol": "AAPL",
                    "side": "BUY",
                    "status": "PENDING",
                },
            }
        )
        order = {
            "client_order_id": "stratA-20261222-001",
            "account_id": "U111111",
            "strategy_id": "strat_a",
            "symbol": "AAPL",
            "side": "BUY",
            "order_type": "LIMIT",
            "qty": 50,
            "limit_price": 248.40,
            "tif": "DAY",
        }
        resp = self.client().record_order(order)
        self.assertEqual(resp["client_order_id"], "stratA-20261222-001")
        self.assertEqual(resp["status"], "PENDING")
        req = self.requests()[0]
        self.assertEqual(req["method"], "POST")
        self.assertEqual(req["path"], "/ledger/orders")
        self.assertEqual(req["headers"]["content-type"], "application/json")
        self.assertEqual(req["headers"]["accept"], "application/json")
        self.assertEqual(req["json"], order)

    def test_record_fill(self):
        self.server.responses.append({"status": 201, "body": {"exec_id": "exec-1"}})
        fill = {
            "exec_id": "exec-1",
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
        resp = self.client().record_fill(fill)
        self.assertEqual(resp["exec_id"], "exec-1")
        req = self.requests()[0]
        self.assertEqual(req["method"], "POST")
        self.assertEqual(req["path"], "/ledger/fills")
        self.assertEqual(req["json"], fill)

    def test_sync_positions(self):
        self.server.responses.append(
            {"status": 200, "body": {"account_id": "U111111", "synced": 1, "removed": 0}}
        )
        positions = [
            {
                "symbol": "AAPL",
                "qty": 50,
                "avg_cost": 248.4,
                "market_price": 250.0,
                "unrealized_pnl": 80.0,
            }
        ]
        resp = self.client().sync_positions("U111111", positions)
        self.assertEqual(resp["synced"], 1)
        req = self.requests()[0]
        self.assertEqual(req["method"], "POST")
        self.assertEqual(req["path"], "/ledger/positions/sync")
        self.assertEqual(req["json"], {"account_id": "U111111", "positions": positions})

    def test_record_snapshot(self):
        self.server.responses.append({"status": 201, "body": {"id": "snap-1"}})
        snapshot = {
            "account_id": "U111111",
            "net_liq": 100000,
            "buying_power": 50000,
            "realized_pnl": 100,
            "unrealized_pnl": 25,
            "captured_at": "2026-12-22T21:00:00Z",
        }
        resp = self.client().record_snapshot(snapshot)
        self.assertEqual(resp["id"], "snap-1")
        req = self.requests()[0]
        self.assertEqual(req["method"], "POST")
        self.assertEqual(req["path"], "/ledger/snapshots")
        self.assertEqual(req["json"], snapshot)

    def test_read_endpoints(self):
        self.server.responses.extend(
            [
                {"body": {"status": "ready"}},
                {"body": {"accounts": [], "totals": {}}},
                {"body": {"account_id": "U 111", "snapshots": [], "orders": [], "fills": [], "positions": []}},
            ]
        )
        client = self.client()
        self.assertEqual(client.health()["status"], "ready")
        self.assertEqual(client.portfolio_summary(), {"accounts": [], "totals": {}})
        detail = client.account_detail("U 111")
        self.assertEqual(detail["account_id"], "U 111")
        reqs = self.requests()
        self.assertEqual([r["method"] for r in reqs], ["GET", "GET", "GET"])
        self.assertEqual(
            [r["path"] for r in reqs],
            ["/health", "/ledger/portfolio/summary", "/ledger/accounts/U%20111/detail"],
        )

    def test_api_error(self):
        self.server.responses.append(
            {"status": 409, "body": {"error": "order_conflict", "message": "different qty"}}
        )
        with self.assertRaises(APIError) as ctx:
            self.client().record_order({"client_order_id": "c1"})
        self.assertEqual(ctx.exception.status_code, 409)
        self.assertIn("order_conflict", ctx.exception.body)

    def test_from_env_and_validation(self):
        self.server.responses.extend(
            [{"body": {"status": "ready"}}, {"body": {"status": "ready"}}]
        )
        client = Client.from_env({"LEDGER_URL": self.base_url + "/", "LEDGER_TIMEOUT": "500ms"})
        self.assertEqual(client.health()["status"], "ready")
        client2 = Client.from_env({"LEDGER_URL": self.base_url, "LEDGER_TIMEOUT": "2.5"})
        self.assertEqual(client2.health()["status"], "ready")
        with self.assertRaises(ValueError):
            Client("")
        with self.assertRaises(ValueError):
            Client.from_env({})
        with self.assertRaises(ValueError):
            Client.from_env(
                {"LEDGER_URL": self.base_url, "LEDGER_TIMEOUT": "not-a-duration"}
            )
        with self.assertRaises(ValueError):
            self.client().account_detail("  ")
        with self.assertRaises(ValueError):
            self.client().sync_positions("", [])
        self.assertEqual(len(self.requests()), 2)


if __name__ == "__main__":
    unittest.main()
