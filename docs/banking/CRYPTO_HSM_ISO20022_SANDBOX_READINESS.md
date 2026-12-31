# DOCUFANK Banking Bridge — Crypto and Sandbox Implementation

**Branch:** feat/banking-bridge-crypto-sandbox-v2  
**Release posture:** isolated developer sandbox only; production mode is hard-locked.

This document distinguishes implemented software from work that requires an authorized bank participant, Bank Indonesia, vendor HSM hardware, participant-specific specifications, or independent auditors. The repository must not imply that DOCUFANK is a BI-FAST/BI-RTGS participant or has passed certification.

## 1. Cryptographic profile

### Schnorr

- Scheme: BIP-340 Schnorr signatures over secp256k1.
- Encoding: 32-byte x-only public key and 64-byte signature.
- Implementation: btcsuite btcec/v2 Schnorr parser and verifier.
- Test: official BIP-340 vector 0 is checked in crypto_test.go; tampered signature is rejected.
- Signing path: HSMBIP340Signer delegates the private operation to an HSM adapter and verifies the returned signature against the registered public key.

Reference: https://github.com/bitcoin/bips/blob/master/bip-0340.mediawiki

### BLS

- Curve: BLS12-381 with pairing-based verification.
- Variant: minimal-public-key-size, G1 public keys / G2 signatures.
- Scheme: proof-of-possession (POP), to mitigate rogue-key attacks before fast aggregate verification.
- Ciphersuite: BLS_SIG_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_.
- POP DST: BLS_POP_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_.
- Implementation: pinned github.com/supranational/blst v0.3.17; subgroup and non-infinity checks are performed for public keys and signatures.
- Aggregation: same-message aggregate signatures are supported; every key must first be registered with a valid POP.
- HSM signing is delegated through a mechanism string that identifies the BLS ciphersuite; the HSM vendor must implement that mechanism correctly.

The ciphersuite is pinned to Section 4.2.3 of IRTF CFRG draft-irtf-cfrg-bls-signature-06 to match the BLS Signature V6 compatibility claimed by blst v0.3.17. Draft-06 is an expired Internet-Draft and is not a final RFC or formal IETF standard; draft-07 is the newer active revision and must not be silently substituted. Appendix B of draft-06 marks test vectors for the minimal-public-key-size (G2-signature) variant and subgroup checks as TBA, so the project does not claim an official IETF BLS signature vector exists. Tests currently cover deterministic key generation, POP registration, sign/verify, aggregation, wrong-message rejection, and subgroup validation through blst. Before production, import and run a version-pinned upstream conformance corpus, confirm draft-07 interoperability, and obtain an independent cryptographic review. Tests currently cover deterministic key generation, POP registration, sign/verify, aggregation, wrong-message rejection, and subgroup validation through blst. Before production, import and run a version-pinned upstream conformance corpus and obtain an independent cryptographic review.

References:
- https://datatracker.ietf.org/doc/html/draft-irtf-cfrg-bls-signature-06
- https://github.com/supranational/blst
- https://github.com/ethereum/bls12-381-tests (Ethereum test suite follows an earlier draft revision; use only as an additional compatibility corpus, not as a substitute for a current normative vector set).

## 2. HSM and institutional key lifecycle

Implemented:
- Narrow HSM interface for sign and public-key retrieval; private key bytes are never returned.
- BIP-340 and BLS HSM signer adapters.
- Institutional key manager with versioned key IDs, participant association, activation, retirement, and revocation.
- Two distinct approvals are required; an injected ApprovalVerifier must validate approval signatures against the institution's IAM/workflow.
- BLS keys are activated only after the HSM-produced POP is verified.
- Retired and revoked keys are removed from the active verification registry.

Not implemented:
- A vendor-specific PKCS#11/JCE/REST HSM driver, attested firmware, key ceremony, quorum signing, HSM HA/DR, tamper testing, or institutional IAM approval verifier.
- Hardware-backed key generation. Keys must be created inside the institution's HSM; the current interface retrieves only public material.

Do not place institutional private keys, HSM PINs, API credentials, or founder wallet data in Git, CI, logs, or node configuration.

## 3. ISO 20022 mapping

Implemented as a deterministic mapper for pacs.008.001.08:
- participant-side account/name/BIC resolution is performed through an injected off-chain resolver;
- IDR amounts are emitted as integer Rupiah values (IDR has zero minor-unit decimal places);
- participant settlement method, settlement date, and charge bearer are explicit profile inputs (settlement date is never inferred from the server clock);
- payment identifiers are derived from the idempotency key.

Important limitation: this is a message mapping scaffold, not a participant-certified schema/profile. No participant XSD validation, Business Application Header (head.001), proprietary extensions, signing envelope, or bank-specific field/limit rules are bundled. Institutional key metadata currently lives in the process memory only; a durable, audited key store and recovery process must be integrated before institutional deployment. BLS verification requires CGO; CGO-disabled builds compile using a fail-closed stub that rejects BLS operations. The participant must provide the exact message definition version, XSD, usage guidelines, mandatory fields, BIC/agent rules, and sample accepted/rejected messages. Do not send this message to a live rail until the participant's validator accepts it.

## 4. BI-FAST and BI-RTGS sandbox

The repository now has two isolated in-memory sandbox modes selected by RailBIFAST and RailBIRTGS.

