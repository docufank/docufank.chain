# docufank

**Open-Source Blockchain and Banking Security Infrastructure**

docufank is an open-source project built with Go (Golang), combining an independently developed blockchain implementation with a planned, independently deployable security platform for banking and digital payment infrastructure.

The project follows a **dual-track direction**:

1. **docufank Blockchain Security** — blockchain, wallet, cryptographic, document-integrity, and peer-to-peer security.
2. **docufank Banking Security** — modular security services designed for financial institutions and payment infrastructure, usable without operating the docufank blockchain or using DOCU.

Banking Security is an active development direction and roadmap, not a claim that all planned capabilities are already implemented or production-ready.

> **Important:** docufank does not claim BI-FAST integration, participation, approval, certification, or endorsement. Any future compatibility work will begin with documented specifications, authorized sandbox access, and formal institutional processes.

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

These components are foundations, not a complete production network-defense or banking-security product. P2P V2 is not represented as a complete node, block synchronization system, or production banking integration.

## Banking Security Vision

The Banking Security track aims to provide reusable, open-source security components for banks, payment processors, digital banking platforms, and financial infrastructure providers.

A key design principle is **blockchain optionality**: an institution should be able to deploy Banking Security without running a docufank node, holding DOCU, or participating in mining or blockchain consensus.

### Planned security capabilities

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

The roadmap prioritizes secure foundations, API contracts, identity and access control, audit integrity, and a synthetic-data sandbox before payment adapters or production-oriented deployment work.

## Architecture Principles

- **Independent deployment:** Banking Security must not depend on blockchain availability.
- **Preserve consensus:** Banking Security development must not silently alter docufank V2 Genesis, monetary rules, block validation, transaction rules, or consensus behavior.
- **Version isolation:** consensus changes require an explicit versioned proposal and migration plan.
- **Privacy by design:** customer records, PINs, credentials, full account numbers, authentication secrets, and raw payment payloads must not be written to a public/shared blockchain.
- **Institutional control:** banks retain control over their keys, policies, approvals, and transaction decisions.
- **Interoperability:** use documented APIs, SDKs, adapters, and open protocols.
- **Secure engineering:** use maintained cryptographic implementations, bounded resources, security testing, and explicit failure handling.
- **Evidence-based claims:** production readiness, audit status, regulatory compliance, certification, and integration status must be supported by verifiable evidence.

Blockchain-based integrity proofs may be evaluated for carefully selected, non-sensitive audit commitments. Blockchain is not intended to become a repository for banking customer or payment data.

## Technical Roadmap

The implementation roadmap is maintained in:

- [docs/BANKING_SECURITY_ROADMAP.md](docs/BANKING_SECURITY_ROADMAP.md)

The roadmap is organized into these phases:

1. Governance, threat modeling, and security baseline.
2. Security review and hardening of existing blockchain components.
3. Banking Security architecture and API contracts.
4. Identity, access control, secrets, and key-management adapters.
5. Audit integrity, monitoring, and incident response.
6. Fraud and anomaly detection.
7. Cryptographic agility and post-quantum readiness.
8. Payment-system adapters and controlled sandbox testing.
9. Independent assessment, pilot readiness, and stable ecosystem releases.

Every phase has deliverables and acceptance criteria. A roadmap item is not an implemented feature until its code, tests, and documentation are available and reviewed.

## Repository Structure

The following is the intended direction for future modules; not every directory or package exists yet.

    cmd/                       Command-line applications
    internal/                  Internal Go implementation
      quantumdefense/          Peer threat guard foundation
      p2pv2/                   Isolated P2P V2 transport foundation
      bankingsecurity/         Planned standalone banking security services
      frauddetection/           Planned fraud and anomaly detection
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
| OpenAPI / REST | Planned Banking Security integration contracts |
| HSM / KMS | Planned institutional key-management integration |
| SIEM | Planned security-event integration |
| Post-quantum cryptography | Planned standards-based evaluation and migration |

Specific algorithms and integrations will be selected through security review, compatibility testing, and documented version policies.

## Development and Testing

Requirements depend on the package and repository revision. Use the Go version declared by the project and its CI configuration.

Common local checks:

    gofmt -w .
    go test ./...
    go vet ./...
    git diff --check

Run formatting and tests before submitting changes. Review the affected packages and avoid formatting or modifying unrelated files unnecessarily.

Security-sensitive contributions should include relevant negative tests, boundary tests, fuzz tests where appropriate, dependency review, and documentation of assumptions and failure modes.

## Security and Responsible Disclosure

Do not submit real customer information, production credentials, private keys, wallet files, or live payment payloads in issues, pull requests, test fixtures, or public logs.

Use synthetic data for development and sandbox testing. A dedicated vulnerability-disclosure and incident-response process is part of the Banking Security roadmap; until published, do not assume that public issue reports are a confidential security-reporting channel.

## Licensing

The repository currently contains an **MIT License**. The project direction targets **Apache License 2.0 for Banking Security components**, subject to a copyright, contribution, dependency, and licensing-boundary review.

The existing repository license is not changed by this README update. Do not assume all current files are Apache-2.0 licensed. The exact licensing scope will be documented before Apache-2.0 components are distributed.

## Project Status and Regulatory Disclaimer

docufank is an independently developed open-source project. Planned Banking Security capabilities require implementation, testing, independent security assessment, and institution-specific evaluation.

This project is not represented as a bank, payment-system operator, BI-FAST participant, certified banking product, or regulator-approved service. No production banking integration or regulatory approval is claimed.

## Repository

https://github.com/docufank/docufank.chain
