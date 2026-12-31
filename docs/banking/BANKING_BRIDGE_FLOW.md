# DOCUFANK Banking Bridge — Architecture and Flow

**Status:** isolated developer/sandbox architecture  
**Branch:** `feat/banking-bridge-crypto-sandbox-v2`  
**Scope:** BIP-340 Schnorr, BLS12-381 Proof of Possession and same-message aggregation, HSM adapters, institutional key lifecycle, ISO 20022 mapping, and BI-FAST/BI-RTGS simulators.

> This document describes the implemented software boundary and the intended message flow. The BI-FAST/BI-RTGS adapters in this repository are simulators: they do not connect to Bank Indonesia, a bank, a payment gateway, or move funds. Production mode remains hard-locked.

## 1. End-to-end architecture

```mermaid
flowchart TD
    A[Institution / authorized payment application] --> B[Payment request + idempotency key]
    B --> C[Validate participant, rail, amount and payment profile]
    C --> D[Canonical payment digest<br/>domain-separated]
    D --> E1[BIP-340 Schnorr signer]
    D --> E2[BLS12-381 signer]
    E1 --> H1[HSM adapter<br/>BIP-340 mechanism]
    E2 --> H2[HSM adapter<br/>BLS POP ciphersuite]
    H1 --> F[Verify returned signatures]
    H2 --> F
    F --> G[Institutional key registry]
    G --> G1[Active key + participant binding]
    G --> G2[Dual approval / lifecycle policy]
    G1 --> I[Attestation policy]
    G2 --> I
    I --> J[Payment envelope]
    J --> K[ISO 20022 pacs.008.001.08 mapper]
    K --> L[Party / account / BIC resolver<br/>off-chain]
    L --> M{Selected sandbox rail}
    M --> N[BI-FAST simulator]
    M --> O[BI-RTGS simulator]
    N --> P[Accepted / Rejected / Unknown]
    O --> P
    P --> Q{Unknown outcome?}
    Q -- Yes --> R[Resolve authoritative status<br/>in simulator]
    Q -- No --> S[Settlement processing]
    R --> S
    S --> T[Sandbox settlement receipt]
    T --> U[Reconciliation]
    U --> V[Audit result / test report]
```

### Trust boundaries

- **Institutional application:** creates a payment request and supplies the participant-approved business data.
- **DOCUFANK bridge:** validates policy, creates a canonical digest, verifies signatures, maps the payment, and invokes only the configured sandbox adapter.
- **HSM boundary:** private key operations remain inside an institution-controlled HSM. The adapter exposes public material and signing operations; it must never export private keys.
- **Off-chain resolver:** resolves synthetic or institution-authorized party/account/BIC tokens. Customer PII must not be written to the blockchain.
- **Sandbox boundary:** deterministic in-process simulator only. It is not a bank network or BI endpoint.
- **Reconciliation boundary:** compares sandbox settlement receipts with sandbox records. Production reconciliation must use participant-authoritative records and controls.

## 2. Cryptographic signing flow

```mermaid
sequenceDiagram
    autonumber
    participant APP as Institution App
    participant BR as Banking Bridge
    participant KM as Institutional Key Manager
    participant HSM as HSM Adapter / HSM
    participant REG as Public Key Registry
    APP->>BR: Payment request + idempotency key
    BR->>BR: Validate fields and compute canonical digest
    BR->>KM: Resolve active participant keys
    KM->>REG: Check key IDs, status and participant binding
    REG-->>KM: Active public key material
    KM-->>BR: Authorized signing profiles
    par Schnorr BIP-340
      BR->>HSM: Sign(digest, BIP-340 key ID)
      HSM-->>BR: 64-byte signature
      BR->>BR: Verify x-only pubkey + signature
    and BLS12-381
      BR->>HSM: Sign(digest, BLS key ID, pinned POP ciphersuite)
      HSM-->>BR: 96-byte G2 signature
      BR->>BR: Verify BLS signature
    end
    BR->>REG: Resolve PoP-validated BLS public keys
    REG-->>BR: Registered public keys
    BR->>BR: Verify aggregate / policy threshold
    BR-->>APP: Signed payment envelope or fail-closed error
```

### 2.1 Schnorr BIP-340

- Curve: secp256k1.
- Public key: 32-byte x-only encoding.
- Signature: 64 bytes.
- Digest: canonical, domain-separated payment digest; the signing API receives the digest, not arbitrary serialized payment JSON.
- Verification: validate public-key and signature encoding and verify against the exact digest.
- HSM adapter: delegates signing to the HSM and verifies the returned signature against the registered public key before accepting it.

### 2.2 BLS12-381, Proof of Possession and aggregation