Covered by tests:
- BIP-340 and BLS dual attestation over one domain-separated payment digest;
- idempotent retry returns the original sandbox reference;
- reuse of an idempotency key with altered amount is rejected;
- timeout becomes unknown, not an assumed failure;
- an unknown outcome must be resolved from an authoritative status before settlement;
- settlement receipt reconciliation detects missing and mismatched bank-side records;
- BI-FAST and BI-RTGS rail/participant mismatches are rejected.

These adapters do not open sockets, call Bank Indonesia, or move money. They are simulators, not official BI sandbox connectors or certification tests. A checksummed, owner-only local sandbox snapshot now exercises process-restart recovery and settlement-state restoration. The checksum detects accidental corruption, not malicious tampering; this local file is not replicated, authenticated, or suitable as a production ledger.

### BI-FAST participant prerequisites

As checked on 31 December 2026, the BI-FAST base rule is PADG 17/2023, amended by PADG 1/2025, PADG 14/2025, and PADG 3/2026. The participant-side connection model includes a BI-FAST Connector or BI-FAST transactional/informational API, data communication network, and other required infrastructure. PADG 14/2025 FAQ describes FDS, incident response/recovery, periodic reconciliation, and information-system security duties; the later PADG 3/2026 amendment must also be included in the participant's current technical and certification pack. A participant cannot simply send traffic from a public blockchain node into BI-FAST. The bank/authorized participant must provide its current technical pack, test environment, credentials, connectivity requirements, and certification process.

References: https://jdih.bi.go.id/Web/DaftarPeraturan/Detail/11886 (PADG 3/2026), https://jdih.bi.go.id/Web/Beranda/DetailPeraturan/1094 (PADG 14/2025), https://www.bi.go.id/id/publikasi/peraturan/Documents/FAQ-PADG-142025.pdf, and https://jdih.bi.go.id/Web/DaftarPeraturan

### BI-RTGS participant prerequisites

BI-RTGS is a separate high-value settlement rail governed by PADG 24/2025 (effective 31 October 2025). Current participation rules must also be checked against PADG 27/2026, and the information-security baseline against PADG 29/2026. PADG 24/2025 describes a web-based BI-RTGS Payment Gateway and participant duties including periodic reconciliation, at-least-annual information-system audit, system security, and incident response/recovery. The bank/authorized participant must supply its current participant technical specifications, settlement account and operational controls, certification test cases, network and security profile, and reconciliation procedures. Do not assume an undocumented direct blockchain-to-RTGS API.

## 5. Production gate

Config.Validate() now rejects production mode unconditionally. The flags HSMRequired, DualControlRequired, MutualTLSRequired, and an approval reference are declarations, not proof of regulatory approval or certification.

The production gate can only be changed after all of the following are supplied and independently verified:

1. Named BI-FAST/BI-RTGS participant and signed integration scope.
2. Current participant technical pack, API/connector specification, XSDs, limits, operational rules, and test credentials.
3. Vendor HSM model, supported mechanisms, security certification, key ceremony, rotation, revocation, backup, and disaster recovery procedures.
4. Institutional IAM/dual-control implementation and auditable approvals.
5. Participant-side compliance controls: AML/CFT, sanctions, fraud monitoring, customer due diligence, transaction limits, data retention, privacy, and dispute handling.
6. BI/participant sandbox execution and formal certification evidence.
7. Independent cryptographic review, penetration test, operational risk assessment, and legal/compliance approval.
8. Load, latency, timeout, duplicate, replay, partial outage, failover, recovery, and settlement reconciliation results meeting participant SLAs.
9. Written participant and regulator approvals where required.

Regulatory source list is time-sensitive and was checked on 31 December 2026; the participant and its legal/compliance counsel must verify the latest consolidated text and participant circulars before integration. No code change in this repository can grant BI participation, regulator approval, or independent audit sign-off.

## 6. Test and release checklist

- [x] BIP-340 official vector 0 and tamper rejection.
- [x] BLS12-381 POP key registration and subgroup checks.
- [x] BLS sign/verify and same-message aggregate verification.
- [x] HSM signer interface and post-sign verification.
- [x] Institutional dual-control interface and key revocation.
- [x] pacs.008.001.08 mapping with synthetic sandbox parties.
- [x] BI-FAST/BI-RTGS in-memory sandbox state transitions and idempotency.
- [x] Unknown-outcome resolution and sandbox settlement reconciliation.
- [x] Local sandbox process-restart recovery and corrupted-snapshot rejection.
- [x] Production mode hard-locked.
- [ ] Normative BLS signature vectors for the G2-signature variant (draft-06 Appendix B is TBA); run an independent upstream interoperability corpus and confirm compatibility with active draft-07.
- [ ] Vendor-specific HSM integration and hardware key ceremony.
- [ ] Participant XSD/profile validation and ISO 20022 certification.
- [ ] Official BI-FAST sandbox credentials, connector/API execution, and participant certification.
- [ ] Official BI-RTGS sandbox, settlement-account tests, and participant certification.
- [ ] Independent security/cryptographic audit and regulatory/legal approvals.
- [ ] Multi-node failover, replicated journal, production load, disaster recovery, and participant-authoritative settlement reconciliation test evidence.

## 7. Non-regression

This branch does not modify DOCUFANK V2 consensus, genesis, supply, founder wallet, private keys, or main. No live payment endpoint or secret is included.
