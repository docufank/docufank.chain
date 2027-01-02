# DOCUFANK Withdrawal & Custody Control (Phase 4E)

## Scope

This phase adds a policy coordinator for exchange withdrawal requests. It is a local, in-memory development reference implementation. It is not a custody system and must not be connected to customer funds.

## Implemented controls

- Requests require a non-empty idempotency key, requester identity, valid DOCUFANK destination address, positive DUF amount, and configured maximum.
- Repeating the same idempotency key and identical request returns the original request. Reusing the key with a different payload is rejected.
- Distinct idempotency keys create distinct request identifiers.
- The requester cannot approve their own request.
- Two distinct approvers are required by the default coordinator policy.
- Duplicate approvals are rejected.
- Rejected requests cannot pass the signing-readiness gate.
- Emergency pause blocks new requests, approvals, and signing-readiness checks.
- Returned approval slices are copied to prevent callers from mutating stored state.
- Concurrency is serialized within one coordinator instance.

## Signing and broadcast boundary

ReadyForSigning is only a policy decision. It does not sign, create, submit, or broadcast a transaction. There is no private-key handling in this package. A future signing service must be isolated from the node and use a real HSM or separately audited external signer.

A production signing boundary must enforce:

1. HSM-held keys with non-exportable key policy and documented key ceremony.
2. Independent authorization of the exact transaction digest and network.
3. Anti-replay checks and UTXO reservation/locking in a durable transactional store before signing.
4. Two-person approval enforced by authenticated identities, not caller-supplied strings alone.
5. Per-asset and per-destination limits, velocity controls, and required compliance screening.
6. Tamper-evident audit records for request, approval, rejection, pause, signing attempt, signer result, broadcast, and reconciliation.
7. Fail-closed behavior on HSM outage, uncertain signing result, database conflict, policy failure, or chain/network mismatch.
8. A tested emergency pause and key-compromise response procedure.

## Known limitations

- State is in-memory and disappears on restart.
- There is no persistent database, cross-process locking, distributed consensus, transactional outbox, or multi-region replication.
- Requester and approver strings are not authenticated identities.
- No UTXO reservation, balance check, fee calculation, transaction builder, HSM adapter, signature verification, broadcast, or chain reconciliation.
- The pause flag is process-local and is not a production emergency stop.
- No external security, custody, or compliance audit has been completed.

Do not enable withdrawals or represent this implementation as production custody. Production use requires a durable shared store, identity integration, HSM vendor implementation, independent audit, operational runbooks, and exchange/partner acceptance.
