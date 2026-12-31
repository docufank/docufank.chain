# DOCUFANK Deep Learning Adaptive Defense

Status: **bounded adaptive statistical detector integrated; trained deep-learning inference is not yet enabled**

This document defines a defensive, fail-safe architecture for adding deep-learning-assisted threat detection to DOCUFANK's P2P nodes. It does not claim that an ML model is trained, deployed, or capable of preventing every attack. A model must not be enabled in enforcement mode until the data, evaluation, implementation, and independent security review gates below are met.

## 1. Security objective

Detect suspicious network behavior early, protect honest peers and node availability, and contain abusive connections without attacking remote systems.

DOCUFANK must never attempt to crash, overheat, exhaust, encrypt, damage, or otherwise disable an attacker's CPU, device, network, or data. Countermeasures are limited to defensive actions on DOCUFANK-controlled infrastructure: reject, rate-limit, isolate, disconnect, temporarily ban, and administratively revoke credentials.

No defense can guarantee immunity from every attack. Network-layer volumetric DDoS may require upstream ISP, firewall, CDN, or scrubbing-provider mitigation outside the node.

## 2. Layered architecture

The defense pipeline is:

1. **Protocol gates (always authoritative):** message framing and size limits, strict decoding, handshake deadlines, network/genesis/protocol checks, TLS 1.3 mutual authentication where configured, and consensus/transaction validation.
2. **Deterministic abuse controls (always active):** connection quotas, bounded queues and memory, per-peer/per-IP token buckets, timeouts, duplicate suppression, failure counters, and temporary quarantine.
3. **Telemetry extraction (bounded and privacy-aware):** derive numeric behavioral features from P2P events. The current implementation tracks per-IP message/byte rates in bounded five-second windows without retaining payloads. Never collect wallet files, private keys, seed phrases, passwords, TLS private keys, or transaction signing material.
4. **Adaptive baseline (implemented):** an EWMA rate baseline scores repeated message/byte spikes. It is a statistical detector, not a trained neural network. The trained deep-learning inference stage remains a separate future milestone and must be advisory by default. Neither stage decides block validity, fork choice, transaction validity, or consensus.
5. **Policy engine:** combines model output with deterministic evidence and configured thresholds. High-impact actions require corroboration; false positives must not permanently isolate honest peers.
6. **Audit and recovery:** record bounded security events, reason codes, model version, policy action, and expiry. Support operator review, allowlist override, quarantine expiry, and rollback to deterministic-only mode.

The ML subsystem must be isolated behind a small interface so inference failure, timeout, malformed model output, or unavailable model cannot stop networking or consensus.

## 3. Candidate behavioral features

Use bounded, normalized, time-windowed features such as:

- inbound messages and bytes per peer over short and long windows;
- message-type distribution and invalid/unknown message counts;
- malformed JSON, oversized frames, handshake failures, and handshake duration;
- repeated duplicate transaction announcements and invalid transaction submissions;
- request/response ratios, sync batch sizes, sync duration, and repeated sync restarts;
- connection churn, concurrent connections, and reconnect frequency;
- resource-pressure signals measured locally (queue depth, bounded worker saturation, memory pressure).

Avoid treating an IP address, geography, hosting provider, or a single unusual event as proof of malicious intent. Shared NATs, mobile networks, VPNs, Tor exits, and legitimate node restarts can produce unusual patterns. Do not use invasive device fingerprinting.

## 4. Model strategy

A candidate model may use a compact temporal architecture (for example, a small GRU or temporal convolutional network) over normalized event windows. Compare it against simpler baselines such as EWMA, robust statistical thresholds, and isolation-forest-style anomaly detection before choosing a deep model.

The model output should include:
- anomaly score in a documented range;
- calibrated confidence or an explicit unknown/abstain result;
- coarse reason class (for example, message flood, handshake abuse, malformed traffic, or sync anomaly);
- model schema/version identifier.

The model must be small, resource-bounded, deterministic where practical, and have strict inference deadlines. No unbounded tensor dimensions, dynamic model downloads from peers, or automatic execution of peer-supplied model files.

## 5. Graduated response policy

