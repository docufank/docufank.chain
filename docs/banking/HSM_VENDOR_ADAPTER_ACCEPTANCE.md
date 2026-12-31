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
