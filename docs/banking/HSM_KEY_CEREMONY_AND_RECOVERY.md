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
