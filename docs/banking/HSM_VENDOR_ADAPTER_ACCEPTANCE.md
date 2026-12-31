# Production HSM Adapter Acceptance Contract

The institutional SDK already contains a vendor-neutral HSM lifecycle contract in `pkg/institutional/hsm_lifecycle.go`. It intentionally has no private-key export or software fallback. This is not yet a production HSM integration: no vendor-specific PKCS#11/CloudHSM/network-HSM driver, hardware attestation flow or production key ceremony is included.

## Adapter requirements

A production adapter must implement the existing `HSMBackend` contract and prove all of the following against the exact hardware model and firmware:

- Hardware-generated, non-exportable signing keys; no software-key fallback.
- Approved algorithms and parameter profiles for each key purpose.
- Authenticated HSM session setup, TLS where applicable, role separation and least privilege.
- Safe session pooling, bounded concurrency, cancellation, timeout and device-health handling.
- Idempotent key generation bound to participant + operation ID; conflicting reuse must fail.
- Public-key retrieval and algorithm-specific signature verification after every sign operation.
- Dual-control provisioning, activation, rotation, suspension, retirement, revocation and recovery.
- Atomic durable key-state + tamper-evident audit commits, with signing leases/fencing across service instances.
- HSM outage, failover, restore, orphaned-key and partial-commit drills.
- Vendor security documentation, firmware inventory, patch process and independent review.

## Secret handling

PINs, authentication tokens, wrapping keys and vendor credentials are injected at runtime from institution-controlled secret management. They must never appear in source, test fixtures, command-line arguments, CI logs, GitHub Actions artifacts or repository files. No founder wallet material is used by the institutional HSM integration.

## Required evidence before production

1. Institution selects the HSM vendor, exact model, firmware and approved deployment topology.
2. Vendor adapter passes conformance and negative tests on real hardware.
3. Independent crypto and implementation review is complete.
4. Dual-control ceremony and recovery are witnessed and documented.
5. Key disable/revocation takes effect across every service instance.
6. Audit and key-state stores are durable, replicated and tamper-evident.
7. HA, network partition, power loss and HSM failover tests meet approved RTO/RPO.
8. Institution, security, compliance and regulator approvals are recorded where applicable.

Until these conditions are met, the HSM layer is an integration contract with test fixtures, not a production-certified HSM service.


## Shared SQL lifecycle persistence baseline

The SDK now includes `SQLKeyLifecycleStore` in
`pkg/institutional/sql_key_lifecycle_store.go` for PostgreSQL-compatible
`database/sql` drivers.

- Key metadata and lifecycle version are stored in shared SQL tables.
- Lifecycle state changes, version compare-and-swap, and the signed key-audit
  append commit in one serializable transaction.
- The audit chain stores sequence, previous hash, event, SHA-256 hash and
  Ed25519 signature. `VerifyAuditChain` checks every record and the committed
  tail; `NewKeyLifecycleManager` invokes this verifier before loading keys.
- `WithActiveKey` holds a row lock for the entire HSM signing and signature
  verification callback. A concurrent lifecycle transition must wait for the
  signing lease to finish before it can disable or revoke that key.
- The store has bounded key and audit record counts and rejects malformed
  lifecycle audit events or invalid signatures.

The constructor receives a `database/sql` connection, a public-key validator,
and an `AuditSigner`. The audit signer should use a dedicated institution-owned
HSM key and must not reuse payment-signing keys. Database TLS, credentials,
pool sizing, backups, replication, access controls and migrations are owned
by the institution. Call `EnsureSchema` only from a controlled migration
process, not automatically from every application instance.

### Operational and consistency limits

The implementation is a PostgreSQL-compatible adapter baseline, not proof of
a deployed database cluster. The deployment must use a driver whose
transaction isolation and `SELECT ... FOR UPDATE` semantics match the
contract. The current snapshot replacement is intentionally conservative and
serializes lifecycle writes; measure contention with the institution's expected
key count and signing rate before production. Long HSM operations hold a
database row lock and therefore require strict HSM deadlines, bounded
connection pools, monitoring and cancellation.

Before release, run integration tests against the exact PostgreSQL version and
driver, including two independent application processes, concurrent signing
versus revocation, serializable conflicts, primary failover, connection loss
during commit, audit tampering, backup restore and key rotation. A successful
unit test or GitHub CI run is not database or HSM certification.

### Hardware adapter boundary remains open

No vendor PKCS#11 library, CloudHSM SDK, network-HSM client, hardware
attestation, PIN/session bootstrap or physical key ceremony is included.
Those require the selected vendor, model, firmware and deployment topology.
The vendor adapter must implement `HSMBackend` and prove non-exportability,
idempotent key generation, authenticated sessions, mechanism restrictions,
health handling and no software fallback on the actual device.
