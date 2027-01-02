import unittest

from docufank_research.anomaly import score_outliers


class AnomalyTests(unittest.TestCase):
    def test_detects_extreme_operational_metric(self) -> None:
        scores = score_outliers([10, 11, 10, 9, 10, 11, 1000])
        self.assertTrue(scores[-1].flagged)
        self.assertFalse(scores[0].flagged)

    def test_requires_minimum_baseline(self) -> None:
        with self.assertRaises(ValueError):
            score_outliers([1, 2, 3, 4])

    def test_rejects_non_finite_observations(self) -> None:
        with self.assertRaises(ValueError):
            score_outliers([1, 2, 3, 4, float("nan")])


if __name__ == "__main__":
    unittest.main()
