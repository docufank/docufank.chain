# docufank Banking Security — Technical Roadmap

**Status:** Proposed roadmap (not an implementation or certification claim)  
**Product scope:** Both (blockchain security + independently deployable banking security)  
**Target license for new Banking Security components:** Apache License 2.0, subject to the licensing gate below  
**Repository:** docufank/docufank.chain

## 1. Product direction

docufank will develop two related but independently usable security tracks:

1. **docufank Blockchain Security** — security controls for docufank nodes, peer-to-peer transport, wallets, cryptographic operations, and ledger integrity.
2. **docufank Banking Security** — modular, open-source security services that a bank, payment processor, payment-network participant, or financial infrastructure provider can deploy without running the docufank blockchain or using DOCU.

The Banking Security track is intended to integrate through documented APIs, SDKs, and adapters. It must not require DOCU, mining, or blockchain consensus for core security functions.

Potential integration environments include core banking, digital banking, payment gateways, switching systems, and payment networks. BI-FAST compatibility may be explored through controlled assessment and sandbox work. This project does **not** claim BI-FAST participation, approval, certification, production integration, or endorsement. Any such status may be stated only after independently verifiable formal authorization and testing.

## 2. Non-negotiable engineering principles

- **Preserve V2 consensus.** Do not change V2 Genesis data, Genesis hash, monetary rules, block validation, transaction rules, or consensus behavior as part of Banking Security work.
- **Keep versions isolated.** V2 and V3 rules remain separate. Any consensus change requires an explicit versioned proposal, migration plan, tests, and review.
- **Independent operation.** Banking Security modules must be usable without a docufank node, wallet, token, or public network.
- **Fail safely.** Security components must have explicit failure modes, bounded resource use, secure defaults, and observable health states.
- **No sensitive data on-chain.** Never put customer records, account credentials, PINs, authentication secrets, full account numbers, payment payloads, or personal data on a public or shared blockchain. Store only carefully reviewed, non-sensitive integrity commitments where appropriate.
- **No homemade cryptography.** Use reviewed, maintained cryptographic libraries and published standards. Do not invent algorithms or protocol primitives.
- **Crypto agility.** Algorithms, key sizes, certificate profiles, and protocol versions must be configurable through controlled policy and migration mechanisms.
- **Human and institutional control.** Fraud scores and alerts are decision-support signals. Transaction blocking, release, or account action must follow institution-owned policy, authorization, audit, and appeal procedures.
- **Privacy and data minimization.** Use synthetic data in development; define retention, access, redaction, and deletion controls before processing real data.
- **Open standards and interoperability.** Document wire formats, API contracts, error semantics, versioning, and compatibility tests.
- **No unsupported claims.** Do not describe a module as production-ready, audited, compliant, certified, quantum-proof, or regulator-approved without evidence and a defined scope.

## 3. Proposed repository layout

The following is a target layout, not a statement that these packages already exist:

```text
internal/
  bankingsecurity/
    gateway/
    identity/
    policy/
    audit/
    secrets/
    telemetry/
  frauddetection/
    features/
    rules/
    scoring/
  cryptography/
    profiles/
    pqc/
  quantumdefense/
  p2pv2/
pkg/
  bankingapi/
  securitysdk/
  auditverify/
integrations/
  bifast/
  corebanking/
  paymentgateway/
  international/
deployments/
  docker/
  kubernetes/
  high-availability/
security/
  threat-model.md
  security-policy.md
  cryptography-policy.md
  vulnerability-disclosure.md
  incident-response.md
docs/
  BANKING_SECURITY_ROADMAP.md
  banking-architecture.md
  integration-guide.md
  compliance-mapping.md
```

Create packages incrementally. Avoid empty placeholder packages that imply functionality exists.

## 4. Implementation phases and exit criteria

### Phase 0 — Governance, scope, and security baseline

**Deliverables**
- Define product boundaries, security assumptions, supported deployment models, and explicit non-goals.
- Inventory existing cryptographic algorithms, key handling, network listeners, APIs, storage, and trust boundaries.
- Create a threat model covering external attackers, compromised endpoints, insider misuse, supply-chain compromise, denial of service, key compromise, replay, and data leakage.
- Establish secure development, vulnerability reporting, dependency review, release, and incident-response policies.
- Decide licensing scope after reviewing existing repository contributions and copyright ownership.

