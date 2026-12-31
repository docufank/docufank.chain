# DOCUFANK Institutional Integration SDK — Security Baseline

**Status:** implementation baseline / sandbox only  
**Branch:** `feat/institutional-integration-sdk`  
**Scope:** bank-agnostic and rail-agnostic integration contracts, security controls, assurance gates, and release sequencing.

> This is an engineering baseline, not a claim of ISO certification, regulatory approval, penetration-test completion, or production readiness. The public Go SDK in this release intentionally exposes sandbox submission only. No production payment connector is shipped.

## 1. Design objective

DOCUFANK provides a neutral integration layer for banks, payment institutions, fintechs, custodians, and other regulated entities. It must not require a single bank, HSM vendor, jurisdiction, or payment rail.

The integration SDK is an adapter boundary. It does not change DOCUFANK V2 consensus, genesis, monetary policy, UTXO rules, or founder wallet. Payment instructions and institutional customer data remain outside the chain unless a future, separately reviewed protocol explicitly defines a privacy-preserving commitment.

## 2. Standards and control references

Use these as control-design references and verify their current revisions at each release. A reference is not evidence of conformance.

| Area | Reference baseline | Application |
|---|---|---|
| Enterprise cybersecurity governance | NIST Cybersecurity Framework 2.0 | Govern, Identify, Protect, Detect, Respond, Recover outcomes |
| Security and privacy controls | NIST SP 800-53 Rev. 5, Release 5.2.0 | Access control, audit, configuration, incident response, contingency, supply chain |
| Key management | NIST SP 800-57 Part 1 Rev. 5 | Key lifecycle, protection, rotation, compromise and recovery |
| Zero trust | NIST SP 800-207 | No implicit trust based on network location; authenticate and authorize each access |
| ISMS | ISO/IEC 27001:2022 and applicable amendments | Risk management, asset ownership, policies, audit and continual improvement |
| Cryptographic modules | FIPS 140-3 / ISO/IEC 19790 validation where required by the institution | Select and verify certified HSM/cryptographic modules; do not infer certification from a vendor claim |
| Application security | OWASP ASVS (pin a reviewed version in each implementation release) | Authentication, authorization, validation, cryptography, logging, API and error handling |
| Payment message interoperability | ISO 20022 plus participant usage guidelines | Validate message schema and participant-specific business rules |
| Business continuity | ISO 22301 and institution-specific resilience requirements | Recovery objectives, exercises, continuity and crisis communication |

Official references:
- NIST CSF: https://www.nist.gov/cyberframework
- NIST SP 800-53 Rev. 5: https://csrc.nist.gov/pubs/sp/800/53/r5/upd1/Final
- NIST SP 800-57 Part 1 Rev. 5: https://csrc.nist.gov/pubs/sp/800/57/pt1/r5/final
- NIST SP 800-207: https://csrc.nist.gov/pubs/sp/800/207/final
- ISO/IEC 27001:2022: https://www.iso.org/standard/27001
- NIST FIPS 140-3 CMVP: https://csrc.nist.gov/Projects/cryptographic-module-validation-program/fips-140-3-standards
- OWASP ASVS: https://owasp.org/www-project-application-security-verification-standard/
- ISO 20022: https://www.iso20022.org/

## 3. Security architecture requirements

### 3.1 Identity, access and trust

- Require mutually authenticated service identity for institution-to-connector links when the participant profile supports it.
- Use short-lived credentials, audience restriction, explicit issuer validation, rotation, and revocation.
- Enforce least privilege, per-rail scopes, per-participant scopes, and per-operation authorization.
- Separate human operator, service identity, signing identity, and reconciliation identity.
- Require strong MFA and two-person approval for sensitive operator actions.
- Deny by default. No wildcard participant, key, rail, or administrative permissions.
- Treat network location, IP allowlists, and private networks as defense-in-depth, never as identity.

### 3.2 Payment integrity and replay resistance

