# Phase 6C — Rail Resilience Controls

The institutional SDK now provides reusable in-process controls scoped by
(participant ID, rail):

- Circuit breaker: closed/open/half-open states, threshold-based opening,
  one half-open recovery probe, and automatic close after a successful probe.
- Token-bucket rate limiter: configurable sustained request rate and burst.
  Excess requests are rejected immediately to avoid unbounded waiter goroutines.
- Bulkhead: bounded concurrent operations with immediate rejection when the
  configured capacity is full.
- ResilienceManager: isolates BI-FAST, BI-RTGS and generic test rails for each
  participant so a failure in one scope does not open another scope's breaker.
- Scope allocation is explicitly capped by MaxScopes to prevent unbounded
  memory growth from arbitrary participant identifiers.

## Integration contract

Call ResilienceManager.Execute around each outbound rail operation. Rejected
requests do not invoke the gateway callback. Configure conservative limits
from participant sandbox quotas and measured capacity; do not copy defaults
blindly into production.

## Safety boundaries

These controls are process-local. They do not coordinate multiple SDK
instances, survive restart, or replace an edge/API gateway, distributed
quota store, queue, network timeout, health monitoring, or operator runbook.
A process restart resets counters and circuit state. Deployments with multiple
replicas need shared/distributed rate limits and operational circuit policy.

A circuit-open response is a local protective rejection, not a payment status.
A timeout or transport error during submission remains an unknown remote
outcome. Query the rail using the same participant, idempotency key and digest
before any retry; never infer rejection from a local circuit or rate limit.

No live BI-FAST, BI-RTGS, SWIFT or production endpoint is enabled by this phase.
