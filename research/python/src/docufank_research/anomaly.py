"""Explainable offline anomaly scoring for operational research.

This is a robust-statistics baseline (median/MAD), not a trained deep-learning
model. It is read-only and must never authorize, reject, freeze, or submit a
payment. Production use requires institution-approved datasets, validation,
monitoring, model governance and human review.
"""

from __future__ import annotations

import math
from dataclasses import dataclass
from statistics import median
from typing import Iterable


@dataclass(frozen=True, slots=True)
class AnomalyScore:
    value: float
    robust_z_score: float
    flagged: bool


def score_outliers(
    values: Iterable[float], *, threshold: float = 3.5, min_samples: int = 5
) -> tuple[AnomalyScore, ...]:
    """Score a batch using median absolute deviation (MAD).

    Inputs should be normalized, privacy-reviewed operational metrics rather
    than customer-level transaction records. Non-finite values are rejected.
    """
    batch = tuple(float(value) for value in values)
    if min_samples < 5 or len(batch) < min_samples:
        raise ValueError("at least five baseline observations are required")
    if not math.isfinite(threshold) or threshold <= 0:
        raise ValueError("threshold must be finite and positive")
    if not all(math.isfinite(value) for value in batch):
        raise ValueError("all observations must be finite")

    center = median(batch)
    deviations = [abs(value - center) for value in batch]
    mad = median(deviations)
    scores: list[AnomalyScore] = []
    for value in batch:
        if mad == 0:
            robust_z = 0.0 if value == center else 10.0
        else:
            robust_z = 0.6745 * (value - center) / mad
        scores.append(
            AnomalyScore(
                value=value,
                robust_z_score=robust_z,
                flagged=abs(robust_z) >= threshold,
            )
        )
    return tuple(scores)