- Use a versioned canonical encoding and domain-separated digest.
- Bind the digest to rail, participant, amount, currency, party tokens, payload commitment, idempotency key, expiry, and protocol version.
- Verify the digest and all required signatures before calling a transport.
- Require BIP-340 and BLS evidence under the currently pinned bridge profile; keep independent signer/key IDs and participant bindings.
- Check key status, activation window, revocation, algorithm profile, and policy at verification time.
- Enforce idempotency at the durable receiving adapter. Same key + same digest returns the original reference; same key + different digest is rejected.
- Treat timeout as **Unknown**, never as proof of failure. Resolve status before retrying.
- Use authoritative participant receipts for settlement status. Chain confirmation is not bank settlement.

### 3.3 Cryptographic key custody

- Generate and use private keys inside institution-controlled HSMs or approved signing services.
- Never place private keys, seeds, PINs, recovery material, or raw HSM credentials in source, Git, CI, environment dumps, application logs, or blockchain state.
- Keep public-key registration separate from key generation and private-key operations.
- Require dual control for activation, rotation, export exceptions, recovery, suspension, and revocation.
- Maintain immutable key identifiers, algorithm/ciphersuite, participant binding, status, validity, approver identities, and audit evidence.
- Define compromise response and emergency revocation before production.
- Validate the exact HSM model, firmware, module certificate, operational mode, and approved mechanisms with the institution. A generic HSM interface is not a certified HSM integration.
- Do not silently downgrade from HSM signing to software private keys.
- Keep BLS PoP validation mandatory before a key is eligible for fast aggregate verification. Reassess the pinned BLS specification and cross-implementation interoperability before production.

### 3.4 Data protection and privacy

- SDK request fields are opaque references and cryptographic commitments, not customer account numbers or names.
- Keep PII, account data, sanctions screening details, and bank credentials in the institution's governed environment.
- Encrypt data in transit and at rest using institution-approved profiles; protect backups and recovery copies equivalently.
- Apply data minimization, retention limits, purpose limitation, deletion/legal hold processes, and privacy impact review.
- Never put secrets or payment PII into telemetry, exception strings, tracing attributes, or audit metadata.
- Hashes are not automatically anonymous; low-entropy or guessable fields must not be hashed as a substitute for tokenization.

### 3.5 API and operational resilience

- Apply request size limits, strict parsing, schema validation, bounded concurrency, deadlines, rate limits, and backpressure.
- Use circuit breakers and bulkheads per participant and per rail; avoid one participant exhausting shared resources.
- Make retries explicit, bounded, and safe only when idempotency is guaranteed.
- Separate accepted, rejected, unknown, and settled states.
- Persist idempotency and audit events durably before acknowledging operations where required by the integration contract.
- Use authenticated, integrity-protected audit logs with synchronized time, restricted access, retention, and alerting.
- Define RTO/RPO per institution; test backup restoration, regional failure, key service outage, and reconciliation recovery.
- Never silently convert reconciliation mismatches into success.

### 3.6 Secure software supply chain

- Pin Go toolchain and dependencies; review dependency changes and vulnerability advisories.
- Run formatting, unit tests, race tests, fuzz tests for parsers/encoders, static analysis, dependency scanning, secret scanning, and reproducible build checks.
- Generate an SBOM and retain build provenance for release candidates.
- Require code-owner review for cryptography, HSM, payment state machine, authorization, and production transport changes.
- Sign release artifacts and verify signatures before deployment.
- Keep CI permissions read-only by default; isolate release signing from ordinary test jobs.
- Treat test success as evidence for tested properties only, not as certification or a proof of security.

## 4. Public SDK contract

The initial public package is `github.com/docufank/docufank.chain/pkg/institutional`. Payment rails and message standards are separate concepts: BI-FAST and BI-RTGS are rail identifiers; ISO 20022 is a message standard/profile, not a payment rail.

