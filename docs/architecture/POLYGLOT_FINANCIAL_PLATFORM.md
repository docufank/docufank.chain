# DOCUFANK Polyglot Financial Platform

Status: architecture and implementation baseline. This document does not certify a payment scheme, bank connection, HSM, or production deployment.

## Goals

Build a multi-institution, multi-currency financial connectivity platform around the existing DOCUFANK chain without changing DOCUFANK V2 consensus, genesis, UTXO rules, or monetary policy. Payment rails remain adapters; they are not consensus dependencies.

## Service boundaries

```text
Institution / Fintech / Custodian
        | mTLS + SPIFFE identity + signed participant registry
        v
Bank Connectivity Gateway (Rust edge services + Go institutional SDK)
        | policy / dual approval / idempotency / rate limits / audit
        v
Institutional Transaction Adapters
   | BI-FAST | BI-RTGS | ISO 20022 | SWIFT-like | SEPA-like | local rails
   v
Sandbox / participant-certified test endpoints (isolated per institution)
        |
        v
Settlement evidence + signed receipts + reconciliation
        |
        +---- DOCUFANK UTXO / application layer (only permitted commitments)
        |
        +---- Python research, data engineering and AI (read-only analytics)
        |
        +---- TypeScript web/API clients and operator console
```

No blockchain transaction alone is proof of bank settlement. Settlement state is accepted only from an authenticated, verified participant receipt and reconciled against authoritative rail status.

## Polyglot language ownership

| Language | Intended responsibility | Boundary |
|---|---|---|
| Go | Existing DOCUFANK node, consensus, UTXO, institutional SDK and compatibility RPC | Keep consensus rules stable; do not duplicate monetary logic |
| Rust | High-performance gateway components, protocol codecs, fixed-point financial primitives, secure service processes | No consensus fork without versioned protocol review |
| Python | Research, ETL, risk analytics, model evaluation, anomaly detection and privacy-preserving reporting | Read-only by default; AI cannot authorize or submit payments |
| TypeScript | Web/API SDK, operator console, dashboards and typed client contracts | UI is never an authorization boundary |
| Ruby | Integration automation, partner onboarding tools, sandbox orchestration and test harnesses | Sandbox-first; no secret-bearing fixtures |
| Solidity | EVM-compatible application contracts where an EVM execution environment is formally selected | No deployment to DOCUFANK base layer until VM/chain-ID/gas semantics are specified |
| Move | Resource-oriented asset and custody contract experiments | Separate VM and security review |
| Cairo | STARK-oriented application/validity-proof experiments | Separate runtime and proof-system review |
| Vyper | Restricted EVM contract option for simpler audited state machines | Alternative to Solidity, not a second consensus implementation |
| C++ | Hardware/vendor SDK shims and performance-sensitive native interoperability | Narrow FFI boundary; memory safety review required |
| C# / .NET MAUI | Institutional desktop/mobile operations and approval applications | Device secure storage; server-side policy remains authoritative |
| OCaml | Formal methods, protocol models and static-analysis research | Research/modeling until independently validated |

Python + TypeScript are the data/AI and web/application productivity layer. Rust is the preferred new systems-language path for performance-sensitive gateway services. Go remains supported because it currently hosts the chain and institutional SDK; this is a polyglot architecture, not a rewrite mandate.

## Participant identity and registry

Every institution receives a stable participant ID and environment-scoped service identity. Authentication requires verified mTLS, certificate revocation status, trust-domain validation and exact authorization grants. The signed participant registry is a trust input, not a substitute for mTLS or contractual onboarding.

Registry records must bind:
- participant ID and trust domain;
- active/suspended/revoked status;
- allowed rail identifiers and ISO currency codes;
- environment (sandbox, test, production);
- certificate SHA-256 fingerprints and validity metadata;
- registry version, expiry, signer key ID and signature.

No public registry should contain credentials, private keys, customer PII, bank account numbers or production endpoint secrets. Production endpoints are provisioned through institution-controlled secret management and network policy, not copied from public registry documents.

## Multi-currency correctness

- Represent money as integer minor units plus an explicit ISO 4217 currency code and exponent.
- Never use binary floating point for balances, payment amounts, fees or settlement comparisons.
- Currency exponent is versioned reference data; do not assume all currencies have two decimals.
- FX is a separate, signed quote/settlement contract with provider, timestamp, expiry, source currency, target currency, rate precision, fees and quote ID.
- Never convert DOCU to fiat implicitly. DOCU remains a distinct native asset.
- Reject unsupported currency/exponent combinations; never silently round.
- Reconciliation compares exact currency and integer amount, not display-formatted decimals.

## Privacy and data minimization

- Keep account identifiers, names, addresses, tax identifiers and payment narratives off-chain.
- Use opaque party references and keyed commitments where correlation resistance is required.
- Do not place plain SHA-256 hashes of low-entropy personal data on a public chain; use random salts or keyed commitments managed off-chain.
- Separate tenant encryption keys and authorization scopes; use envelope encryption and institution-managed KMS/HSM.
- Redact payloads from logs, traces, metrics and AI training datasets. Store only bounded operational metadata.
- Apply purpose limitation, retention schedules, deletion/legal-hold workflows and regional data residency controls.
- Privacy-enhancing proofs require a separately reviewed threat model; do not claim ZK privacy merely because a proof library is present.

## HSM and key custody

The existing HSM lifecycle API is vendor-neutral and fail-closed, but it is not a production HSM driver. Production requires a supported PKCS#11 or vendor SDK adapter, hardware-backed key generation, key attestation where available, dual-control ceremony, immutable audit, HA/failover testing, firmware validation and independent review. No private-key export or software fallback is permitted for institutional keys. HSM credentials and PINs must be injected at runtime from approved secret management and never committed.

## Multi-institution sandbox model

Each participant has a separate tenant, trust roots, service identity, policy grants, idempotency namespace, audit partition, test data set and rail adapter configuration. Cross-tenant access is denied by default. Sandbox credentials and destinations are distinct from test and production. The platform must enforce environment separation at network, certificate, secret, deployment and authorization layers; a boolean `SandboxOnly` flag alone is not a security boundary.

Initial simulator profiles may model BI-FAST, BI-RTGS and generic international rails. They do not represent official connectivity or certification. Real adapters are enabled only after the participant supplies current technical specifications, test endpoints, certificates, credentials and written authorization.

## Operational release gates

1. Threat model and data-flow review.
2. Independent crypto, privacy and application-security review.
3. Signed participant registry distribution and rollback protection.
4. Real HSM adapter tested on approved hardware/firmware.
5. Participant XSD and scheme-specific ISO 20022 validation.
6. Per-tenant sandbox certification and negative tests.
7. Distributed idempotency, atomic fencing and multi-region recovery drills.
8. Load/soak/chaos tests with documented RTO/RPO.
9. Reconciliation, dispute, return and incident-response runbooks.
10. Legal, compliance, privacy, participant and regulator approvals where applicable.

Production remains disabled until every applicable gate is evidenced and signed off.
