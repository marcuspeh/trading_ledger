"""Synchronous HTTP client for the ledger API.

Standard library only -- no third-party dependencies. Requests are sent
directly and failures raise (``APIError`` for non-2xx HTTP responses, or the
underlying ``urllib`` error for network failures), so callers such as the
Execution Worker can implement fail-closed order recording and durable fill
retry/dead-letter handling.
"""

import json
import logging
import os
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Dict, List, Mapping, Optional

from .errors import APIError

_DEFAULT_TIMEOUT = 5.0
_MAX_RESPONSE_BYTES = 4 * 1024 * 1024
_MAX_ERROR_BODY_CHARS = 512


def _truncate(text: str, limit: int) -> str:
    if len(text) <= limit:
        return text
    return text[:limit] + "..."


class Client:
    """Client for the Ledger & Control Plane API.

    ``base_url`` is required (e.g. ``http://ledger:8000``); an empty value
    raises ``ValueError`` rather than silently dropping requests.
    """

    def __init__(self, base_url: str, timeout: float = _DEFAULT_TIMEOUT) -> None:
        url = (base_url or "").strip().rstrip("/")
        if not url:
            raise ValueError("base_url is required")
        self._base_url = url
        self._timeout = timeout if timeout and timeout > 0 else _DEFAULT_TIMEOUT

    @classmethod
    def from_env(cls, environ: Optional[Mapping[str, str]] = None) -> "Client":
        """Build a client from LEDGER_URL and LEDGER_TIMEOUT (seconds)."""
        env = os.environ if environ is None else environ
        timeout = _DEFAULT_TIMEOUT
        raw = env.get("LEDGER_TIMEOUT", "").strip()
        if raw:
            try:
                value = float(raw)
                if value <= 0:
                    raise ValueError("must be positive")
                timeout = value
            except ValueError:
                logging.getLogger("ledger").warning(
                    "ledger sdk: invalid LEDGER_TIMEOUT; using default: value=%s default=%ss",
                    raw,
                    _DEFAULT_TIMEOUT,
                )
        return cls(env.get("LEDGER_URL", ""), timeout)

    # --- write endpoints ---

    def record_order(self, order: Mapping[str, Any]) -> Dict[str, Any]:
        """POST /ledger/orders (idempotent on client_order_id)."""
        return self._request("POST", "/ledger/orders", dict(order))

    def record_fill(self, fill: Mapping[str, Any]) -> Dict[str, Any]:
        """POST /ledger/fills (idempotent on exec_id)."""
        return self._request("POST", "/ledger/fills", dict(fill))

    def sync_positions(
        self, account_id: str, positions: List[Mapping[str, Any]]
    ) -> Dict[str, Any]:
        """POST /ledger/positions/sync (replaces the account's positions)."""
        return self._request(
            "POST",
            "/ledger/positions/sync",
            {"account_id": account_id, "positions": list(positions)},
        )

    def record_snapshot(self, snapshot: Mapping[str, Any]) -> Dict[str, Any]:
        """POST /ledger/snapshots."""
        return self._request("POST", "/ledger/snapshots", dict(snapshot))

    # --- read endpoints ---

    def health(self) -> Dict[str, Any]:
        """GET /health."""
        return self._request("GET", "/health")

    def portfolio_summary(self) -> Dict[str, Any]:
        """GET /ledger/portfolio/summary."""
        return self._request("GET", "/ledger/portfolio/summary")

    def account_detail(self, account_id: str) -> Dict[str, Any]:
        """GET /ledger/accounts/{id}/detail."""
        path = "/ledger/accounts/" + urllib.parse.quote(str(account_id), safe="") + "/detail"
        return self._request("GET", path)

    # --- internals ---

    def _request(
        self, method: str, path: str, body: Optional[Dict[str, Any]] = None
    ) -> Dict[str, Any]:
        url = self._base_url + path
        data = None if body is None else json.dumps(body).encode("utf-8")
        headers = {"Accept": "application/json"}
        if data is not None:
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(url, data=data, headers=headers, method=method)
        try:
            with urllib.request.urlopen(req, timeout=self._timeout) as resp:
                raw = resp.read(_MAX_RESPONSE_BYTES)
        except urllib.error.HTTPError as err:
            try:
                raw_err = err.read(_MAX_RESPONSE_BYTES)
            except Exception:
                raw_err = b""
            text = raw_err.decode("utf-8", errors="replace").strip()
            raise APIError(err.code, _truncate(text, _MAX_ERROR_BODY_CHARS)) from None
        try:
            decoded = json.loads(raw.decode("utf-8"))
        except ValueError as err:
            raise ValueError("decode ledger response: %s" % err) from err
        if not isinstance(decoded, dict):
            raise ValueError("decode ledger response: expected a JSON object")
        return decoded
