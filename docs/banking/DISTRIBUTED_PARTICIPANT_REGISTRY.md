# Distributed Participant Registry

## Purpose

The participant registry is the signed trust directory used by the institutional gateway. It contains public metadata only: participant ID, trust domain, status, environment, supported rails/currencies and allowed client-certificate SHA-256 fingerprints. It must never contain endpoint credentials, private keys, account numbers or customer PII.

## Implemented

- Ed25519 signed snapshots with a domain-separated message.
- Strict record ordering, bounded record count, expiry window and monotonic version.
- Exact participant/rail/currency/environment authorization.
- Repository interface with linearizable compare-and-swap contract.
- PostgreSQL-compatible `database/sql` repository using a single-row version CAS.
- Startup restore verifies the stored snapshot signature before making it available.
- A stale gateway instance cannot overwrite a newer snapshot when the shared repository enforces CAS.

## PostgreSQL deployment contract

The host service must:
1. Configure a supported PostgreSQL driver and TLS with certificate validation.
2. Use a dedicated least-privilege DB role; only the registry writer may update the snapshot.
3. Run `EnsureSchema` through controlled migrations, or provision the schema through the institution's migration pipeline.
4. Keep signing private keys in HSM/KMS; only pinned public trust keys are loaded by the service.
5. Monitor snapshot expiry, version lag, CAS conflicts, DB availability and signing-key rotation.
6. Back up the database and retain an independently protected monotonic version anchor to detect rollback after backup restore.

The SQL implementation is PostgreSQL-specific (`BYTEA`, `TIMESTAMPTZ`, positional `$n` parameters). The caller must supply and pin a reviewed driver. No DB credentials or signing secrets are included in this repository.

## Consistency and limitations

The SQL compare-and-swap is atomic at the database row and can coordinate multiple gateway processes that use the same authoritative primary. It is not a distributed consensus protocol by itself. Production HA still requires a correctly configured replicated PostgreSQL topology, synchronous durability policy appropriate to the institution, fencing for failover, tested backup/restore and a rollback-resistant external version anchor.

The repository interface is the portability boundary for a future consensus-backed implementation. An in-memory repository in tests is not production storage.

## Operations

- A snapshot is signed offline or by an HSM-backed registry signer.
- Every instance verifies signature, expiry, version and record policy at startup.
- Updates persist with expected-version CAS before becoming visible in process memory.
- CAS conflict means another writer has advanced the registry; reload and re-authorize rather than retrying stale content.
- Expired or unavailable registry state fails closed. Do not silently use stale trust data for new payment submissions.