**Acceptance criteria**
- Threat model and data-flow diagrams reviewed.
- Every security-sensitive asset has an owner, trust boundary, and protection objective.
- No secrets, wallet files, chain databases, or real customer data are committed.
- License and dependency notices are reviewed before new modules are distributed.

### Phase 1 — Secure foundations for existing docufank components

**Deliverables**
- Review Quantum Defense guard behavior, limits, audit writer behavior, lifecycle, and concurrency.
- Review P2P V2 handshake, peer identity, message framing, size limits, timeouts, error handling, and resource exhaustion protections.
- Add fuzz tests and adversarial tests for parsers, handshake messages, and boundary conditions.
- Document the distinction between local peer quarantine and network-wide blocking.
- Keep P2P V2 isolated from legacy P2P and the V2 consensus path until a separately reviewed integration design exists.

**Acceptance criteria**
- Unit, race, fuzz-seed, and static-analysis checks pass in CI.
- Protocol tests cover malformed input, oversized messages, timeouts, replay considerations, and mismatched network identity.
- No change to V2 consensus or Genesis artifacts.
- Security limitations are documented; the module is not represented as a complete banking defense platform.

### Phase 2 — Banking Security architecture and API contracts

**Deliverables**
- Define a standalone service boundary and deployment profiles (single institution, high availability, isolated network).
- Specify versioned REST APIs and, where justified, gRPC interfaces.
- Define authentication, authorization, service identity, tenant boundaries, request IDs, idempotency, rate limits, and error contracts.
- Define policy configuration, administrative approval, audit events, health/readiness, and metrics contracts.
- Publish OpenAPI specifications and synthetic integration fixtures.

**Acceptance criteria**
- API contracts are reviewed for authentication, authorization, privacy, replay, abuse, and backward compatibility.
- A sample client can use the API without running a blockchain node.
- No real payment initiation or settlement capability is exposed in this phase.

### Phase 3 — Identity, access, secrets, and key-management adapters

**Deliverables**
- Implement pluggable identity-provider integration and service-to-service authentication.
- Implement role- and attribute-based authorization with least privilege.
- Define interfaces for HSM and KMS providers; keep key material non-exportable where supported.
- Add key rotation, revocation, lifecycle states, access logging, and emergency procedures.
- Provide development-only software test providers that cannot be mistaken for production HSM/KMS.

**Acceptance criteria**
- Positive and negative authorization tests cover tenant isolation and privilege escalation.
- Key rotation and revocation are exercised in automated tests.
- Production configuration rejects development keys and insecure defaults.
- No private keys, PINs, passwords, or long-lived secrets are logged.

### Phase 4 — Audit integrity, monitoring, and incident response

**Deliverables**
- Define structured, tamper-evident audit events with timestamps, actor identity, correlation IDs, and redaction rules.
- Provide log export to institution-managed SIEM platforms.
- Add security metrics, alert rules, health checks, and operational dashboards.
- Define retention, clock synchronization, access control, evidence export, and incident-response runbooks.
- Evaluate hash-chained audit records or external timestamping where they add value; blockchain anchoring is optional, not a prerequisite.

**Acceptance criteria**
- Audit verification detects modified, missing, or reordered records within the defined model.
- Sensitive fields are excluded or redacted by tests.
- SIEM export failure and storage exhaustion have documented, tested behavior.
- Operators can investigate a synthetic incident using documented procedures.

### Phase 5 — Fraud and anomaly detection (decision support)

**Deliverables**
- Start with explainable, deterministic rules and institution-configurable thresholds.
- Define feature schemas with strict minimization and pseudonymization.
- Add replayable synthetic datasets and evaluation metrics for false positives, false negatives, drift, and latency.
- Add human review queues and evidence trails for alerts.
- Consider statistical or machine-learning models only after baseline evaluation, governance, and bias/privacy assessment.

**Acceptance criteria**
- Every alert includes reason codes and traceable input references.
- Models or rules do not autonomously move funds or alter balances.
- Threshold changes are authorized and audited.
- Performance and error rates are measured against documented synthetic test scenarios.

### Phase 6 — Cryptographic agility and post-quantum readiness

**Deliverables**
- Produce a cryptographic inventory and migration plan for hashes, signatures, key exchange, certificates, and stored encrypted data.
- Introduce versioned cryptographic profiles and algorithm negotiation with downgrade protections.
- Evaluate standardized post-quantum algorithms and hybrid migration patterns using maintained implementations.
- Evaluate HSM/KMS and PKI support, message size, latency, interoperability, backup, and recovery implications.
- Document algorithm deprecation and emergency rotation procedures.

