"""Errors raised by the ledger SDK."""


class APIError(Exception):
    """A non-2xx HTTP response from the ledger API."""

    def __init__(self, status_code: int, body: str = "") -> None:
        self.status_code = status_code
        self.body = body
        text = "ledger api: status %d" % status_code
        if body:
            text += ": " + body
        super().__init__(text)
