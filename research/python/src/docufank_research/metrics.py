"""Deterministic aggregate analytics; never submits or authorizes payments.

Input events must already be minimized and pseudonymized by the ingestion
boundary. This module intentionally avoids storing party/account identifiers.
"""

from __future__ import annotations

from collections import defaultdict
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Iterable


@dataclass(frozen=True, slots=True)
class Event:
    participant_scope: str
    rail: str
    currency: str
    amount_minor: int
    occurred_at: datetime
    outcome: str

    def validate(self) -> None:
        if not self.participant_scope or len(self.participant_scope) > 64:
            raise ValueError("invalid participant scope")
        if self.rail not in {"BI_FAST", "BI_RTGS", "OTHER"}:
            raise ValueError("unsupported rail")
        if len(self.currency) != 3 or not self.currency.isascii() or not self.currency.isupper() or not self.currency.isalpha():
            raise ValueError("currency must be an uppercase ISO 4217 alpha code")
        if isinstance(self.amount_minor, bool) or not isinstance(self.amount_minor, int):
            raise ValueError("amount_minor must be an integer; floats are forbidden")
        if self.amount_minor <= 0:
            raise ValueError("amount_minor must be a positive integer")
        if self.occurred_at.tzinfo is None:
            raise ValueError("occurred_at must be timezone-aware")
        if self.outcome not in {"ACCEPTED", "REJECTED", "SETTLED", "UNKNOWN"}:
            raise ValueError("unsupported outcome")


@dataclass(frozen=True, slots=True)
class Aggregate:
    participant_scope: str
    rail: str
    currency: str
    event_count: int
    total_minor: int
    settled_count: int
    rejected_count: int


def aggregate_events(events: Iterable[Event], *, min_group_size: int = 5) -> tuple[Aggregate, ...]:
    """Return k-thresholded aggregates; groups smaller than k are suppressed.

    Amounts are summed as integers in their original currency. No FX conversion,
    customer-level output, model inference, or payment decision is performed.
    """
    if min_group_size < 2:
        raise ValueError("min_group_size must be at least 2")

    groups: dict[tuple[str, str, str], list[int]] = defaultdict(lambda: [0, 0, 0, 0])
    for event in events:
        event.validate()
        key = (event.participant_scope, event.rail, event.currency)
        bucket = groups[key]
        bucket[0] += 1
        bucket[1] += event.amount_minor
        bucket[2] += event.outcome == "SETTLED"
        bucket[3] += event.outcome == "REJECTED"

    result = [
        Aggregate(*key, values[0], values[1], values[2], values[3])
        for key, values in sorted(groups.items())
        if values[0] >= min_group_size
    ]
    return tuple(result)


def utc_day(value: datetime) -> str:
    """Normalize a timezone-aware timestamp to an ISO UTC date."""
    if value.tzinfo is None:
        raise ValueError("timestamp must be timezone-aware")
    return value.astimezone(timezone.utc).date().isoformat()
