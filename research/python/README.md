# DOCUFANK Python Research

Install for local research:

```powershell
py -3.12 -m venv .venv
.\.venv\Scripts\Activate.ps1
$env:PYTHONPATH = "src"
python -m unittest discover -s tests -v
```

The package currently provides:
- deterministic integer-minor-unit payment aggregation;
- per-participant/rail/currency grouping;
- small-group suppression to reduce disclosure risk;
- robust median/MAD anomaly scoring for offline operational research.

This is not a trained deep-learning system and does not authorize, reject, freeze or submit payments. AI/ML production work requires institution-approved datasets, documented labels, leakage analysis, fairness and drift evaluation, model signing/versioning, shadow deployment, human review, and independent validation. Customer identifiers, account numbers, payment narratives, credentials and private keys must not enter research datasets.
