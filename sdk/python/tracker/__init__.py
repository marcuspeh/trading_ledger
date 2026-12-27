"""Synchronous Python client for the Ledger & Control Plane API."""

from .client import Client
from .errors import APIError

__version__ = "0.2.0"

__all__ = ["APIError", "Client"]