- `NewSandboxClient` requires an explicit verifier and a transport that declares `SandboxOnly() == true`.
- `Submit` validates the request, expiry, digest, signature evidence shape, and verifier result before invoking the sandbox transport.
- Digest encoding is versioned, domain-separated, and length-prefixed.
- The SDK accepts opaque party tokens and a SHA-256 commitment; it does not accept account numbers or private keys. Its initial rail identifiers are BI-FAST, BI-RTGS, and OTHER; ISO 20022 conformance belongs to the message-mapping profile.
- `NewProductionClient` always returns `ErrProductionUnavailable`.
- The SDK does not contain a network client, bank endpoint, credential loader, HSM driver, or production transport.
- The transport implementation is an explicit trust boundary and must be independently reviewed. The `SandboxOnly()` marker is an assertion by the adapter author, not cryptographic proof that the destination is a sandbox; deployment policy and endpoint review remain mandatory.

## 5. Implementation phases and release gates

### Phase 1 — Public SDK and protocol contract

- Public Go package, request validation, canonical digest, evidence verification hook, sandbox-only transport.
- Golden digest vectors, malformed input tests, expiry tests, context cancellation tests, fuzz tests.
- No live network transport.

**Exit gate:** API contract reviewed; deterministic vectors and fail-closed tests pass.

### Phase 2 — Institutional identity and authorization

Implemented baseline in `pkg/institutional/identity.go` and `authorization.go`:

- Bind a completed, chain-verified mTLS connection to one SPIFFE-style URI SAN and return a sealed identity value that external callers cannot construct:
  `spiffe://{trust-domain}/participants/{participant}/services/{service}`.
- Require a configured certificate revocation checker; revoked certificates and unavailable revocation status both fail closed.
- Check certificate validity, client-auth EKU, verified-chain leaf binding, and exact trust domain.
- Enforce exact participant + service + rail + action grants. Wildcards and duplicate grants are rejected.
- Require an audit sink for every authorization decision. Audit failure denies access; audit fields are bounded and omit untrusted malformed identifiers.
- Key rotation and participant-administration actions are denied by the ordinary authorization method and must use the dual-approval authorization path.
- Provide a dual-approval verification contract requiring two distinct approver identities bound to the same participant, operation, digest, and expiry. Key rotation and participant-administration actions cannot pass through ordinary authorization without this gate.

**Important integration boundary:** this package does not create the TLS listener or configure the institution's CA roots. The hosting service must use `tls.RequireAndVerifyClientCert`, institution-approved `ClientCAs`, secure TLS versions/ciphers, and pass the actual completed connection state. Certificate revocation checking, durable tamper-evident audit storage, institutional approver-role verification, participant registry distribution, and credential rotation operations still require institution-specific adapters. The SDK's interfaces and tests do not constitute an mTLS deployment or a certified IAM implementation.

**Exit gate:** negative authorization tests, credential rotation/revocation drills, durable audit review, and independent review of the TLS termination boundary.

### Phase 3 — HSM and key lifecycle adapters

**Implemented SDK contracts** in `pkg/institutional/hsm_lifecycle.go`:

- Vendor-neutral `HSMBackend` exposes health, key generation, public-key retrieval and signing. It has no private-key export method and no software-signing fallback.
- Provisioning requests an HSM key in the disabled state and registers only public metadata as `Pending`; activation is a separate dual-approved operation. Suspension, retirement and revocation disable the HSM key; reactivation commits the approved state before enabling it in the HSM, failing closed if enablement fails.
- Lifecycle states are `Pending`, `Active`, `Suspended`, `Retired`, and terminal `Revoked`, with explicit transition rules.
- Every provisioning and state transition requires two distinct approvals bound to the participant, operation ID, key ID, algorithm and target state; the approver IDs and operation digest are committed with the audit event.
- HSM key generation must be idempotent for a participant + operation ID and reject reuse with different parameters.
- `KeyLifecycleStore.Commit` must atomically persist state and its tamper-evident audit event. The store's `WithActiveKey` contract must hold a read lease/transaction through signing so a concurrent revocation or suspension cannot commit while a signature is being produced.
- Signing re-reads active state, checks HSM health, compares the HSM public key with the registered key, and verifies the returned signature before releasing it.
- HSM failures, key mismatch, invalid signatures and unavailable storage fail closed. If HSM generation succeeds but durable registration fails, the operation reports an orphaned HSM key for manual reconciliation; it does not silently delete or export key material.
- Tests cover approval gating, lifecycle transitions, signing, revoked-key denial, HSM outage, public-key mismatch, and orphaned provisioning.

