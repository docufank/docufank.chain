# docufank

**Open-Source Blockchain, Banking Security, and Health Data Security Infrastructure**

docufank is an open-source project built with Go (Golang), combining an independently developed blockchain implementation with planned, independently deployable security platforms for banking, healthcare, medical-device environments, and protection of sensitive public-service data.

The project follows three complementary development tracks:

1. **docufank Blockchain Security** — blockchain, wallet, cryptographic, document-integrity, and peer-to-peer security.
2. **docufank Banking Security** — modular security services for financial institutions and payment infrastructure, usable without operating the docufank blockchain or using DOCU.
3. **docufank Health & Medical Security** — planned medical-device security, health-data protection, clinical workflow intelligence, and privacy-preserving verification.

These are development directions and roadmap capabilities, not claims that every feature is already implemented, clinically validated, certified, or production-ready.

> **Important:** docufank does not claim BI-FAST integration, participation, approval, certification, or endorsement. It also does not claim medical-device approval, clinical validation, or regulatory certification. Those require separate technical evidence and formal institutional and regulatory processes.

## Project Highlights

### Existing blockchain foundation

- Go-based blockchain architecture.
- Proof of Work components and transaction/state processing.
- SHA-256 hashing and Ed25519 digital-signature functionality in the existing project.
- Wallet and key-management components.
- Document authenticity workflows based on cryptographic hashes and signatures.
- Existing P2P networking implementation.
- JSON-RPC and local data-persistence components.

### Security development foundations

The repository's security development track includes:

- **Quantum Defense:** a local guard foundation for observing defined peer threats, applying thresholds, and temporarily quarantining peers.
- **P2P V2 transport foundation:** a versioned, network-identity-aware JSON-line handshake with bounded message sizes and timeouts.
- **Security tests and documentation:** tests and design notes for the above foundations.

These components are foundations, not a complete production network-defense, banking-security, or healthcare-security product. P2P V2 is not a complete node, block synchronization system, or production banking/medical integration.

## Banking Security Vision

The Banking Security track aims to provide reusable, open-source security components for banks, payment processors, digital banking platforms, and financial infrastructure providers.

A key design principle is **blockchain optionality**: an institution should be able to deploy Banking Security without running a docufank node, holding DOCU, or participating in mining or blockchain consensus.

### Planned banking capabilities

| Capability | Intended function | Status |
|---|---|---|
| Banking Security Gateway | API authentication, authorization, request validation, rate limits, and replay protection | Planned |
| Fraud & Anomaly Detection | Explainable rules and alerts for unusual activity | Planned |
| Enterprise Identity & Access | Service identity, least-privilege access, and tenant isolation | Planned |
| Key Management Integration | HSM/KMS interfaces, key rotation, and revocation workflows | Planned |
| Tamper-Evident Audit | Verifiable security events and audit-log export | Planned |
| Security Monitoring | Metrics, alerting, health checks, and SIEM integration | Planned |
| Cryptographic Agility | Versioned cryptographic profiles and controlled algorithm migration | Planned |
| Post-Quantum Readiness | Evaluation of standardized post-quantum cryptography and hybrid migration | Planned |
| Payment-System Adapters | Controlled adapters for core banking and payment environments | Planned |
| Security SDK and APIs | Documented integration interfaces for external applications | Planned |

## Health & Medical Security Vision

The Health & Medical Security track is intended to help healthcare providers, hospitals, laboratories, medical-device operators, and authorized public-health institutions protect sensitive health information and improve the security and reliability of connected medical systems.

It is designed as a separate service platform. Healthcare organizations should be able to use its security controls without operating a blockchain node or using DOCU.

### Planned medical and health-data capabilities

| Capability | Intended function | Status |
|---|---|---|
| Medical Device Security | Device identity, secure enrollment, access control, firmware integrity checks, and device activity monitoring | Planned |
| Medical Device Intelligence | Analyze device telemetry and operational patterns to flag anomalies, faults, unsafe configurations, and potential cyber incidents | Planned |
| Clinical Workflow Intelligence | Assist authorized professionals with organizing information, identifying data inconsistencies, and surfacing review alerts | Planned |
| Health Data Protection | Encryption, access policies, consent-aware sharing, retention controls, and audit trails | Planned |
| Health Information Interoperability | Secure APIs and adapters for authorized health information systems and clinical platforms | Planned |
| Medical Document Integrity | Verify the integrity and provenance of selected medical documents using cryptographic proofs | Planned |
| Health Threat Detection | Detect suspicious access, bulk exports, unusual queries, compromised accounts, and possible data exfiltration | Planned |
| Incident Response | Support containment, credential revocation, evidence preservation, and coordinated incident handling | Planned |
| Privacy-Preserving Analytics | Explore aggregated or de-identified analysis with safeguards against re-identification | Planned |
| Global Verification Framework | Enable authorized cross-border verification of integrity and provenance without publishing patient records | Planned |



