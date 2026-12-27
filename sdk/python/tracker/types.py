"""Wire types for the trade_tracker API.

Plain dataclasses matching the API JSON field names. Timestamps are accepted
as ``datetime`` (naive datetimes are treated as UTC) or RFC3339 strings on
requests, and parsed to UTC ``datetime`` on responses. Decimal fields are
``float`` (requests encode JSON numbers; responses decode the server's JSON
numbers).
"""

import re
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

_TS_FRACTION_RE = re.compile(r"^(.*?\d{2}:\d{2}:\d{2})\.(\d+)([+-]\d{2}:\d{2})$")


def format_timestamp(value: Any) -> str:
    """Serialize a datetime or RFC3339 string for a request body."""
    if isinstance(value, str):
        return value
    if isinstance(value, datetime):
        dt = value
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        dt = dt.astimezone(timezone.utc)
        if dt.microsecond:
            return dt.strftime("%Y-%m-%dT%H:%M:%S.%fZ")
        return dt.strftime("%Y-%m-%dT%H:%M:%SZ")
    raise TypeError("timestamp must be a datetime or RFC3339 string, got %s" % type(value).__name__)


def parse_timestamp(value: Any) -> Optional[datetime]:
    """Parse a wire timestamp into a UTC datetime (None when absent)."""
    if value is None or value == "":
        return None
    if isinstance(value, datetime):
        dt = value
    elif isinstance(value, str):
        text = value.strip()
        if not text:
            return None
        if text.endswith("Z") or text.endswith("z"):
            text = text[:-1] + "+00:00"
        m = _TS_FRACTION_RE.match(text)
        if m:
            frac = m.group(2)[:6].ljust(6, "0")
            text = "%s.%s%s" % (m.group(1), frac, m.group(3))
        try:
            dt = datetime.fromisoformat(text)
        except ValueError:
            return None
    else:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt.astimezone(timezone.utc)


def _s(value: Any) -> str:
    return "" if value is None else str(value)


def _float(value: Any) -> float:
    return 0.0 if value is None else float(value)


def _opt_float(value: Any) -> Optional[float]:
    return None if value is None else float(value)


def _tags(value: Any) -> List[str]:
    if not value:
        return []
    return [str(v) for v in value]


# --- trackers ---


@dataclass
class TrackerUpsertRequest:
    """PUT /api/v1/trackers/{key} body.

    The server overwrites all framework-owned fields with the payload, so
    always send the complete request: omitted optional fields are cleared or
    defaulted server-side.
    """

    mode: str
    name: str
    started_at: Any
    strategy_name: Optional[str] = None
    run_id: Optional[str] = None
    broker_account: Optional[str] = None
    base_currency: str = ""
    ended_at: Optional[Any] = None
    meta: Any = None

    def to_dict(self) -> Dict[str, Any]:
        out: Dict[str, Any] = {
            "mode": self.mode,
            "name": self.name,
            "started_at": format_timestamp(self.started_at),
        }
        if self.strategy_name is not None:
            out["strategy_name"] = self.strategy_name
        if self.run_id is not None:
            out["run_id"] = self.run_id
        if self.broker_account is not None:
            out["broker_account"] = self.broker_account
        if self.base_currency:
            out["base_currency"] = self.base_currency
        if self.ended_at is not None:
            out["ended_at"] = format_timestamp(self.ended_at)
        if self.meta is not None:
            out["meta"] = self.meta
        return out


