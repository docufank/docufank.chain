"""Read-only, privacy-preserving DOCUFANK financial analytics."""

from .anomaly import AnomalyScore, score_outliers
from .metrics import Aggregate, Event, aggregate_events

__all__ = [
    "Aggregate",
    "AnomalyScore",
    "Event",
    "aggregate_events",
    "score_outliers",
]