### Initial Health Security prototype

The repository now includes an early, executable **metadata-only risk engine** in `internal/healthsecurity`. It produces explainable risk scores for selected security signals, isolates histories by tenant and pseudonymous actor reference, and routes high-risk events to human security review. This is a prototype foundation—not AI/ML, not a clinical decision system, and not a complete healthcare security platform. See [the package documentation](internal/healthsecurity/README.md).

### Medical-device intelligence and clinical safety

The intended system may analyze authorized device telemetry, software/firmware integrity signals, configuration changes, connectivity patterns, and operational events. It can provide alerts and decision-support information to qualified staff.

- It is **not** a substitute for clinicians, medical judgment, or manufacturer safety instructions.
- It must not autonomously change therapy settings, deliver treatment, or control safety-critical devices without a separately validated and authorized safety architecture.
- Clinical decision-support functions require clinical evaluation, documented intended use, human oversight, and applicable regulatory review before real-world clinical use.
- Device security controls must fail safely and must not interrupt essential clinical operation.

### Protecting citizens' health and identity data

The long-term objective is to help protect sensitive records belonging to individuals across participating institutions and jurisdictions. This does **not** mean placing national identity records, patient files, medical histories, biometrics, or personal data on a public blockchain.

The design principles are:

- Keep identifiable health and citizen records in authorized, access-controlled systems under the responsible data controller's governance.
- Encrypt data in transit and at rest, with keys controlled by authorized institutions.
- Apply purpose limitation, data minimization, consent or other valid legal authority, retention limits, and auditable access.
- Use strong identity verification, least-privilege access, tenant separation, and emergency-access procedures with enhanced audit.
- Support cross-institution or cross-border exchange only through authorized agreements, compatible standards, and applicable privacy laws.
- Use blockchain, if appropriate, only for non-sensitive integrity commitments or proofs that do not reveal personal information and have passed privacy review.

### Reducing health-data theft and illicit data trading

docufank aims to reduce the risk that stolen medical or citizen data is copied, exfiltrated, leaked, or traded through criminal marketplaces and other illicit channels.

Planned defensive capabilities include:

- Detect abnormal access, mass downloads, unusual database queries, and suspicious API behavior.
- Identify potential credential compromise, unauthorized exports, and unusual access from services or devices.
- Apply configurable containment actions, such as session revocation, account suspension, token rotation, and isolation of affected integrations, subject to institution-approved policies.
- Preserve tamper-evident security evidence and support incident investigation.
- Integrate with authorized threat-intelligence, security operations, and incident-response providers.
- Support coordinated notification, remediation, and lawful takedown requests through the responsible organizations.

No technical platform can guarantee that data will never be stolen, copied, published, or sold. Detection of dark-web or criminal-market listings is not guaranteed and must rely on lawful, authorized threat-intelligence sources. The objective is to reduce attack opportunities, detect incidents earlier, limit exposure, and improve response—not to promise absolute prevention or automatic removal of all leaked data.

## Architecture Principles

- **Independent deployment:** Banking and Health Security services must not depend on blockchain availability.
- **Preserve consensus:** security-platform development must not silently alter docufank V2 Genesis, monetary rules, block validation, transaction rules, or consensus behavior.
- **Version isolation:** consensus changes require an explicit versioned proposal and migration plan.
- **Privacy by design:** customer records, PINs, credentials, full account numbers, patient records, biometrics, medical histories, authentication secrets, and raw payment payloads must not be written to a public/shared blockchain.
- **Institutional control:** responsible institutions retain control over their keys, policies, access decisions, and data-sharing authority.
- **Human oversight:** clinical and high-impact decisions remain with authorized professionals and responsible institutions.
- **Interoperability:** use documented APIs, SDKs, adapters, and open protocols.
- **Secure engineering:** use maintained cryptographic implementations, bounded resources, security testing, and explicit failure handling.
- **Evidence-based claims:** production readiness, clinical safety, audit status, regulatory compliance, certification, and integration status must be supported by verifiable evidence.