**Acceptance criteria**
- Algorithm changes are configuration- and version-controlled, not silently substituted.
- Interoperability and downgrade tests pass.
- Benchmarks and threat assumptions are published.
- Never claim quantum-proof security; describe the exact standardized algorithms and limitations used.

### Phase 7 — Payment-system adapters and controlled sandbox

**Deliverables**
- Build adapters only from published specifications and approved test interfaces.
- Begin with mock core-banking and payment-gateway adapters using synthetic accounts and transactions.
- Map message validation, authentication, authorization, idempotency, replay protection, audit correlation, timeout, retry, and reconciliation responsibilities.
- For any BI-FAST exploration, first obtain current official technical and participant requirements from authorized sources and engage the relevant institution/regulator through formal channels.
- Keep adapters disabled by default; require explicit institution configuration and network allowlists.

**Acceptance criteria**
- End-to-end sandbox tests use synthetic data and test credentials only.
- No connection to live BI-FAST or production banking systems without formal authorization and a separate approved change plan.
- Compatibility claims identify exact specification versions and tested scenarios.
- The adapter cannot independently settle, originate, or release real funds unless separately authorized and designed.

### Phase 8 — Independent assessment and pilot readiness

**Deliverables**
- Independent architecture and code review, penetration testing, dependency and software supply-chain assessment.
- SBOM generation, signed builds, provenance, reproducible-build work, and vulnerability response process.
- Load, resilience, failover, backup/restore, disaster-recovery, and chaos testing.
- Data-protection impact assessment and jurisdiction-specific compliance mapping with qualified institutional/legal reviewers.
- Pilot plan with scope, rollback, incident ownership, success metrics, and exit criteria.

**Acceptance criteria**
- Critical and high findings are remediated or formally risk-accepted by the deploying institution.
- Pilot runs in an isolated non-production environment with documented approval.
- Availability and recovery objectives are measured, not advertised without evidence.
- Any certification or regulatory status is stated only after the responsible authority or accredited assessor confirms it.

### Phase 9 — Stable releases and ecosystem adoption

**Deliverables**
- Publish versioned SDKs, API documentation, deployment guides, security advisories, support policy, and migration notes.
- Establish compatibility and conformance suites for adapters.
- Publish release signatures, checksums, SBOMs, and supported-version policy.
- Invite independent maintainers and institutional review without implying endorsement.
- Maintain a public roadmap and disclose known limitations.

**Acceptance criteria**
- Release artifacts are traceable to reviewed source commits.
- Upgrade, rollback, and vulnerability-response processes are documented.
- Adoption metrics distinguish downloads, test deployments, pilots, and verified production deployments.
- No institution or regulator is named as a user, partner, or approver without permission and evidence.

## 5. Cross-cutting quality gates

Every security-sensitive change should include, as applicable:

- Unit, integration, negative, property-based, fuzz, and race tests.
- gofmt, go test ./..., go vet ./..., and git diff --check.
- Static analysis, dependency vulnerability scanning, secret scanning, and license scanning.
- Threat-model update and security-focused code review.
- Bounded memory, CPU, request size, concurrency, retries, and timeouts.
- Structured logs with secrets and personal data redacted.
- Backward-compatibility tests for public APIs and protocol versions.
- Documentation of assumptions, failure modes, and operational controls.

CI success is necessary but does not equal an independent security audit or certification.

## 6. Licensing plan — Apache-2.0 target

The repository currently contains an MIT LICENSE file. This roadmap does not silently replace that license.

Before publishing Banking Security components under Apache-2.0:

1. Audit copyright ownership and contribution history for the files to be included.
2. Decide whether Apache-2.0 applies to new Banking Security modules only or to the repository as a whole.
3. Obtain the required rights/permissions for any relicensing of existing code.
4. Add the Apache-2.0 license text and clear per-directory or per-file notices as appropriate.
5. Review third-party dependencies, notices, patents, and license compatibility.
6. Document the exact licensing boundary in the repository.

Do not label existing MIT-licensed code as Apache-2.0 without completing this review. Do not mix licenses ambiguously.

## 7. Explicit exclusions and safety boundaries

