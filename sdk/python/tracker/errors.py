"""Errors returned to SDK callbacks."""


class APIError(Exception):
    """A non-2xx HTTP response from the tracker API."""

    def __init__(self, status_code: int, body: str = "") -> None:
        self.status_code = status_code
        self.body = body
        text = "tracker api: status %d" % status_code
        if body:
            text += ": " + body
        super().__init__(text)


class QueueFullError(Exception):
    """The async queue was full, so the event was dropped without blocking."""

    def __init__(self) -> None:
        super().__init__("tracker sdk: queue full")


class ClosedError(Exception):
    """The client was shut down or closed before the event completed."""

    def __init__(self) -> None:
        super().__init__("tracker sdk: client closed")
