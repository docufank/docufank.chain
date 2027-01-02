# HSM Key Ceremony, Operations and Recovery

## Phase 3C scope

The institutional SDK defines a vendor-neutral, role-separated key ceremony
workflow in `pkg/institutional/hsm_ceremony.go`. It is a workflow contract and
test/reference implementation, not a certified operational ceremony or live HSM
recovery system.

Supported ceremony intents are provisioning, activation, rotation, revocation
and recovery. A ceremony is bound to an immutable SHA-256 digest covering its
participant, key identifiers, algorithm, initiator, reason/incident references,
policy version, ordered required roles, and creation/expiry timestamps. It expires
within 24 hours.

## Approval controls

- The initiator cannot approve their own ceremony.
- Two to five distinct roles are required; one distinct authenticated approver
  must satisfy each role.
- Approval signatures are bound to the ceremony digest and policy context.
- The injected verifier must authenticate identity, role membership, signing
  credential status and signature. A role string supplied by a caller is not
  proof of authorization.
- Approval replay, duplicate approvers, duplicate roles, stale digest and
  expired ceremonies are rejected.
- Audit is mandatory and fail-closed for creation and before execution.
- Execution is one-way: an uncertain outcome remains in `executing` for
  manual reconciliation; it is never automatically replayed.

## Storage and execution boundary

`HSMCeremonyStore` is the persistence contract. The included
`MemoryHSMCeremonyStore` is single-process test/reference code only. A
production implementation must provide transactional uniqueness constraints,
atomic approval threshold/state transitions, durable audit linkage and
cross-instance fencing. Do not use the memory store in production.

`HSMCeremonyExecutor` is an adapter boundary. Production execution must invoke
the existing `KeyLifecycleManager` and vendor HSM adapter only after all
approvals. Provisioning generates keys inside the HSM. The workflow has no
private-key import/export, seed, PIN, wrapping-key or credential fields.

## Rotation and recovery requirements

Rotation must provision a new disabled key, verify its public key and exact
algorithm, activate it under a separate approved operation, then retire or
revoke the prior key under a separately approved operation. Historical public
keys remain available for receipt/signature verification; revoked keys cannot
sign.

Recovery must use only vendor-supported wrapped backup/restore within an
approved recovery domain, with dual control, independent identity verification,
tamper-evident audit and witnessed restore drills. Private key bytes must never
be exported to application memory, CI, logs or repository files. The SDK does
not claim to implement secure backup, vendor quorum, attestation or hardware
restore.

## Production acceptance gates

1. Select HSM vendor, exact model, firmware and HA topology.
2. Implement a vendor-backed approval identity/role verifier.
3. Implement a transactional shared ceremony store with unique approver and
   role constraints, idempotent state transitions and fencing.
4. Bind executor operations to the existing durable key lifecycle manager.
5. Test actual hardware for key non-exportability, algorithm profile,
   disable/revoke propagation, session timeout and recovery.
6. Conduct witnessed key ceremony and disaster recovery exercises; record
   RTO/RPO and independent security/compliance acceptance.

No founder wallet, founder key, wallet backup or blockchain mining key is part
of this institutional HSM workflow.


## Phase 3D — durable SQL ceremony persistence

`SQLHSMCeremonyStore` adds a PostgreSQL-backed implementation of
`HSMCeremonyStore`. Ceremony payloads are stored with participant/state
columns, a monotonic row version, and update timestamp. A separate approval
table enforces unique `(ceremony_id, approver_id)` and
`(ceremony_id, role)` constraints. Approval and state updates use
serializable transactions and row-level locking; state changes update both
the indexed state column and the integrity-checked payload.

The schema is created through `EnsureSchema` for development and controlled
migration workflows. Production should apply equivalent reviewed migrations
with a dedicated migration identity; the online service role should receive
only the minimum required table privileges. Back up the ceremony and approval
tables together and test restore consistency.

This is a PostgreSQL implementation contract, not proof of production HA.
No real PostgreSQL integration test, multi-region failover test, or
cross-datacenter fencing test is claimed by the repository CI. The store
provides database transaction serialization and row locking, but deployment
must still use a supported PostgreSQL topology, durable storage, synchronous
commit policy appropriate to the institution, monitored replication, and
operational failover controls. Audit sink writes are not automatically part
of the same SQL transaction unless the deployment supplies a shared
transactional audit implementation.