@dataclass
class Tracker:
    """Tracker detail returned by UpsertTracker."""

    id: str = ""
    key: str = ""
    mode: str = ""
    name: str = ""
    strategy_name: str = ""
    run_id: str = ""
    broker_account: str = ""
    base_currency: str = ""
    started_at: Optional[datetime] = None
    ended_at: Optional[datetime] = None
    meta: Any = None
    notes: str = ""
    tags: List[str] = field(default_factory=list)
    archived: bool = False
    created_at: Optional[datetime] = None
    updated_at: Optional[datetime] = None

    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> "Tracker":
        if not isinstance(data, dict):
            raise TypeError("tracker response is not an object")
        return cls(
            id=_s(data.get("id")),
            key=_s(data.get("key")),
            mode=_s(data.get("mode")),
            name=_s(data.get("name")),
            strategy_name=_s(data.get("strategy_name")),
            run_id=_s(data.get("run_id")),
            broker_account=_s(data.get("broker_account")),
            base_currency=_s(data.get("base_currency")),
            started_at=parse_timestamp(data.get("started_at")),
            ended_at=parse_timestamp(data.get("ended_at")),
            meta=data.get("meta"),
            notes=_s(data.get("notes")),
            tags=_tags(data.get("tags")),
            archived=bool(data.get("archived", False)),
            created_at=parse_timestamp(data.get("created_at")),
            updated_at=parse_timestamp(data.get("updated_at")),
        )


# --- entries ---


@dataclass
class EntryRequest:
    """POST /api/v1/trackers/{id}/entries body.

    Include external_id (from the fill's execution id) so retries are
    idempotent server-side.
    """

    symbol: str
    side: str
    quantity: float
    price: float
    executed_at: Any
    commission: float = 0.0
    stop_loss: Optional[float] = None
    take_profit: Optional[float] = None
    order_ref: str = ""
    external_id: str = ""
    source: str = ""
    notes: str = ""
    tags: Optional[List[str]] = None

    def to_dict(self) -> Dict[str, Any]:
        out: Dict[str, Any] = {
            "symbol": self.symbol,
            "side": self.side,
            "quantity": self.quantity,
            "price": self.price,
            "executed_at": format_timestamp(self.executed_at),
        }
        if self.commission:
            out["commission"] = self.commission
        if self.stop_loss is not None:
            out["stop_loss"] = self.stop_loss
        if self.take_profit is not None:
            out["take_profit"] = self.take_profit
        if self.order_ref:
            out["order_ref"] = self.order_ref
        if self.external_id:
            out["external_id"] = self.external_id
        if self.source:
            out["source"] = self.source
        if self.notes:
            out["notes"] = self.notes
        if self.tags:
            out["tags"] = list(self.tags)
        return out


@dataclass
class Entry:
    """Entry representation returned by ListOpenEntries and entry responses."""

    id: str = ""
    tracker_id: str = ""
    external_id: str = ""
    order_ref: str = ""
    symbol: str = ""
    side: str = ""
    quantity: float = 0.0
    remaining_quantity: float = 0.0
    entry_price: float = 0.0
    entry_time: Optional[datetime] = None
    commission: float = 0.0
    initial_sl: Optional[float] = None
    initial_tp: Optional[float] = None
    current_sl: Optional[float] = None
    current_tp: Optional[float] = None
    status: str = ""
    source: str = ""
    notes: str = ""
    tags: List[str] = field(default_factory=list)
    planned_rr: Optional[float] = None
    created_at: Optional[datetime] = None
    updated_at: Optional[datetime] = None

    @classmethod
    def _fields_from_dict(cls, data: Dict[str, Any]) -> Dict[str, Any]:
        if not isinstance(data, dict):
            raise TypeError("entry response is not an object")
        return {
            "id": _s(data.get("id")),
            "tracker_id": _s(data.get("tracker_id")),
            "external_id": _s(data.get("external_id")),
            "order_ref": _s(data.get("order_ref")),
            "symbol": _s(data.get("symbol")),
            "side": _s(data.get("side")),
            "quantity": _float(data.get("quantity")),
            "remaining_quantity": _float(data.get("remaining_quantity")),
            "entry_price": _float(data.get("entry_price")),
            "entry_time": parse_timestamp(data.get("entry_time")),
            "commission": _float(data.get("commission")),
            "initial_sl": _opt_float(data.get("initial_sl")),
            "initial_tp": _opt_float(data.get("initial_tp")),
            "current_sl": _opt_float(data.get("current_sl")),
            "current_tp": _opt_float(data.get("current_tp")),
            "status": _s(data.get("status")),
            "source": _s(data.get("source")),
            "notes": _s(data.get("notes")),
            "tags": _tags(data.get("tags")),
            "planned_rr": _opt_float(data.get("planned_rr")),
            "created_at": parse_timestamp(data.get("created_at")),
            "updated_at": parse_timestamp(data.get("updated_at")),
        }

    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> "Entry":
        return cls(**cls._fields_from_dict(data))