**Integration boundaries / not implemented:** there is no vendor-specific PKCS#11, CloudHSM, network-HSM, hardware provisioning adapter, or verified hardware key-attestation flow; no hardware attestation or key ceremony implementation; no production durable database/audit adapter; and no HSM HA/failover certification. The in-memory store and fake HSM used in tests are test fixtures only. Production adapters must implement atomic audit/state commits and signing leases across all service instances, enforce institution-specific approver roles, validate public keys and signatures using the pinned crypto profiles, and be tested against the actual HSM model/firmware.

**Exit gate:** vendor and institution approve key custody; real HSM key ceremony, dual-control, recovery, revocation and failover drills pass; independent crypto and adapter review passes; no software-key fallback.

### Phase 4 — ISO 20022 interoperability baseline

**Implemented SDK mapping contracts** in `pkg/institutional/iso20022.go`:

- Versioned profile metadata explicitly declares message definition, business service, settlement method/date, charge bearer, currency and currency exponent. The SDK never infers settlement date or currency precision.
- Builds separate `head.001.001.02` Business Application Header and `pacs.008.001.08` Document payloads.
- Resolves debtor and creditor names/accounts/BICs through an off-chain participant resolver; opaque tokens are not copied into XML or chain metadata.
- Parses bounded, single-transaction `pacs.002.001.10` status reports, checks namespace and supported status values, rejects DTD/entity declarations and trailing XML documents.
- Builds `pacs.004.001.09` return messages only from explicit original bank-message references, amount, currency and return reason; a blockchain event alone never triggers a bank return.
- Requires an injected `ISO20022SchemaValidator` for the exact BAH and message definition before returning or accepting XML. Missing validator, XSD error, invalid profile or malformed references fail closed.
- Tests cover BAH/pacs.008 mapping, off-chain party resolution, IDR precision, XSD failure, pacs.002 status parsing and parser negative cases, and pacs.004 original-reference requirements.

**Important conformance boundary:** the repository does not bundle or claim validation against official ISO XSD files or any bank/BI usage guideline. The test validator is a fake fixture and does not perform XSD validation. No participant-specific BAH rules, supplementary data, clearing-system extensions, scheme-specific status mapping, multi-transaction batches, or certified parser/serializer are included. Production use requires version-pinned official XSDs, participant usage guidelines, an independently reviewed validator, real sample messages, and participant positive/negative certification packs.

**Exit gate:** exact participant XSD and usage-guideline validation, including official sample messages and business-rule certification. A generic ISO 20022 mapping is not enough.

### Phase 5 — Rail adapters and sandbox certification

- Separate adapter per rail and participant.
- Explicit environment configuration, certificate pinning/rotation, timeouts, idempotency and status inquiry.
- BI-FAST and BI-RTGS official sandbox testing only after authorized access.
- No shared assumptions between different payment rails.

**Exit gate:** official sandbox evidence and participant sign-off. No production switch in this phase.

### Phase 6 — Resilience and security assurance

- Load, soak, chaos, failover, backup restore, key service outage and network partition tests.
- Replay, duplicate, altered payload, invalid signature, revoked key, stale certificate, privilege escalation and parser fuzz testing.
- Independent penetration test, threat model review, remediation and retest.
- Settlement reconciliation and exception operations drills.

**Exit gate:** approved risk acceptance, tested RTO/RPO, zero unresolved critical/high findings, independent report.

### Phase 7 — Production authorization

- Participant agreement, regulator/central-bank approvals where applicable, legal/compliance/privacy review.
- Production architecture and operational runbooks signed by the participant.
- Segregated production deployment, monitored canary, rollback and emergency stop.
- Independent release approval.

**Exit gate:** all prerequisites documented. Production remains disabled until then.

