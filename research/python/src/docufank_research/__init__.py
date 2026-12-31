"""Read-only, privacy-preserving DOCUFANK financial analytics."""

from .metrics import Aggregate, Event, aggregate_events

__all__ = ["Aggregate", "Event", "aggregate_events"]
