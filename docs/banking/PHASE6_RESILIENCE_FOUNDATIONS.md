# Phase 6 — Resilience and Reconciliation Foundations

## Durable idempotency

`DurableIdempotencyStore` provides a single-process file-backed reservation
primitive. It binds a participant and idempotency key to one rail and one
canonical SHA-256 payment digest, persists reservations atomically, recovers
after process restart, and rejects key/digest conflicts. Terminal settled and
rejected outcomes cannot be silently overwritten.

The JSON snapshot checksum detects accidental corruption only. It is not
authentication and does not prevent malicious modification or rollback. The
file store is not a multi-process or multi-node database. Production deployment
must use a transactional shared store with a unique constraint on
(participant_id, idempotency_key), durable commit semantics, access control,
replication, backup and tested restore.

## Recovery behavior

An uncertain submission must remain unknown until a status inquiry or
authoritative participant receipt resolves it. The SDK must not retry an
uncertain payment automatically. A repeated request with the same participant,
idempotency key, rail and digest returns its existing reservation. A different
digest under the same key is a hard conflict.

## Remaining resilience gates

Not yet implemented or certified in this phase:
- multi-node transactional idempotency and fencing;
- receipt signature verification and reconciliation batches;
- circuit breaker, bulkhead, rate limiting and backpressure;
- durable tamper-evident audit log and alerting;
- backup/restore, disaster recovery and measured RTO/RPO;
- fuzzing and external security assessment.

This file-backed primitive is a development foundation, not production-grade
settlement infrastructure. No live payment rail or production mode is enabled.
