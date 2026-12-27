"""Synchronous HTTP client for the ledger API.

Standard library only -- no third-party dependencies. Requests are sent
directly and failures raise (``APIError`` for non-2xx HTTP responses, or the
underlying ``urllib`` error for network failures), so callers such as the
Execution Worker can implement fail-closed order recording and durable fill
retry/dead-letter handling.
"""

import json
import os
import re
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Dict, List, Mapping, Optional

from .errors import APIError

_DEFAULT_TIMEOUT = 5.0
_MAX_RESPONSE_BYTES = 4 * 1024 * 1024
_MAX_ERROR_BODY_CHARS = 512

_DURATION_UNIT_SECONDS = {
    "ns": 1e-9,
    "us": 1e-6,
    "\u00b5s": 1e-6,
    "\u03bcs": 1e-6,
    "ms": 1e-3,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
}
_DURATION_PART_RE = re.compile(r"(\d+(?:\.\d+)?)(ns|us|\u00b5s|\u03bcs|ms|s|m|h)")


def _parse_timeout(raw: str) -> Optional[float]:
    """Parse Go duration syntax ("2s", "500ms") or plain seconds ("2.5")."""
    text = raw.strip()
    if not text:
        return None
    try:
        seconds = float(text)
    except ValueError:
        seconds = None
    if seconds is not None:
        return seconds if seconds > 0 else None
    pos = 0
    total = 0.0
    for m in _DURATION_PART_RE.finditer(text):
        if m.start() != pos:
            return None
        total += float(m.group(1)) * _DURATION_UNIT_SECONDS[m.group(2)]
        pos = m.end()
    if pos != len(text) or total <= 0:
        return None
    return total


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
            raise ValueError("ledger sdk: base_url is required")
        self._base_url = url
        self._timeout = timeout if timeout and timeout > 0 else _DEFAULT_TIMEOUT

    @classmethod
    def from_env(cls, environ: Optional[Mapping[str, str]] = None) -> "Client":
        """Build a client from LEDGER_URL and LEDGER_TIMEOUT."""
        env = os.environ if environ is None else environ
        timeout = _DEFAULT_TIMEOUT
        raw = env.get("LEDGER_TIMEOUT", "").strip()
        if raw:
            parsed = _parse_timeout(raw)
            if parsed is None:
                raise ValueError("ledger sdk: invalid LEDGER_TIMEOUT %r" % raw)
            timeout = parsed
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
        if not str(account_id).strip():
            raise ValueError("ledger sdk: account_id is required")
        if positions is None:
            positions = []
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
        if not str(account_id).strip():
            raise ValueError("ledger sdk: account_id is required")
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
