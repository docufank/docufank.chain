# Phase 6E — Coordinated Disaster Recovery and High Availability

## High-availability lease and fencing

HAController coordinates an active lease through a LeaseCoordinator and submits writes through a FencedOperationStore.

- A lease is scoped to a resource such as a participant/rail processing partition.
- Every newly acquired lease epoch receives a strictly increasing fencing token.
- Renewals retain the token; failover acquisitions receive a larger token.
- The operation backend must atomically compare the token against the authoritative current epoch and apply/deduplicate the operation in the same transaction.
- The controller's preflight validation is an early rejection only. It is NOT the fencing boundary; the backend's atomic comparison is mandatory.
- Operation IDs must be stable across retries and failover. Reuse with a different payload is rejected.

MemoryHAStore is a deterministic, in-process test/reference implementation only. It is not replicated, durable, linearizable across processes, or suitable for production. A production adapter must use a consensus-backed lease/epoch service and a payment/operation database that enforces fencing in the same transaction as the state change. A lease service and a separate database without a shared atomic fencing contract do not prevent stale leaders from writing.

## Coordinated encrypted snapshot

CreateCoordinatedBackup requires a SnapshotBarrier. The barrier must stop new writes and drain in-flight writes before snapshots begin. It snapshots the registered components in stable name order, hashes each component, encrypts the bundle using AES-256-GCM, and signs the ciphertext manifest through the injected AuditSigner.

Built-in adapters:
- AuditLogRecoveryComponent captures and validates a signed audit chain.
- IdempotencyRecoveryComponent captures and validates the durable idempotency records and their snapshot checksum.

The caller must register every component needed for a coherent recovery point. Examples include the audit log, idempotency store, participant/key-registry metadata, settlement/reconciliation state, and any application-owned durable state. HSM private keys are not exportable components; recovery must reconnect to the institution's approved HSM/KMS and verify key identities and policies.

VerifyCoordinatedBackup checks the backup signature, ciphertext hash, AEAD authentication, component set, per-component hashes, and each component's semantic validator. It returns a read-only VerifiedRecoverySnapshot; it does not mutate live stores or automatically promote a node. Stage the verified component bytes into an isolated recovery environment, run reconciliation and health checks, then perform an operator-approved cutover.

## Payment recovery and unknown outcomes

- Never retry a payment submission just because the active node failed or a request timed out.
- Preserve the same participant, rail, idempotency key, and request digest.
- Query the authoritative rail status and verify its settlement receipt before resolving Unknown.
- A recovered idempotency record and a signed receipt must agree on participant, rail, key, digest, reference, amount, and currency.
- If the rail status remains unknown or evidence conflicts, quarantine the item for manual reconciliation; do not create a new idempotency key.

## Failure-domain and operational requirements

The code in this phase supplies interfaces, validation rules, and an in-memory test implementation. It does not deploy a consensus service, shared database, replicated storage, network failover, or bank connectivity.

Production release gates:
1. Consensus-backed lease epochs with split-brain and partition testing.
2. Atomic fencing enforcement in the same transactional store that commits payment/idempotency state.
3. Replicated durable storage with backup retention, encryption-key recovery, and external audit checkpoints.
4. Snapshot barrier integrated with all writers, including settlement callbacks and administrative operations.
5. Staged restore into an isolated environment, receipt reconciliation, and explicit promotion/cutover.
6. Multi-zone and region failure drills, corruption and rollback tests, clock-skew tests, and independent security review.
7. Measured and approved RPO/RTO targets, alerting, runbooks, and periodic restore drills.

No automatic production failover, live BI-FAST/BI-RTGS transport, or production money movement is enabled by this phase.