Blockchain-based integrity proofs may be evaluated for carefully selected, non-sensitive audit commitments. Blockchain is not intended to become a repository for banking, medical, identity, or citizen data.

## Technical Roadmap

The implementation roadmap is maintained in:

- [docs/BANKING_SECURITY_ROADMAP.md](docs/BANKING_SECURITY_ROADMAP.md)

The roadmap will be expanded to cover the Health & Medical Security track. The combined development sequence is:

1. Governance, threat modeling, privacy analysis, and security baseline.
2. Security review and hardening of existing blockchain components.
3. Banking and Health Security architecture, trust boundaries, and API contracts.
4. Identity, access control, secrets, consent-aware policy enforcement, and key-management adapters.
5. Audit integrity, monitoring, incident response, and data-exfiltration detection.
6. Fraud, device anomaly, and suspicious-access detection.
7. Medical-device security architecture and clinical safety evaluation.
8. Cryptographic agility and post-quantum readiness.
9. Payment and health-information adapters with synthetic-data and authorized sandbox testing.
10. Independent security/clinical assessment, controlled pilots, and stable releases.

Every phase needs defined deliverables and acceptance criteria. A roadmap item is not an implemented feature until its code, tests, documentation, and required independent reviews are available.

## Intended Repository Structure

The following is the intended direction for future modules; not every directory or package exists yet.

    cmd/                       Command-line applications
    internal/                  Internal Go implementation
      quantumdefense/          Peer threat guard foundation
      p2pv2/                   Isolated P2P V2 transport foundation
      bankingsecurity/         Planned standalone banking security services
      healthsecurity/          Planned health-data and medical security services
      medicaldevice/           Planned medical-device security and telemetry
      frauddetection/          Planned fraud and anomaly detection
    pkg/                       Planned reusable public Go packages
    integrations/              Planned external-system adapters
    security/                  Planned security policies and threat models
    docs/
      BANKING_SECURITY_ROADMAP.md

## Technology

| Technology | Intended use |
|---|---|
| Go | Core implementation and services |
| SHA-256 | Hashing and integrity workflows |
| Ed25519 | Existing digital-signature functionality |
| Proof of Work | Blockchain consensus components |
| JSON / JSON-RPC | Existing data and API interfaces |
| P2P transport | Node communication foundations |
| OpenAPI / REST | Planned banking and healthcare integration contracts |
| HSM / KMS | Planned institutional key-management integration |
| SIEM | Planned security-event integration |
| Health data standards | To be selected after interoperability and governance review |
| Post-quantum cryptography | Planned standards-based evaluation and migration |

Specific algorithms, health-data standards, device interfaces, and integrations will be selected through security, privacy, clinical-safety, and compatibility reviews.

## Development and Testing

Requirements depend on the package and repository revision. Use the Go version declared by the project and its CI configuration.

Common local checks:

    gofmt -w .
    go test ./...
    go vet ./...
    git diff --check

Run formatting and tests before submitting changes. Review the affected packages and avoid formatting or modifying unrelated files unnecessarily.

Security-sensitive contributions should include relevant negative tests, boundary tests, fuzz tests where appropriate, dependency review, and documentation of assumptions and failure modes. Healthcare-related work additionally requires synthetic test data, privacy threat modeling, device safety analysis, and clinical review where applicable.

## Security and Responsible Disclosure

Do not submit real customer information, patient records, medical images, biometrics, production credentials, private keys, wallet files, or live payment payloads in issues, pull requests, test fixtures, or public logs.

Use synthetic data for development and sandbox testing. A dedicated vulnerability-disclosure and incident-response process is part of the roadmap; until published, do not assume that public issue reports are a confidential security-reporting channel.

## Licensing

The repository currently contains an **MIT License**. The project direction targets **Apache License 2.0 for Banking and Health Security components**, subject to a copyright, contribution, dependency, and licensing-boundary review.

The existing repository license is not changed by this README update. Do not assume all current files are Apache-2.0 licensed. The exact licensing scope will be documented before Apache-2.0 components are distributed.

## Project Status and Regulatory Disclaimer

docufank is an independently developed open-source project. Banking, healthcare, medical-device, and citizen-data protection capabilities described as planned require implementation, testing, independent security assessment, and institution-specific evaluation.

This project is not represented as a bank, payment-system operator, BI-FAST participant, certified medical device, clinically validated medical product, regulator-approved service, or government identity platform. No production banking/healthcare integration, regulatory approval, or guaranteed prevention of data theft or illicit resale is claimed.

## Repository

https://github.com/docufank/docufank.chain