The application payload contains public metadata and approval signatures,
never HSM private key material or credentials. Restrict access to these
tables, encrypt database volumes and backups, rotate database credentials,
and avoid logging payloads or raw driver errors to external clients.

## Monitoring and operational signals

Operators should monitor database reachability, transaction failures,
serialization retries, approval conflicts, stale executing ceremonies,
ceremony age, and audit-sink availability. Metrics must use bounded labels
such as outcome and ceremony kind; do not label metrics with ceremony IDs,
participant IDs, approver IDs, key IDs, certificate fingerprints, or error
strings. A stale `executing` ceremony is a manual reconciliation case, not
permission to automatically retry an HSM operation.

The repository does not claim a deployed metrics exporter, alert manager,
PostgreSQL cluster, or vendor HSM health integration. These remain deployment
acceptance items.


## Phase 3E — operational assurance and stale-ceremony detection

`HSMOperationalMonitor` performs read-only checks for PostgreSQL reachability,
stale `executing` ceremonies, and HSM backend health. The SQL store exposes
a count of executing ceremonies whose last durable update is older than the
configured threshold. A stale execution is reported for manual reconciliation;
the monitor never resumes, retries, aborts, or replays an HSM operation.

The observer interface receives a bounded snapshot with only a timestamp,
availability booleans, a stale count, and a fixed outcome category. Metric
implementations must preserve this low-cardinality contract and must not add
participant, approver, ceremony, key, certificate, signature, or raw-error
labels. Logs and alerts should likewise avoid sensitive payloads.

The monitor is a library component and is not itself a deployed exporter,
scheduler, dashboard, alerting service, or vendor-specific HSM telemetry
integration. The service operator must call it on a controlled schedule,
apply timeouts, alert on unavailable dependencies and stale executions, and
route uncertain outcomes to an approved dual-control reconciliation process.
Do not automatically transition a stale ceremony to another state.

## Phase 3E acceptance boundary

Repository tests cover monitor input validation and the bounded snapshot
contract. CI does not prove a live PostgreSQL outage/recovery drill, database
replication failover, HSM vendor hardware behavior, native PKCS#11 timeout
enforcement, or alert delivery. Those require institution-controlled staging
infrastructure and a selected HSM vendor/model before production acceptance.


## Phase 3F — explicit optimistic concurrency guard

The approval transaction now reads the ceremony row version while holding
`FOR UPDATE` and updates with an explicit `WHERE version = $expected`
predicate. A zero-row update is treated as a state conflict and the transaction
is rolled back, including the inserted approval row. This makes the expected
version visible in the SQL compare-and-swap contract rather than relying only
on a self-referential version subquery.

The row lock and serializable transaction remain in place: the version predicate
is an additional invariant, not a replacement for database isolation. The
existing unit tests validate payload integrity and ceremony serialization; CI
still does not exercise a real PostgreSQL server or prove multi-node fencing.
A PostgreSQL-backed integration suite and institution-controlled HA/failover
drills remain required before production acceptance.


## Phase 3G — infrastructure-independent concurrency assurance

Until a PostgreSQL service, physical server or VPS is provisioned, development
and CI use the in-memory reference store. The current test suite exercises
atomic role uniqueness and approver uniqueness with concurrent goroutines:
many distinct approvers racing for one role must yield exactly one stored
approval, and one approver racing across different roles must also yield
exactly one stored approval. These tests are suitable for Go's race detector
and require no external database or network service.

The approval audit action is named `approval_verified`: it records that the
identity/signature verifier accepted the submission before the store's atomic
uniqueness check. It does not claim that the approval was durably committed.
A separate persisted-outcome audit event should be added with a transactional
audit implementation when the durable shared store is deployed.

The in-memory store is process-local and loses state on restart. It is not
suitable for production, multi-process coordination, disaster recovery or
real HSM ceremonies. PostgreSQL and HA integration remain deferred until
infrastructure is available. No live HSM or bank operation is enabled by
these tests.
