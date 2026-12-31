# Settlement Receipt Verification & Reconciliation

## Receipt trust model

The SDK defines a versioned, deterministic settlement receipt digest and an
Ed25519 verifier. Each receipt binds the participant, rail, idempotency key,
canonical payment digest, rail reference, receipt ID, amount, currency,
settlement timestamp and signing key ID. The verifier resolves a participant
key through a caller-supplied trust/key-lifecycle interface and rejects
untrusted keys, malformed receipts and invalid signatures.

The host must implement the key resolver using an authenticated participant
registry with activation/expiry/revocation checks, controlled key rotation,
and audited change management. The SDK does not provision participant keys
or assume that a self-asserted public key is trusted.

## Reconciliation

The read-only reconciliation function classifies:
- matched local payment and authenticated receipt;
- missing receipt for a local reservation;
- unexpected receipt with no local reservation;
- mismatch in rail, payment digest or known rail reference.

Duplicate local keys and duplicate receipts are rejected. A receipt is
cryptographically verified before it can enter the report. The function does
not mark a payment settled or mutate the idempotency store. An operator-owned,
audited workflow must review the report and persist approved state changes.

## Limitations and production gates

- Ed25519 is the receipt-verification profile for this SDK foundation; a
  participant may require another approved scheme and a separately reviewed
  verifier implementation.
- Amount and currency are authenticated in the receipt, but this phase does
  not yet bind them to local payment records because the file-backed
  idempotency record stores only the payment digest and rail.
- The file-backed store remains single-process and is not a multi-node
  transactional ledger.
- No official BI-FAST, BI-RTGS or international participant receipt format,
  signature key, sandbox response, or certification has been supplied.
- No automatic settlement finality is inferred from a receipt until the
  participant's authoritative message profile and legal/operational rules
  have been confirmed.

No production rail or real-money transfer is enabled.
