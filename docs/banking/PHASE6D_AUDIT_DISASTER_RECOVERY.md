# Phase 6D — Tamper-Evident Audit and Disaster-Recovery Baseline

## Signed append-only audit chain

AuditLog implements a local append-only JSONL chain. Each record includes a
monotonic sequence, previous-record hash, structured authorization event,
SHA-256 record hash, and Ed25519 signature. The hash uses a versioned
DOCUFANK domain separator. Appends are serialized within one process, written
with append semantics, fsynced, and only then acknowledged.

On open, the complete file is verified: sequence continuity, previous-hash
linkage, strict JSON fields, event bounds, hash and signature. Mutation,
reordering, deletion, truncation, malformed records, or a signing-key mismatch
fails closed. A write/sync/close error poisons the writer instance; operators
must stop writes and verify/recover the file rather than continue appending
after a possibly partial record.

The signing key is injected at runtime. Keep it in an institution-controlled
HSM/signing service; never store it in this repository or alongside the log.
The SDK does not implement a vendor HSM adapter or key ceremony.

## Encrypted, signed backup and restore

CreateEncryptedAuditBackup first verifies the source chain, encrypts it using
AES-256-GCM with a caller-supplied 32-byte key, hashes the ciphertext, and
signs a versioned backup manifest with Ed25519. Backup files are written with
owner-only permissions and no-overwrite semantics.

RestoreEncryptedAuditBackup checks the trusted signer, manifest signature,
ciphertext hash, AES-GCM authentication tag, and every audit-chain record
before restoring. It refuses to overwrite an existing destination. Encryption
and signing keys are caller-supplied; production key retrieval, rotation,
separation of duties, and escrow/recovery belong to the institution's KMS/HSM
policy. Keep backup copies in a separate failure domain and test key recovery.

## Operational and production boundaries

- This is a single-process local file implementation, not a distributed,
  immutable/WORM storage service. Multiple writers or replicas must not share
  this file. Production requires a transactional audit service or WORM/object
  lock storage, independent replication, access separation, trusted time,
  monitoring, retention policy, and externally anchored checkpoints.
- A hash chain detects edits relative to a trusted key and known checkpoint;
  it cannot by itself prove that an attacker with write access did not truncate
  the newest suffix. Export signed checkpoints to a separately controlled
  system and alert on sequence/tail regressions.
- Backups are limited to 64 MiB of source audit data in this implementation.
  Plan rotation/segmentation and retention before growth approaches this cap.
- AES-GCM key and Ed25519 signing key are never persisted by these functions.
  A caller must obtain them from an approved HSM/KMS and must not use a
  password or a wallet private key as a substitute.
- This phase backs up the audit log only. It does not yet provide a coordinated
  atomic backup of idempotency state, HSM metadata, participant registry,
  encryption keys, or application databases.
- Restore drills, multi-region replication, measured RTO/RPO, independent
  security assessment, and institution approval remain release gates.
- No live BI-FAST, BI-RTGS, SWIFT or production transport is enabled.

## Test coverage

Tests cover append/reopen, chain verification, record mutation, truncation,
wrong signing key, invalid events, encrypted backup/restore, wrong encryption
key, backup tampering, and no-overwrite restore behavior.
