# Institutional Gateway Orchestrator

## Implemented request path

The sandbox gateway composes existing institutional controls in this order:

1. Validate the payment request, expiry, currency and payload commitment.
2. Resolve the signed participant record for the exact rail, currency and sandbox environment.
3. Bind the authenticated mTLS service identity to the participant ID and certificate fingerprint in that registry record.
4. Require an exact authorization grant and durable audit append.
5. Check participant-scoped idempotency before any external operation.
6. Apply participant + rail rate limiting, bulkhead and circuit breaker.
7. Reserve the idempotency key and invoke exactly one sandbox adapter submission.
8. Persist the returned outcome; on timeout or uncertain error persist `unknown`.
9. On duplicate submission requests, query status using the same participant, rail, idempotency key and digest. Never blindly resubmit.
10. Require a separate `payment.status.read` grant for status inquiry.

## Isolation

- Gateway construction rejects adapters that do not explicitly report sandbox environment.
- Participant ID, service identity and certificate fingerprint must all match the signed registry.
- Each participant and rail has a separate in-process resilience scope.
- Payment requests contain opaque party tokens, not account numbers or customer names.
- No production transport or production constructor is exposed.

## Multi-instance requirements

The gateway accepts an idempotency repository interface. The existing JSON `DurableIdempotencyStore` is only a single-process implementation. A multi-instance deployment must replace it with a shared transactional repository enforcing a unique key on `(participant_id, idempotency_key)`, digest/rail conflict detection and atomic outcome transitions. The participant registry's PostgreSQL CAS repository is a separate trust-data store; it does not automatically make payment idempotency distributed.

The in-process resilience manager is also per-process. Production multi-region deployments need shared quotas/leases or explicitly budgeted per-instance limits, plus shared circuit telemetry and controlled failover.

## Important safety semantics

A transport timeout after the adapter call is an unknown payment outcome. The gateway stores `unknown` and requires status inquiry; it does not retry. A persistence failure after the rail returns is also treated as uncertain and requires reconciliation. Local rate-limit/circuit rejections happen before the idempotency reservation callback and therefore do not create a phantom payment attempt.

## Not production-certified

This code provides the orchestration baseline and sandbox-only adapter wiring. It does not provide a live BI-FAST/BI-RTGS/SWIFT connection, participant credentials, vendor HSM driver, certified ISO 20022 profile, multi-region payment database, official settlement connectivity or regulatory approval. Those require each institution's technical pack, sandbox access, contractual onboarding and independent security assessment.