## 6. Mandatory negative tests

At minimum, the SDK and adapters must prove that:

- expired, malformed, oversized, or unsupported requests never reach a transport;
- changed payload under a reused idempotency key is rejected;
- invalid, mismatched, expired, revoked, or unknown signing keys fail closed;
- missing dual approval blocks sensitive key operations;
- verifier errors, HSM timeouts, and unavailable crypto backends do not trigger software-key fallback;
- timeouts produce Unknown and do not trigger blind duplicate payment submission;
- participant/rail scope mismatch is denied;
- malformed ISO 20022 messages fail schema and business-rule validation;
- reconciliation mismatch is visible and cannot be marked settled automatically;
- cancellation/deadline propagation prevents new submissions;
- logs and traces contain no PII, credentials, or key material.

## 7. Explicit non-goals for this release

- No live BI-FAST, BI-RTGS, SWIFT, Fedwire, SEPA, or other payment rail connection.
- No real money movement or settlement claim.
- No claim of ISO, NIST, FIPS, PCI DSS, Bank Indonesia, or bank certification.
- No production-grade HSM vendor integration or institutional IAM integration.
- No claim that BLS draft-profile implementation is a final IETF standard.
- No modification to DOCUFANK V2 consensus, genesis, supply, founder wallet, or private keys.

## 8. Security sign-off checklist

- [ ] Threat model and data-flow review approved.
- [ ] Participant identity and least-privilege policy tested.
- [ ] mTLS listener requires verified client certificates and uses reviewed trust roots.
- [ ] Certificate revocation source, durable audit sink, and institutional dual-approval verifier are deployed and tested.
- [ ] Key lifecycle and dual-control procedures exercised against the approved HSM and durable transactional store.
- [ ] HSM public-key binding, signing leases, revocation fencing, orphan-key reconciliation, and no-fallback behavior independently tested.
- [ ] HSM model, firmware and certificate evidence verified.
- [ ] Crypto implementation independently reviewed and cross-tested.
- [ ] ISO 20022 participant profile validated against version-pinned official XSDs and participant usage guidelines.
- [ ] Idempotency, replay, timeout and reconciliation tests passed.
- [ ] Load, failover, recovery and incident exercises passed.
- [ ] Independent penetration test findings remediated and retested.
- [ ] Legal, privacy, compliance, regulator and participant approvals documented.
- [ ] Production kill switch, rollback, monitoring and on-call ownership tested.


### Phase 6D — Tamper-evident audit and audit-log recovery baseline

Implemented baseline in `pkg/institutional/audit_log.go` and
`pkg/institutional/disaster_recovery.go`:

- `AuditLog` implements `AuditSink` and can be supplied directly to
  `NewAuthorizer`.
- Each record has a monotonic sequence, previous-record hash, structured
  authorization event, domain-separated SHA-256 hash and Ed25519 signature.
- Signing is injected through `AuditSigner`; the SDK verifies each returned
  signature before append. A production adapter can delegate signing to an
  institution-controlled HSM.
- Appends are serialized in-process, written with append semantics, fsynced,
  and acknowledged only after durable write. I/O failure poisons the writer.
- Startup verification rejects altered, reordered, truncated, malformed or
  incorrectly signed records. File growth is capped at 64 MiB.
- Audit-only backups use AES-256-GCM encryption and a signed manifest.
  Restore verifies signer trust, manifest, ciphertext authentication and the
  entire audit chain before creating a new destination without overwriting it.
- Signing and encryption key material is injected and is never persisted by
  these helpers. Test fixtures use ephemeral software keys.

**Boundaries:** this remains a single-process local file baseline, not WORM,
multi-node, multi-region or independently anchored storage. The hash chain
cannot prove that its newest suffix was not removed without a trusted external
checkpoint. Backup currently covers only the audit log, not a coordinated
snapshot of idempotency state, HSM metadata or participant registry. Production
requires external checkpoints, replicated/WORM storage, KMS/HSM adapters,
retention and monitoring policy, restore drills, measured RTO/RPO and
independent security review.
