"""Asynchronous HTTP client for the trade_tracker API.

Mutations are delivered through a single FIFO worker thread with retries and
log-and-drop on failure; ``list_open_entries`` is synchronous. Standard library
only -- no third-party dependencies.
"""

import collections
import json
import logging
import os
import re
import threading
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import Any, Callable, Deque, Dict, List, Mapping, Optional, Tuple

from .errors import APIError, ClosedError, QueueFullError
from .types import (
    Entry,
    EntryRequest,
    EntryResponse,
    ExitResponse,
    ExitRequest,
    Tracker,
    TrackerUpsertRequest,
    UpdateLevelsRequest,
)

_DEFAULT_TIMEOUT = 5.0
_DEFAULT_ACTOR = "framework"
_DEFAULT_QUEUE_SIZE = 1024
_DEFAULT_MAX_ATTEMPTS = 10
_DEFAULT_RETRY_BASE = 1.0
_DEFAULT_RETRY_MAX = 60.0
_DEFAULT_CLOSE_TIMEOUT = 5.0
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


class _DecodeError(Exception):
    """A 2xx response body could not be decoded; never retried."""


def _parse_duration(raw: str) -> Optional[float]:
    """Parse a Go-style duration ("2s", "500ms", "1m30s") or plain seconds."""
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


def _is_retryable(err: Exception) -> bool:
    """Network/transport errors, 408, 429 and 5xx are retried; other statuses,
    decode errors and request-construction errors are permanent."""
    if isinstance(err, APIError):
        return err.status_code in (408, 429) or err.status_code >= 500
    if isinstance(err, (_DecodeError, ValueError, TypeError)):
        return False
    return True


def _path_escape(value: str) -> str:
    return urllib.parse.quote(str(value), safe="")


def _truncate(text: str, limit: int) -> str:
    if len(text) <= limit:
        return text
    return text[:limit] + "..."


def _decode_response(data: bytes, parser: Callable[[Any], Any], what: str) -> Any:
    try:
        obj = json.loads(data.decode("utf-8"))
        return parser(obj)
    except Exception as err:
        raise _DecodeError("decode %s response: %s" % (what, err)) from err


@dataclass
class Config:
    """Client configuration. Zero/empty values select the defaults."""

    base_url: str = ""
    key: str = ""
    timeout: float = _DEFAULT_TIMEOUT
    actor: str = _DEFAULT_ACTOR
    queue_size: int = _DEFAULT_QUEUE_SIZE
    max_attempts: int = _DEFAULT_MAX_ATTEMPTS
    retry_base: float = _DEFAULT_RETRY_BASE
    retry_max: float = _DEFAULT_RETRY_MAX
    logger: Optional[logging.Logger] = None


@dataclass
class _Job:
    kind: str
    external_id: str
    do: Callable[[], Any]
    on_done: Optional[Callable[[Any, Optional[Exception]], None]]
    default_factory: Callable[[], Any]


