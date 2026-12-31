# DOCUFANK Banking Bridge — BI-FAST / BI-RTGS

Status: **architecture and fail-closed protocol scaffold only**. No live Bank Indonesia endpoint, participant credential, HSM, production key, or settlement connection is included.

## Objective

Provide a controlled boundary between DOCUFANK UTXO V2 and an authorized bank/payment-system participant. DOCUFANK is not itself a BI-FAST or BI-RTGS participant merely because this adapter exists.

- BI-FAST is a retail payment infrastructure, available 24/7. BI materials describe participant connectivity through a BI-FAST Connector or BI-FAST APIs, including transactional and informational APIs.
- BI-RTGS is a separate high-value payment and funds-settlement system. Participation requires approval and a settlement account; the participant is responsible for the correctness of settlement instructions.
- The bank/authorized participant remains the source of truth for customer accounts, payment authorization, and settlement status. A DOCUFANK block confirmation is not a BI settlement confirmation.

## Regulatory and integration boundary

Official references to be checked against the current participant technical pack and legal advice before implementation:

- BI-FAST overview: https://www.bi.go.id/id/fungsi-utama/sistem-pembayaran/ritel/infrastruktur/default.aspx
- PADG 17/2023 BI-FAST Payment implementation and infrastructure/API model: https://jdih.bi.go.id/api/WebJDIH/GetFilePeraturan/643
- BI-RTGS current operating provisions (PADG 24/2025): https://www.bi.go.id/id/publikasi/peraturan/Documents/PADG-242025.pdf
- PBI 2025 payment system provisions: https://www.bi.go.id/id/publikasi/peraturan/Documents/PADG-322025-Rev.pdf

A participant must supply the current interface specification, certification requirements, network topology, security controls, operational windows, transaction limits, service-level requirements, test credentials, and approval references. Do not reverse engineer production endpoints or use another institution's credentials.

## Proposed topology

```text
DOCUFANK wallet / approved application
              |
     Payment intent + UTXO proof
              |
   Banking Bridge policy gateway
     |                 |
 dual attestation   compliance / limits
     |                 |
 HSM signing service  bank core / AML / fraud
              |
   Participant connector / API gateway
          |                 |
       BI-FAST           BI-RTGS
          |                 |
   authoritative participant status + reconciliation
              |
     signed status receipt / audit anchor
              |
       DOCUFANK audit reference
```

The bridge never places account numbers, customer names, credentials, or raw ISO 20022 payment messages on the public chain. Store sensitive payment data in the participant's protected systems; anchor only a cryptographic commitment, opaque token references, rail, amount/currency if approved, expiry, and status reference.

## Schnorr + BLS dual-attestation profile

The scaffold deliberately treats these as **two independently verified attestations**, not as an unreviewed hybrid signature primitive:

1. Schnorr signature: individual authorization by the participant's designated payment signer. A concrete curve, ciphersuite, encoding, nonce-generation rules, and test vectors must be selected and reviewed (e.g. BIP-340 only if secp256k1 is explicitly adopted).
2. BLS signature: validator/committee or policy-quorum attestation with pairing-based aggregation, using a precisely pinned BLS12-381 ciphersuite, subgroup checks, proof-of-possession or rogue-key mitigation, domain separation, key epochs, and threshold policy.
3. Both signatures bind the exact same SHA-256 digest with the domain prefix `DOCUFANK/BANKING-BRIDGE/V1`.
4. Verify both signatures before any adapter submission. Neither signature alone authorizes a payment.
5. Keep signing keys in HSM/approved signing service. Separate payment authorization keys from blockchain validator keys. Never export keys into node config, logs, CI, wallet JSON, or Git.
6. BLS aggregation is not a substitute for participant authentication, user consent, AML/CFT, fraud checks, or settlement finality.

The Go package currently defines signer/verifier interfaces only. It does **not** implement Schnorr, BLS, pairing arithmetic, aggregation, threshold signing, or HSM integration. Do not describe those algorithms as active or production-ready until independent implementations, test vectors, cryptographic review, and interoperability testing exist.

## Instruction envelope

- `AmountMinor`: integer minor units only; no floating-point money.
- `Currency`: IDR for this initial profile.
- `IdempotencyKey`: unique, persisted, and reused on retries; never generate a new payment ID after a timeout.
- `DebtorToken` / `CreditorToken`: opaque references; no account numbers or personal data.
- `OffchainPayloadHash`: SHA-256 commitment to the protected participant-side payload.
- `ExpiresAtUnix`: short-lived authorization expiry.
- Digest binds version, rail, participant, amount, currency, parties' opaque references, payload commitment, idempotency key, and expiry.

## Required state machine and reconciliation

`prepared -> attested -> submitted -> accepted -> settled`

Alternative terminal/reconciliation states: `rejected` and `unknown`. A timeout after submission must become `unknown`, not automatic failure and not automatic retry with a new ID. Query the participant's authoritative status using the original idempotency/reference. Reconcile daily totals, duplicate IDs, reversals/returns, disputes, and ledger differences.

A blockchain transaction must not be used to infer that funds have been debited or credited in a bank account. Only a verified participant/rail receipt can advance the bridge to `settled`.

## Required production controls

- Participant approval and current BI technical certification for the chosen connection model.
- HSM-backed signing, dual control/four-eyes approval, key rotation, revocation, and disaster recovery.
- mTLS, allowlisted network paths, API authentication/authorization, replay protection, idempotency, rate limits, bounded queues, and strict timeouts.
- AML/CFT, sanctions screening, fraud monitoring, customer due diligence, transaction limits, and privacy/data-retention controls at the authorized participant.
- Active-active or active-passive DR as specified by the participant pack; tested RTO/RPO and reconciliation.
- Independent penetration test, cryptographic review, operational risk assessment, legal/compliance approval, and BI/participant certification.
- Monitoring: TPS, p50/p95/p99 latency, timeouts, unknown outcomes, duplicate attempts, reconciliation breaks, HSM health, key expiry, and settlement status lag.

## Scope of this code change

Implemented in this branch:
- Fail-closed configuration model; default disabled.
- Sandbox mode cannot enable live submission.
- Production mode remains hard-locked; configuration declarations are not evidence of participant certification or regulatory approval.
- Typed BI-FAST/BI-RTGS instruction envelope, IDR integer amount, opaque party tokens, expiry, and payload commitment.
- Domain-separated payment digest.
- Separate Schnorr/BLS signer and verifier interfaces; dual-attestation orchestration.
- Payment lifecycle transition rules and tests.

Not implemented:
- Real BI-FAST Connector/API or BI-RTGS connectivity.
- ISO 20022 mapping against participant-certified schemas.
- Real Schnorr/BLS cryptographic implementation or pairing aggregation.
- HSM vendor integration, participant onboarding, BI approval/certification, production deployment, settlement, or custody.


## Public institutional SDK

The bank-agnostic, sandbox-only Go SDK and its security baseline are documented in [INSTITUTIONAL_SDK_SECURITY_STANDARD.md](./INSTITUTIONAL_SDK_SECURITY_STANDARD.md). The public package is `pkg/institutional`; it deliberately has no production transport.