| Signal and evidence | Permitted response |
|---|---|
| Low-confidence anomaly | Observe and emit a bounded audit event |
| Repeated rate excess | Apply per-peer/per-IP token bucket and bounded backpressure |
| Corroborated protocol abuse | Reject the message and close the offending connection |
| Repeated abuse across a window | Temporary quarantine/ban with expiry and bounded state |
| Compromised authenticated peer | Operator-reviewed certificate revocation and connection recycling |
| Node resource pressure | Shed optional work, cap queues/workers, preserve consensus and local administration |

The model alone must not trigger permanent bans, alter consensus, invalidate otherwise valid blocks, confiscate funds, or change wallet state. Apply hysteresis, cooldowns, expiry, and an operator override to reduce false positives. Keep per-IP limits fair for networks where many honest peers share one address.

## 6. Consensus and wallet isolation

- ML decisions are **non-consensus policy** and must never affect block hashes, transaction IDs, signatures, mining rewards, Genesis, difficulty, supply, fork choice, or state transition rules.
- Existing DOCUFANK V2 consensus and monetary rules remain unchanged.
- The detector has no wallet API and no access to wallet storage, private keys, mnemonic material, or unlock passwords.
- Do not place raw peer payloads or sensitive local paths in model training data.
- Jombang and Bojonegoro remain DOCUFANK extension/support profiles, not separate chains or consensus systems.

## 7. Training and evaluation requirements

Do not train on production traffic without a documented privacy review and consent/legal basis where required. Build a reproducible dataset from controlled simulations, synthetic abuse traffic, and carefully reviewed operational telemetry. Label both malicious and benign edge cases, including NAT, packet loss, node upgrades, reconnect storms, and legitimate high-volume sync.

Before enforcement:
- split datasets by time and source to prevent leakage;
- report precision, recall, false-positive rate, calibration, and detection latency by attack class;
- test adversarial evasion, poisoned samples, drift, and missing features;
- benchmark CPU, memory, startup, and tail-latency overhead on modest hardware;
- run shadow mode against live nodes without taking action;
- require human review and a documented rollback plan.

Do not claim "detects all attacks" or "unhackable". Publish measurable evaluation scope and limitations.

## 8. Model supply-chain security

- Model artifacts must be versioned, hash-verified, and signed by an authorized release identity.
- Pin the model schema and inference runtime; reject unknown versions and malformed artifacts.
- Do not load models from peers or arbitrary URLs.
- Keep model artifacts separate from wallet files, node secrets, TLS keys, and private operational configuration.
- Add model provenance, reproducible evaluation reports, dependency scanning, and rollback to a known-good model or deterministic-only mode.
- A model update must not silently change consensus or network protocol behavior.

## 9. Deployment phases

**Phase 0 — design and threat model:** document telemetry, privacy, resource ceilings, and response policy.

**Phase 1 — deterministic controls:** verify and test bounded transport controls and resource limits independently of ML.

**Phase 2 — offline evaluation:** train and evaluate candidate models using curated data; no production enforcement.

**Phase 3 — shadow mode:** inference runs with strict resource limits and logs recommendations only.

**Phase 4 — guarded enforcement:** enable only reversible low-impact actions after independent review; deterministic protocol checks remain authoritative.

**Phase 5 — continuous assurance:** monitor drift and false positives, rotate/revoke model releases, and retain a kill switch that disables ML without disabling core node security.

## 10. Acceptance criteria

The feature is not production-ready until:
- deterministic protections work with ML disabled or unavailable;
- model inference cannot block consensus or exceed configured CPU/memory/time budgets;
- malformed or adversarial model inputs fail closed to deterministic-only policy;
- no model-only permanent ban or consensus-affecting action exists;
- tests cover false positives, NAT/shared IP, model timeout, corrupt artifact, rollback, and resource exhaustion;
- benchmarks and evaluation metrics are published;
- independent security review approves enforcement mode.

**Current implementation status:** deterministic P2P guardrails remain active. A bounded per-IP adaptive statistical detector is constructed automatically with every V2 P2P node and integrated into inbound P2P message handling. It scores repeated rate spikes and feeds corroborated anomalies into the existing expiring failure/quarantine policy; it does not permanently ban peers. This is not a deep-learning model: no trained weights or neural inference runtime are shipped. Deep-learning inference remains disabled until a reproducible training dataset, signed model artifact, resource-bounded runtime, shadow evaluation, and independent review are available. No attacker-directed counterattack is implemented.