@dataclass
class EntryResponse(Entry):
    """Flattened entry create/patch response: entry fields plus warnings."""

    warnings: List[str] = field(default_factory=list)

    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> "EntryResponse":
        fields = Entry._fields_from_dict(data)
        fields["warnings"] = [str(w) for w in (data.get("warnings") or [])]
        return cls(**fields)


# --- exits ---


@dataclass
class ExitRequest:
    """POST /api/v1/trackers/{id}/exits body.

    Include external_id (from the fill's execution id) so retries are
    idempotent server-side. Omit reason for bracket exit legs (the tracker
    infers it); send "MANUAL" for plain exits.
    """

    quantity: float
    price: float
    executed_at: Any
    commission: float = 0.0
    external_id: str = ""
    entry_id: str = ""
    order_ref: str = ""
    symbol: str = ""
    reason: str = ""
    notes: str = ""
    source: str = ""

    def to_dict(self) -> Dict[str, Any]:
        out: Dict[str, Any] = {
            "quantity": self.quantity,
            "price": self.price,
            "executed_at": format_timestamp(self.executed_at),
        }
        if self.commission:
            out["commission"] = self.commission
        if self.external_id:
            out["external_id"] = self.external_id
        if self.entry_id:
            out["entry_id"] = self.entry_id
        if self.order_ref:
            out["order_ref"] = self.order_ref
        if self.symbol:
            out["symbol"] = self.symbol
        if self.reason:
            out["reason"] = self.reason
        if self.notes:
            out["notes"] = self.notes
        if self.source:
            out["source"] = self.source
        return out


@dataclass
class Exit:
    """Exit allocation representation."""

    id: str = ""
    tracker_id: str = ""
    entry_id: str = ""
    external_id: str = ""
    quantity: float = 0.0
    price: float = 0.0
    exit_time: Optional[datetime] = None
    commission: float = 0.0
    reason: str = ""
    reason_source: str = ""
    source: str = ""
    realized_pnl: float = 0.0
    realized_r: Optional[float] = None
    notes: str = ""
    created_at: Optional[datetime] = None
    updated_at: Optional[datetime] = None

    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> "Exit":
        if not isinstance(data, dict):
            raise TypeError("exit response is not an object")
        return cls(
            id=_s(data.get("id")),
            tracker_id=_s(data.get("tracker_id")),
            entry_id=_s(data.get("entry_id")),
            external_id=_s(data.get("external_id")),
            quantity=_float(data.get("quantity")),
            price=_float(data.get("price")),
            exit_time=parse_timestamp(data.get("exit_time")),
            commission=_float(data.get("commission")),
            reason=_s(data.get("reason")),
            reason_source=_s(data.get("reason_source")),
            source=_s(data.get("source")),
            realized_pnl=_float(data.get("realized_pnl")),
            realized_r=_opt_float(data.get("realized_r")),
            notes=_s(data.get("notes")),
            created_at=parse_timestamp(data.get("created_at")),
            updated_at=parse_timestamp(data.get("updated_at")),
        )


@dataclass
class ExitResponse:
    """POST /api/v1/trackers/{id}/exits response (may allocate across entries)."""

    allocations: List[Exit] = field(default_factory=list)
    created: bool = False

    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> "ExitResponse":
        if not isinstance(data, dict):
            raise TypeError("exit response is not an object")
        raw_allocations = data.get("allocations") or []
        return cls(
            allocations=[Exit.from_dict(a) for a in raw_allocations],
            created=bool(data.get("created", False)),
        )


@dataclass
class UpdateLevelsRequest:
    """PATCH /api/v1/entries/{id} body for current SL/TP levels.

    Both fields are always sent; None encodes as JSON null and clears that
    level. The server only appends history when a level actually changes, so
    retries are idempotent.
    """

    stop_loss: Optional[float] = None
    take_profit: Optional[float] = None

    def to_dict(self) -> Dict[str, Any]:
        return {"stop_loss": self.stop_loss, "take_profit": self.take_profit}