- Variant: minimal-public-key-size; public key in G1 (48 bytes), signature in G2 (96 bytes).
- Pinned signature ciphersuite: `BLS_SIG_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_`.
- Pinned PoP domain separation tag: `BLS_POP_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_`.
- Every BLS public key must pass Proof of Possession before it is registered for fast aggregate verification.
- Same-message aggregate verification is permitted only over registered, PoP-validated keys.
- Public keys and signatures must pass encoding, subgroup, and non-infinity checks.
- Do not treat aggregation as a replacement for participant authorization, key lifecycle checks, or per-participant audit records.

**Compatibility caveat:** the implementation pins the older BLS Signature draft-06 profile to match the selected library profile. Draft-06 is an expired Internet-Draft, not a final RFC; its Appendix B marks the relevant G2-signature vector set as TBA. The current tests therefore demonstrate deterministic round trips, PoP, aggregation, and negative cases, not a complete official normative vector suite. Before production, verify interoperability against an independently maintained corpus and the active specification revision.

## 3. HSM adapter and institutional key lifecycle

```mermaid
stateDiagram-v2
    [*] --> Provisioning
    Provisioning --> PendingApproval: Public key + metadata registered
    PendingApproval --> Active: Two distinct approvals + policy checks
    PendingApproval --> Rejected: Approval or attestation invalid
    Active --> Suspended: Incident / policy hold
    Suspended --> Active: Reviewed + authorized reactivation
    Active --> Retired: Planned rotation
    Active --> Revoked: Compromise / emergency revocation
    Suspended --> Revoked: Confirmed compromise
    Retired --> [*]
    Revoked --> [*]
    Rejected --> [*]
```

Required operational controls:

1. Generate and retain private keys inside the institution's HSM; never export them to source code, Git, CI, logs, or node configuration.
2. Assign immutable key IDs, institution/participant IDs, algorithm, ciphersuite, public key, activation time, expiry, and status.
3. Require two distinct approvers for activation, retirement, or revocation. The production implementation must connect the approval interface to the institution's IAM/workflow and audit system.
4. Verify HSM output before a signature is accepted.
5. Register BLS keys only after validating their PoP.
6. Define key rotation, emergency revocation, backup, recovery, HA, tamper response, and ceremony procedures with the HSM vendor and institution.
7. Keep an auditable event trail. The current in-memory institutional metadata manager is a development scaffold, not a durable institutional key store.

**Current implementation boundary:** generic HSM interfaces and signer adapters exist. A vendor-specific PKCS#11/JCE/REST driver, hardware provisioning, certified HSM deployment, and real institutional IAM/dual-control backend are not included.

## 4. ISO 20022 payment mapping

The current mapper targets `pacs.008.001.08` (FI-to-FI Customer Credit Transfer) as a deterministic template.

| DOCUFANK bridge input | ISO 20022 target / handling |
|---|---|
| Payment message ID | Group Header / Message Identification |
| Creation timestamp | Group Header / Creation Date Time |
| Transaction count | Group Header / Number of Transactions |
| Settlement method | Group Header / Settlement Information |
| Instruction ID | Payment Identification / Instruction Identification |
| End-to-end ID | Payment Identification / End-to-End Identification |
| DOCUFANK transaction reference | Payment Identification / Transaction Identification |
| IDR amount | Interbank Settlement Amount, currency IDR |
| Settlement date | Interbank Settlement Date; explicit profile input |
| Charge bearer | Charge Bearer; explicit profile input |
| Debtor / creditor tokens | Resolved off-chain to participant-approved party/account fields |
| Debtor / creditor agents | BICFI values from the off-chain resolver |

Mapping rules:

- IDR uses zero minor-unit decimal places; represent amounts as integer Rupiah values.
- Settlement date, settlement method, charge bearer, and message definition ID are explicit profile inputs. Never infer settlement date from the host clock.
- Payment identifiers must be deterministic and tied to the idempotency key.
- Keep PII and account data off-chain; use opaque tokens and a controlled resolver.
- Validate the final XML against the participant's exact XSD and usage guideline before sending it to any official environment.

**Not yet included:** participant-specific XSD validation, Business Application Header (`head.001`), proprietary extensions, signing envelope, bank-specific mandatory fields, BIC/agent rules, transaction limits, and certified sample messages. The current mapper is not participant-certified.

## 5. BI-FAST and BI-RTGS simulator flow