class Client:
    """Asynchronous client for the trade tracker API.

    An empty ``base_url`` disables the client: asynchronous methods are no-ops
    (callbacks are never invoked), ``list_open_entries`` returns ``[]``, and no
    worker thread is started.
    """

    def __init__(self, config: Optional[Config] = None) -> None:
        cfg = config if config is not None else Config()
        base_url = (cfg.base_url or "").strip().rstrip("/")
        timeout = cfg.timeout if cfg.timeout and cfg.timeout > 0 else _DEFAULT_TIMEOUT
        actor = cfg.actor if cfg.actor else _DEFAULT_ACTOR
        queue_size = cfg.queue_size if cfg.queue_size and cfg.queue_size > 0 else _DEFAULT_QUEUE_SIZE
        max_attempts = (
            cfg.max_attempts if cfg.max_attempts and cfg.max_attempts > 0 else _DEFAULT_MAX_ATTEMPTS
        )
        retry_base = (
            cfg.retry_base if cfg.retry_base and cfg.retry_base > 0 else _DEFAULT_RETRY_BASE
        )
        retry_max = cfg.retry_max if cfg.retry_max and cfg.retry_max > 0 else _DEFAULT_RETRY_MAX
        if retry_max < retry_base:
            retry_max = retry_base
        self._cfg = Config(
            base_url=base_url,
            key=(cfg.key or "").strip(),
            timeout=timeout,
            actor=actor,
            queue_size=queue_size,
            max_attempts=max_attempts,
            retry_base=retry_base,
            retry_max=retry_max,
            logger=cfg.logger,
        )
        self._logger = cfg.logger if cfg.logger is not None else logging.getLogger("tracker")
        self._disabled = base_url == ""
        if self._disabled:
            return
        self._lock = threading.Lock()
        self._cond = threading.Condition(self._lock)
        self._jobs: Deque[_Job] = collections.deque()
        self._closed = False
        self._cancel = threading.Event()
        self._worker = threading.Thread(
            target=self._run, name="tracker-sdk-worker", daemon=True
        )
        self._worker.start()

    @classmethod
    def from_env(cls, environ: Optional[Mapping[str, str]] = None) -> "Client":
        """Build a client from TRACKER_URL, TRACKER_KEY and TRACKER_TIMEOUT."""
        env = os.environ if environ is None else environ
        cfg = Config(
            base_url=env.get("TRACKER_URL", ""),
            key=env.get("TRACKER_KEY", "").strip(),
        )
        raw = env.get("TRACKER_TIMEOUT", "").strip()
        if raw:
            timeout = _parse_duration(raw)
            if timeout is None:
                logging.getLogger("tracker").warning(
                    "tracker sdk: invalid TRACKER_TIMEOUT; using default: value=%s default=%ss",
                    raw,
                    _DEFAULT_TIMEOUT,
                )
            else:
                cfg.timeout = timeout
        return cls(cfg)

    @property
    def enabled(self) -> bool:
        """Whether the client is enabled and not shut down."""
        if self._disabled:
            return False
        with self._lock:
            return not self._closed

    # --- public async mutations ---

    def upsert_tracker(
        self,
        key: str,
        req: TrackerUpsertRequest,
        on_done: Optional[Callable[[Tracker, Optional[Exception]], None]] = None,
    ) -> None:
        """Enqueue PUT /api/v1/trackers/{key} (naturally idempotent)."""
        if self._disabled:
            return
        try:
            body = json.dumps(req.to_dict()).encode("utf-8")
        except Exception as err:
            self._fail_sync("upsert_tracker", key, err, on_done, Tracker)
            return
        path = "/api/v1/trackers/" + _path_escape(key)

        def do() -> Tracker:
            return _decode_response(
                self._do_request("PUT", path, body), Tracker.from_dict, "upsert tracker"
            )

        self._submit(_Job("upsert_tracker", key, do, on_done, Tracker))

    def create_entry(
        self,
        tracker_id: str,
        req: EntryRequest,
        on_done: Optional[Callable[[EntryResponse, Optional[Exception]], None]] = None,
    ) -> None:
        """Enqueue POST /api/v1/trackers/{id}/entries."""
        if self._disabled:
            return
        try:
            body = json.dumps(req.to_dict()).encode("utf-8")
        except Exception as err:
            self._fail_sync("create_entry", req.external_id, err, on_done, EntryResponse)
            return
        path = "/api/v1/trackers/" + _path_escape(tracker_id) + "/entries"

        def do() -> EntryResponse:
            return _decode_response(
                self._do_request("POST", path, body), EntryResponse.from_dict, "create entry"
            )

        self._submit(_Job("create_entry", req.external_id, do, on_done, EntryResponse))

    def create_exit(
        self,
        tracker_id: str,
        req: ExitRequest,
        on_done: Optional[Callable[[ExitResponse, Optional[Exception]], None]] = None,
    ) -> None:
        """Enqueue POST /api/v1/trackers/{id}/exits."""
        if self._disabled:
            return
        try:
            body = json.dumps(req.to_dict()).encode("utf-8")
        except Exception as err:
            self._fail_sync("create_exit", req.external_id, err, on_done, ExitResponse)
            return
        path = "/api/v1/trackers/" + _path_escape(tracker_id) + "/exits"

        def do() -> ExitResponse:
            return _decode_response(
                self._do_request("POST", path, body), ExitResponse.from_dict, "create exit"
            )

        self._submit(_Job("create_exit", req.external_id, do, on_done, ExitResponse))

    def update_levels(
        self,
        entry_id: str,
        stop_loss: Optional[float],
        take_profit: Optional[float],
        on_done: Optional[Callable[[EntryResponse, Optional[Exception]], None]] = None,
    ) -> None:
        """Enqueue PATCH /api/v1/entries/{id}; None clears that level (JSON null)."""
        if self._disabled:
            return
        try:
            body = json.dumps(UpdateLevelsRequest(stop_loss, take_profit).to_dict()).encode("utf-8")
        except Exception as err:
            self._fail_sync("update_levels", entry_id, err, on_done, EntryResponse)
            return
        path = "/api/v1/entries/" + _path_escape(entry_id)

        def do() -> EntryResponse:
            return _decode_response(
                self._do_request("PATCH", path, body), EntryResponse.from_dict, "update levels"
            )

        self._submit(_Job("update_levels", entry_id, do, on_done, EntryResponse))

    # --- synchronous read ---

    def list_open_entries(self, tracker_id: str) -> List[Entry]:
        """Fetch open and partially closed entries (GET entries?status=...)."""
        if self._disabled:
            return []
        query = urllib.parse.urlencode({"status": "OPEN,PARTIALLY_CLOSED"})
        path = "/api/v1/trackers/" + _path_escape(tracker_id) + "/entries?" + query
        raw = self._do_request("GET", path, None)

        def parse(obj: Any) -> List[Entry]:
            if not isinstance(obj, dict):
                raise TypeError("response is not an object")
            entries = obj.get("entries") or []
            return [Entry.from_dict(e) for e in entries]

        return _decode_response(raw, parse, "list entries")

    # --- lifecycle ---

    def shutdown(self, timeout: Optional[float] = None) -> bool:
        """Stop accepting events, drain the queue, and wait for the worker.

        With ``timeout=None`` waits until every queued event is processed with
        normal retries. On timeout, remaining queued events are dropped (their
        callbacks receive ClosedError), pending retries are canceled, and False
        is returned. Returns True when the worker has stopped.
        """
        if self._disabled:
            return True
        with self._cond:
            self._closed = True
            self._cond.notify_all()
        if timeout is None:
            self._worker.join()
            return True
        self._worker.join(timeout)
        if not self._worker.is_alive():
            return True
        self._cancel.set()
        with self._cond:
            dropped = list(self._jobs)
            self._jobs.clear()
        for job in dropped:
            self._logger.error(
                "tracker sdk: shutdown timed out; dropping event: kind=%s external_id=%s err=%s",
                job.kind,
                job.external_id,
                ClosedError(),
            )
            self._call(job.on_done, job.default_factory(), ClosedError())
        self._worker.join(0.1)
        return not self._worker.is_alive()

    def close(self, timeout: float = _DEFAULT_CLOSE_TIMEOUT) -> bool:
        """Call shutdown with a timeout."""
        return self.shutdown(timeout)

    # --- internals ---

    def _submit(self, job: _Job) -> None:
        with self._cond:
            if not self._closed and len(self._jobs) < self._cfg.queue_size:
                self._jobs.append(job)
                self._cond.notify()
                return
            closed = self._closed
        if closed:
            err = ClosedError()
            self._logger.error(
                "tracker sdk: client closed; dropping event: kind=%s external_id=%s err=%s",
                job.kind,
                job.external_id,
                err,
            )
            self._call(job.on_done, job.default_factory(), err)
        else:
            err = QueueFullError()
            self._logger.error(
                "tracker sdk: queue full; dropping event: kind=%s external_id=%s queue_size=%d err=%s",
                job.kind,
                job.external_id,
                self._cfg.queue_size,
                err,
            )
            self._call(job.on_done, job.default_factory(), err)

    def _fail_sync(
        self,
        kind: str,
        external_id: str,
        err: Exception,
        on_done: Optional[Callable[[Any, Optional[Exception]], None]],
        default_factory: Callable[[], Any],
    ) -> None:
        self._logger.error(
            "tracker sdk: dropping event: kind=%s external_id=%s err=%s", kind, external_id, err
        )
        self._call(on_done, default_factory(), err)

    def _call(
        self,
        on_done: Optional[Callable[[Any, Optional[Exception]], None]],
        result: Any,
        err: Optional[Exception],
    ) -> None:
        if on_done is None:
            return
        try:
            on_done(result, err)
        except Exception:
            self._logger.exception("tracker sdk: callback failed")

    def _run(self) -> None:
        while True:
            with self._cond:
                while not self._jobs and not self._closed:
                    self._cond.wait()
                if not self._jobs and self._closed:
                    return
                job = self._jobs.popleft()
            result, err = self._execute(job)
            if err is not None:
                self._logger.error(
                    "tracker sdk: dropping event after failure: kind=%s external_id=%s err=%s",
                    job.kind,
                    job.external_id,
                    err,
                )
                self._call(job.on_done, job.default_factory(), err)
            else:
                self._call(job.on_done, result, None)

    def _execute(self, job: _Job) -> Tuple[Any, Optional[Exception]]:
        delay = self._cfg.retry_base
        for attempt in range(1, self._cfg.max_attempts + 1):
            try:
                return job.do(), None
            except Exception as err:
                if self._cancel.is_set():
                    return None, ClosedError()
                if not _is_retryable(err):
                    return None, err
                if attempt == self._cfg.max_attempts:
                    return None, err
                self._logger.warning(
                    "tracker sdk: request failed; retrying: kind=%s external_id=%s attempt=%d retry_in=%s err=%s",
                    job.kind,
                    job.external_id,
                    attempt,
                    delay,
                    err,
                )
                if self._cancel.wait(delay):
                    return None, ClosedError()
                next_delay = delay * 2
                delay = self._cfg.retry_max if next_delay <= 0 or next_delay > self._cfg.retry_max else next_delay
        return None, None

    def _do_request(self, method: str, path: str, body: Optional[bytes]) -> bytes:
        url = self._cfg.base_url + path
        headers = {
            "Content-Type": "application/json",
            "Accept": "application/json",
            "X-Actor": self._cfg.actor,
        }
        if self._cfg.key:
            headers["X-API-Key"] = self._cfg.key
        req = urllib.request.Request(url, data=body, headers=headers, method=method)
        try:
            with urllib.request.urlopen(req, timeout=self._cfg.timeout) as resp:
                raw = resp.read(_MAX_RESPONSE_BYTES)
                status = getattr(resp, "status", None)
                if status is None:
                    status = resp.getcode()
        except urllib.error.HTTPError as err:
            try:
                raw_err = err.read(_MAX_RESPONSE_BYTES)
            except Exception:
                raw_err = b""
            text = raw_err.decode("utf-8", errors="replace").strip()
            raise APIError(err.code, _truncate(text, _MAX_ERROR_BODY_CHARS)) from None
        if status < 200 or status >= 300:
            text = raw.decode("utf-8", errors="replace").strip()
            raise APIError(status, _truncate(text, _MAX_ERROR_BODY_CHARS))
        return raw