- No changes to V2 Genesis, V2 monetary policy, V2 block validation, or V2 consensus as part of this roadmap.
- No assumption that Banking Security requires DOCU, mining, or blockchain operation.
- No storage of customer secrets or raw payment data on-chain.
- No production banking or payment-network connections in development or CI.
- No live transaction execution, settlement, or fund custody in the initial phases.
- No claims of BI-FAST integration, participation, certification, Bank Indonesia approval, or endorsement without formal evidence.
- No claims of global banking compliance or quantum-proof security.
- No automatic IP bans or uncontrolled network scanning.

## 8. Immediate next implementation sequence

1. Complete and verify the existing Quantum Defense / P2P V2 pull request and CI independently of this roadmap.
2. Add Phase 0 security governance documents and perform the repository cryptography/data-flow inventory.
3. Review current Quantum Defense and P2P V2 code against Phase 1 criteria.
4. Design Banking Security API contracts before implementing gateway services.
5. Implement a standalone local sandbox with synthetic identities and transactions.
6. Add identity/policy/audit foundations before fraud detection or payment adapters.
7. Start any payment-network adapter only after the relevant official specifications and authorization path are confirmed.

**Current state:** This document is a proposed roadmap. The phases above are future work unless a specific implementation, test, audit, integration, or approval is separately evidenced.


## 11. Health & Medical Security track

This track is independently deployable and does not require DOCU, mining, or blockchain consensus.

### Phase H1 — Privacy-preserving security signal engine

**Initial implementation:** `internal/healthsecurity` provides an in-memory, bounded, deterministic risk assessment engine for metadata-only events.

**Current prototype behavior**
- Scores large authorized exports, repeated denied access, privileged actions without MFA, and unknown/untrusted source signals.
- Returns a bounded risk score, severity, reason codes, and a recommendation for authorized security review.
- Separates event histories by tenant and opaque actor reference.
- Applies a configurable time window, event-age validation, and actor-capacity limit.
- Does not persist events, inspect patient data, block access, control devices, or make clinical decisions.

**Acceptance gates before integration**
- Run unit tests, race detector, fuzzing for validation boundaries, and static analysis in CI.
- Review memory bounds under sustained high-cardinality event streams; add per-actor event caps and backpressure policy.
- Define a trusted pseudonymization boundary and ensure direct identifiers never enter telemetry.
- Add durable audit integration only behind an explicit interface, with redaction, retention, access controls, and failure semantics.
- Conduct privacy threat modeling and independent security review before handling real health data.

### Phase H2 — Medical-device security telemetry

- Define device identity and enrollment interfaces without collecting unnecessary patient identifiers.
- Validate signed firmware/software inventory and device configuration attestations where supported by manufacturers.
- Model device telemetry with strict schemas, size limits, authentication, replay resistance, and bounded ingestion.
- Detect suspicious configuration changes and unusual communication patterns as alerts only.
- Never autonomously change therapy settings or interrupt safety-critical operation; require manufacturer-compatible controls, clinical engineering review, and a validated safety case.

### Phase H3 — Health-data protection and interoperability

- Define data classification, purpose limitation, consent/legal-authority checks, retention, deletion, and emergency access.
- Keep clinical payloads in institution-controlled systems; use encryption in transit and at rest and institution-controlled key management.
- Design interoperable APIs only after selecting standards and jurisdiction-specific governance requirements.
- Use synthetic datasets for development and testing; prevent real patient data from entering public issue trackers, CI logs, and sample fixtures.

### Phase H4 — Data-exfiltration detection and incident response

- Detect bulk reads/exports, unusual query patterns, abnormal service identities, and suspicious administrative activity.
- Provide reason-coded alerts, case evidence references, and institution-approved response playbooks.
- Support session/token revocation and integration isolation only through explicit institution-owned authorization and audited workflows.
- Use lawful, authorized threat-intelligence providers for external leak or illicit-market signals; do not scrape or access criminal systems unlawfully.
- Do not promise complete prevention, universal dark-market visibility, or automatic removal of already copied data.

### Phase H5 — Clinical workflow intelligence and validation

- Begin with non-diagnostic workflow assistance, data-quality checks, and explainable alerts.
- Require qualified human review and document intended use, limitations, and failure modes.
- Any diagnostic, treatment recommendation, or safety-critical device-control capability requires a separate clinical validation, risk-management, and regulatory assessment before deployment.

### Health track release gates

No health-security component may be described as clinically validated, a medical device, production-ready, or regulator-approved without evidence for the exact version, intended use, deployment, and jurisdiction. Blockchain anchoring is optional and must never expose patient records, national identifiers, biometrics, or linkable personal metadata.