```mermaid
flowchart TD
    A[Verified payment envelope] --> B[Check rail and participant]
    B --> C[Check idempotency key]
    C --> D{Key already exists?}
    D -- Same payload --> E[Return original sandbox reference]
    D -- Different payload --> F[Reject conflicting replay]
    D -- New request --> G[Submit to selected simulator]
    G --> H{Simulated outcome}
    H -- Rejected --> I[Persist rejected state]
    H -- Accepted --> J[Accepted state]
    H -- Timeout --> K[Unknown state]
    K --> L[Resolve status explicitly]
    L --> J
    J --> M[Simulated settlement]
    M --> N[Settlement receipt]
    N --> O[Reconcile receipts vs sandbox ledger]
    O --> P[Matched / Missing / Unexpected / Mismatch]
```

| State | Meaning | Required action |
|---|---|---|
| Accepted | Simulator accepted the request | Continue simulator settlement workflow |
| Rejected | Simulator rejected the request | Record reason; do not retry with altered payload under same key |
| Unknown | Timeout or uncertain response | Resolve status; never assume failure or submit a new payment blindly |
| Settled | Simulator produced settlement state/receipt | Reconcile receipt against sandbox record |

The simulator enforces rail/participant checks and idempotency. Reusing an idempotency key with a different payload must be rejected. The persistent sandbox snapshot supports local restart recovery, but its unkeyed checksum only detects accidental corruption; it does not authenticate malicious modifications and is not a replicated production ledger.

### BI-FAST boundary

The simulator does not implement a BI-FAST Connector or transactional/informational API. A real integration requires an authorized participant, current participant technical pack, approved network/security architecture, official sandbox access, certification, operational controls, and participant reconciliation.

### BI-RTGS boundary

The simulator does not implement a BI-RTGS Payment Gateway connection, settlement account integration, or real-time gross settlement. A real integration requires an authorized participant, current participant specifications, approved connectivity and security, official test access, operational procedures, and authoritative settlement reconciliation. Do not assume an undocumented direct blockchain-to-RTGS API.

## 6. Failure handling and safety properties

- **Invalid signature / unknown key / inactive key:** fail closed; no sandbox submission.
- **BLS key without valid PoP:** reject registration and do not include it in aggregate verification.
- **HSM error or unverifiable output:** reject the payment envelope; do not fall back to software-held private keys.
- **Insufficient dual approval:** key lifecycle operation remains pending or is rejected.
- **Duplicate idempotency key, same payload:** return the existing reference; do not create a second payment.
- **Duplicate idempotency key, changed payload:** reject.
- **Timeout:** mark outcome Unknown and require status resolution.
- **Receipt mismatch:** quarantine the reconciliation item for investigation; never silently mark it settled.
- **Unavailable crypto backend (including CGO-disabled BLS stub):** fail closed for BLS operations.

## 7. Current readiness matrix

| Capability | Repository status | Production dependency |
|---|---|---|
| BIP-340 verification and test vector 0 | Implemented and CI-tested | Independent review and HSM certification |
| BLS12-381 PoP and aggregation | Implemented and CI-tested with pinned draft profile | Normative/interoperability corpus and independent review |
| Generic HSM signer adapters | Implemented | Vendor driver, HSM provisioning, HA/DR and key ceremony |
| Institutional key lifecycle interface | Implemented scaffold | Durable audited store and real IAM/dual-control |
| pacs.008.001.08 mapper | Implemented scaffold | Participant XSD/profile and certification |
| BI-FAST simulator | Implemented | Official participant sandbox and connector/API certification |
| BI-RTGS simulator | Implemented | Official participant sandbox and gateway certification |
| Settlement reconciliation simulator | Implemented | Participant-authoritative records and operational sign-off |
| Production payment connector | Not implemented; production mode locked | All approvals, audits, participant and regulatory prerequisites |

## 8. Release gates

Do not unlock production until all are evidenced:

1. Named authorized bank/payment participant and signed integration scope.
2. Current participant API/connector/gateway specifications, XSDs, usage rules, limits, test credentials, and certification plan.
3. Certified vendor HSM, key ceremony, IAM dual control, rotation/revocation, HA/DR, and audit integration.
4. Independent cryptographic and application security reviews, penetration testing, and remediation.
5. Official BI-FAST and BI-RTGS sandbox execution and participant certification where applicable.
6. Load, latency, duplicate/replay, timeout, partial outage, failover, recovery, and settlement reconciliation tests against participant SLAs.
7. Legal, compliance, privacy, AML/CFT, sanctions, fraud, dispute, and regulator/participant approvals as applicable.

## 9. Related implementation document

See [Crypto, HSM, ISO 20022 and Sandbox Readiness](./CRYPTO_HSM_ISO20022_SANDBOX_READINESS.md) for implementation notes, test status, regulatory references, and known limitations.

## 10. Non-regression and secret handling

This documentation does not change DOCUFANK V2 consensus, genesis, supply, founder wallet, private keys, or main. Never commit founder/institutional wallet files, private keys, seeds, HSM PINs, credentials, or recovery material. No live payment endpoint or secret is included.
