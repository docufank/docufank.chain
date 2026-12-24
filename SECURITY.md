\# Security Policy



\## Overview



\*\*docufank.chain\*\* is an independent open-source blockchain implementation written in Go (Golang).



The project focuses on document authenticity verification, cryptographic integrity, blockchain technology, transaction processing, wallet management, JSON-RPC, and peer-to-peer networking.



Security is an important consideration throughout the project, particularly in components involving cryptographic operations, private key management, consensus validation, transaction processing, and network communication.



This document describes the security policy and vulnerability reporting process for docufank.chain.



\## Table of Contents



\- \[Supported Versions](#supported-versions)

\- \[Reporting a Vulnerability](#reporting-a-vulnerability)

\- \[Security Scope](#security-scope)

\- \[Out of Scope](#out-of-scope)

\- \[Responsible Disclosure](#responsible-disclosure)

\- \[Private Key and Wallet Security](#private-key-and-wallet-security)

\- \[Network and RPC Security](#network-and-rpc-security)

\- \[Dependency Security](#dependency-security)

\- \[Security Best Practices for Contributors](#security-best-practices-for-contributors)

\- \[Security Disclaimer](#security-disclaimer)

\- \[Contact and Repository](#contact-and-repository)



\---



\## Supported Versions



Security fixes are primarily applied to the latest available version on the `main` branch.



| Version | Security Support |

|---|---|

| Latest `main` branch | Primary development and security fixes |

| Older commits | Not guaranteed |

| Unreleased development builds | Use with caution |



Users are encouraged to use the latest available version and review relevant changes before upgrading.



\## Reporting a Vulnerability



\*\*Please do not disclose security vulnerabilities through public GitHub Issues.\*\*



If you discover a potential security vulnerability, report it privately through GitHub's Private Vulnerability Reporting feature or GitHub Security Advisories, if enabled for this repository.



Repository:



https://github.com/docufank/docufank.chain



If private vulnerability reporting is unavailable, contact the repository maintainer through an appropriate private communication channel.



Do not publish sensitive vulnerability details before the issue has been investigated and addressed.



\### Information to Include



When reporting a vulnerability, please provide:



1\. A clear description of the vulnerability.

2\. The affected component, package, or source file.

3\. The affected version or commit, if known.

4\. Steps to reproduce the issue.

5\. Expected behavior.

6\. Actual behavior.

7\. Potential security impact.

8\. Proof of concept, if safe and necessary.

9\. Suggested mitigation, if available.



Please avoid including:



\- Real private keys.

\- Wallet passwords.

\- API credentials.

\- Access tokens.

\- Personal information.

\- Confidential production data.



\## Security Scope



The following components are within the intended security review scope.



\### Blockchain Core



\- Block creation.

\- Block hashing.

\- Chain validation.

\- Block integrity.

\- Proof of Work.

\- Mining difficulty validation.



\### Cryptographic Operations



\- SHA-256 hashing.

\- Ed25519 digital signatures.

\- Signature verification.

\- Private key generation.

\- Public key handling.

\- Cryptographic key import and export.



\### Document Verification



\- Document hash generation.

\- Document integrity verification.

\- Duplicate document handling.

\- Document authenticity records.



\### Transactions and State Management



\- Transaction validation.

\- Transaction processing.

\- Account balances.

\- State transitions.

\- Mempool handling.

\- Genesis allocations.



\### Wallet Management



\- Wallet generation.

\- Address generation.

\- Private key storage.

\- Key import and export.

\- Transaction signing.



\### JSON-RPC



\- RPC request handling.

\- Input validation.

\- Method authorization, where implemented.

\- Network exposure.

\- Unexpected or malformed requests.



\### P2P Networking



\- Peer connections.

\- Message validation.

\- Invalid network messages.

\- Connection handling.

\- Untrusted peer behavior.

\- Resource exhaustion.



\### Persistence



\- Blockchain data storage.

\- Wallet data storage.

\- Mempool persistence.

\- File integrity.

\- Corrupted data handling.

\- Recovery behavior.



\## Out of Scope



Unless a direct security impact on docufank.chain can be demonstrated, the following are generally outside the scope:



\- Vulnerabilities in unrelated third-party services.

\- Social engineering attacks against unrelated individuals.

\- Physical attacks against systems outside the project.

\- Denial-of-service testing against infrastructure without authorization.

\- Vulnerabilities in unsupported third-party applications.

\- Issues that do not have a meaningful security impact.



This scope may be updated as the project evolves.



\## Responsible Disclosure



Security researchers and contributors are expected to follow responsible disclosure practices.



Please:



\- Report vulnerabilities privately.

\- Provide sufficient information for investigation.

\- Avoid accessing or modifying data belonging to others.

\- Do not disrupt services or networks.

\- Do not publicly disclose unpatched vulnerabilities.

\- Allow maintainers reasonable time to investigate and address reported issues.



The maintainers will make reasonable efforts to:



1\. Review the report.

2\. Reproduce and verify the issue.

3\. Assess its severity and impact.

4\. Develop an appropriate fix or mitigation.

5\. Test the proposed solution.

6\. Coordinate disclosure when appropriate.



There is currently no guaranteed response time or formal service-level agreement.



\## Private Key and Wallet Security



Wallet files and private keys require special protection.



Users should:



\- Never share private keys.

\- Never publish wallet credentials.

\- Never commit private key files to Git.

\- Restrict filesystem access to wallet data.

\- Store backups in secure locations.

\- Avoid exposing wallet-related RPC functionality to untrusted networks.

\- Treat suspected private key exposure as a security incident.



If a private key is exposed, assume it may be compromised.



Generate a replacement key pair where supported and take appropriate steps to protect any assets or data associated with the compromised key.



\## Network and RPC Security



Users deploying docufank.chain should consider the security implications of exposing network services.



Recommended precautions:



\- Avoid exposing RPC services directly to public networks.

\- Restrict access to trusted clients.

\- Use appropriate network-level access controls.

\- Monitor unexpected peer connections.

\- Validate incoming network messages.

\- Avoid connecting to untrusted peers.

\- Apply resource limits where appropriate.

\- Keep the software and dependencies updated.



Do not assume that running a local RPC server automatically provides authentication or encryption. Verify the actual implementation and deployment configuration.



\## Dependency Security



The project uses Go modules.



Contributors and maintainers are encouraged to:



\- Review dependency changes.

\- Monitor security advisories.

\- Avoid unnecessary dependencies.

\- Use maintained libraries.

\- Verify downloaded modules.



Useful commands:



```bash

go mod verify

go list -m all

go vet ./...

```



\## Security Best Practices for Contributors



Contributors must not include sensitive information in commits or Pull Requests.



Never commit:



```text

keypair.json

wallet.json

.env

\*.pem

\*.key

```



Local blockchain data should also remain excluded from version control:



```text

chain.json

mempool.json

```



Security-related changes should include appropriate tests and a clear explanation of the vulnerability or risk being addressed.



For security-sensitive changes, maintainers may request additional review.



\## Security Disclaimer



docufank.chain is an independent open-source project.



Unless explicitly stated, the project has not undergone an independent security audit.



The software is provided on an "AS IS" basis, without warranties of any kind, subject to the terms of the project license.



Users are responsible for evaluating the security and suitability of the software before deploying it.



Do not use docufank.chain to protect high-value financial assets, sensitive production data, or critical infrastructure without an appropriate independent security assessment.



\## Contact and Repository



\*\*Project:\*\* docufank.chain



\*\*Source code:\*\*



https://github.com/docufank/docufank.chain



Security reports should be submitted through GitHub's private vulnerability reporting mechanism when available.

