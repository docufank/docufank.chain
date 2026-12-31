# Phase 6D — Tamper-Evident Audit and Disaster-Recovery Baseline

## Signed append-only audit chain

AuditLog implements the existing AuditSink contract, so it can be supplied
directly to NewAuthorizer. It writes a local append-only JSONL chain. Each record includes a
monotonic sequence, previous-record hash, structured authorization event,
SHA-256 record hash, and Ed25519 signature. The hash uses a versioned
DOCUFANK domain separator. Appends are serialized within one process, written
with append semantics, fsynced, and only then acknowledged.

On open, the complete file is verified: sequence continuity, previous-hash
linkage, strict JSON fields, event bounds, hash and signature. Mutation,
reordering, deletion, truncation, malformed records, or a signing-key mismatch
fails closed. A write/sync/close error poisons the writer instance; the file size is capped
at 64 MiB and further writes are rejected before exceeding that limit. Operators
must stop writes and verify/recover the file rather than continue appending
after a possibly partial record.

The signing key is injected through the AuditSigner interface at runtime.
Its public key is pinned by the institution, and every returned signature is
verified before persistence. A vendor HSM/signing-service adapter can implement
this interface; the SDK does not implement a vendor driver or key ceremony.
Tests use ephemeral software keys only.

## Encrypted, signed backup and restore

CreateEncryptedAuditBackup first verifies the source chain, encrypts it using
AES-256-GCM with a caller-supplied 32-byte key, hashes the ciphertext, and
signs a versioned backup manifest with Ed25519. Backup files are written with
owner-only permissions and no-overwrite semantics.

RestoreEncryptedAuditBackup checks the trusted signer, manifest signature,
ciphertext hash, AES-GCM authentication tag, and every audit-chain record
before restoring. It refuses to overwrite an existing destination. The encryption key is caller-supplied and the signing operation uses
AuditSigner; production key retrieval, rotation, separation of duties, and
escrow/recovery belong to the institution's KMS/HSM policy. Keep backup copies in a separate failure domain and test key recovery.

## Operational and production boundaries

- This is a single-process local file implementation, not a distributed,
  immutable/WORM storage service. Multiple writers or replicas must not share
  this file. Production requires a transactional audit service or WORM/object
  lock storage, independent replication, access separation, trusted time,
  monitoring, retention policy, and externally anchored checkpoints.
- Signed checkpoints are supported by AuditLog.CreateCheckpoint and
  VerifyAuditLogWithCheckpoint. Export checkpoints to a separately controlled
  WORM/immutable system on a defined schedule; verification detects truncation
  before the latest trusted checkpoint and sequence/tail regressions. A suffix
  written after the most recent external checkpoint is not protected against
  truncation until a newer checkpoint is independently anchored.
- Backups are limited to 64 MiB of source audit data in this implementation.
  Plan rotation/segmentation and retention before growth approaches this cap.
- AES-GCM key material is never persisted by these functions. A caller must
  obtain it from an approved KMS/HSM and must not use a password or wallet
  private key as a substitute. Audit signing is delegated to AuditSigner.
- This phase backs up the audit log only. It does not yet provide a coordinated
  atomic backup of idempotency state, HSM metadata, participant registry,
  encryption keys, or application databases.
- Restore drills, multi-region replication, measured RTO/RPO, independent
  security assessment, and institution approval remain release gates.
- No live BI-FAST, BI-RTGS, SWIFT or production transport is enabled.

## Test coverage

Tests cover append/reopen, chain verification, record mutation, truncation,
signed checkpoint verification and anchored suffix-truncation detection,
wrong signing key, invalid events, encrypted backup/restore, wrong encryption
key, backup tampering, and no-overwrite restore behavior.
