from datetime import datetime, timezone

import pytest

from docufank_research.metrics import Event, aggregate_events


def event(amount: int = 1250, outcome: str = "SETTLED") -> Event:
    return Event(
        participant_scope="tenant-a",
        rail="BI_FAST",
        currency="IDR",
        amount_minor=amount,
        occurred_at=datetime.now(timezone.utc),
        outcome=outcome,
    )


def test_aggregates_integer_minor_units_and_suppresses_small_groups() -> None:
    rows = aggregate_events([event(100), event(200), event(300), event(400), event(500)])
    assert len(rows) == 1
    assert rows[0].total_minor == 1500
    assert rows[0].settled_count == 5


def test_small_groups_are_suppressed() -> None:
    assert aggregate_events([event(), event()], min_group_size=3) == ()


def test_float_amounts_are_rejected() -> None:
    with pytest.raises(ValueError):
        aggregate_events([event(100.5)] * 5)  # type: ignore[arg-type]


def test_naive_timestamps_are_rejected() -> None:
    bad = Event("tenant-a", "BI_FAST", "IDR", 100, datetime.now(), "SETTLED")
    with pytest.raises(ValueError):
        aggregate_events([bad] * 5)
