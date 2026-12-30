# DOCUFANK Advanced Cryptography Architecture

Status: architecture and integration gates only. The algorithms listed here are **not active in consensus or production wallet signing** unless a later, separately reviewed implementation explicitly says so.

## 1. Compatibility and safety boundary

- DOCUFANK V2 remains unchanged: its transaction authorization continues to use the existing Ed25519 rules. Do not change V2 transaction IDs, signature preimages, address derivation, Genesis, block encoding, monetary rules, or historical validation.
- New algorithms belong to a versioned protocol/wallet capability. They must not be silently substituted behind the V2 Ed25519 API.
- Founder wallet files, encrypted wallet files, private keys, seeds, passwords, recovery material, and local signing artifacts must never enter Git, GitHub issues, pull requests, Actions artifacts, or CI logs.
- An algorithm name in documentation or a capability registry is not evidence that the algorithm is implemented, audited, enabled, or quantum-safe as a complete system.

## 2. Algorithm roles

| Primitive | Intended role | Important boundary |
|---|---|---|
| Ed25519 | Existing V2 transaction signatures | Classical security; preserve for V2 compatibility |
| Schnorr (e.g. BIP-340/secp256k1) | Optional versioned single-key signatures and possible aggregation-friendly protocols | Not the same curve, key format, address format, or signature encoding as Ed25519; not post-quantum |
| BLS12-381 | Validator/quorum signature aggregation where a validator-set protocol exists | Pairing-based and not post-quantum; requires proof-of-possession/rogue-key defenses, domain separation, subgroup and canonical-encoding checks |
| zk-SNARK | Succinct proofs for a narrowly specified statement such as a future state-transition or privacy circuit | Circuit soundness, setup assumptions, verifier implementation and proof-system version are consensus-critical |
| zk-STARK | Transparent-setup proof option for future state-transition or privacy circuits | Larger proofs and substantial verifier/circuit engineering; hash assumptions and parameters must be fixed |
| ML-DSA (CRYSTALS-Dilithium, standardized as FIPS 204) | Primary post-quantum signature candidate for a versioned wallet/transaction format | Larger keys/signatures; benchmark bandwidth, storage, CPU and DoS limits |
| SLH-DSA (SPHINCS+, standardized as FIPS 205) | Hash-based post-quantum alternative / conservative recovery profile | Signatures are substantially larger and signing can be slower; parameter set and prehash mode must be explicit |

BLS and Schnorr do not provide quantum resistance. ZK proofs do not replace authorization signatures. A STARK proof is not a transaction signature.

## 3. Recommended staged profile

1. Keep V2 Ed25519 unchanged.
2. Introduce a versioned algorithm identifier and typed public-key/signature envelope in a future protocol version. Reject unknown identifiers and non-canonical encodings.
3. Prototype a hybrid authorization profile requiring both the existing classical signature and ML-DSA during a migration window. The verifier must require every mandated signature; it must never silently downgrade to classical-only.
4. Evaluate SLH-DSA as an independently selectable hash-based profile, not an automatic fallback after a failed ML-DSA verification.
5. Add Schnorr only as a distinct classical profile with its own key/address/signature domain.
6. Add BLS only after a validator identity, quorum, aggregation, proof-of-possession and slashing model is specified.
7. Add one ZK use case at a time. Specify public inputs, private witness, circuit constraints, setup model, verifier version, parameter ceremony (if any), proof encoding, recursion policy, and denial-of-service limits before consensus integration.

The initial PQ signature candidate is ML-DSA-65 (FIPS 204 security category 3) for benchmarking, with ML-DSA-87 evaluated for a higher-strength profile. This is a research default, not a final consensus parameter. SLH-DSA parameter sets must be selected from FIPS 205 after measuring signature size and performance on supported devices.

## 4. Protocol and wallet migration requirements

A future protocol version must define:
- New key-type and address/version prefixes; never reinterpret an existing V2 address as a PQ key.
- Domain-separated signing preimages binding protocol version, network ID, chain context, transaction intent, and algorithm identifier.
- Canonical serialization and strict size limits for keys, signatures, proofs, and nested envelopes.
- Explicit activation rules, node capability negotiation, replay protection, reorg behavior, and deterministic validation.
- A migration policy for existing UTXOs and wallets. No unilateral key conversion or automatic asset movement.
- Offline signer display and approval of the exact outputs, fee, network, checkpoint, algorithm profile, and request digest.
- Encrypted wallet format versioning, backup/restore tests, key rotation, and secret-memory handling.
- Independent cryptographic review, known-answer vectors, cross-implementation tests, fuzzing, race tests, benchmarks, and reproducible dependency pinning.

A hybrid migration must not treat a classical signature as a substitute for the PQ signature once the PQ-required activation rule applies. Emergency downgrade, if ever allowed, must be a separately governed protocol change and visibly reported.

## 5. Library selection and supply-chain policy

Use maintained implementations of published standards, pinned to reviewed immutable versions and checksums. Review license, maintenance, API stability, constant-time claims, side-channel disclosures, test vectors, and security advisories before adoption.

Potential Go research components:
- Cloudflare CIRCL exposes BLS and BLS12-381 building blocks, but its own project documentation warns that it is provided as-is and that some packages have constant-time caveats. Do not assume every CIRCL package is production-ready.
- Consensys gnark provides Go circuit tooling for zk-SNARK development. Its documentation explicitly notes that it makes no general constant-time or side-channel-resistance guarantee.
- PQC implementation choice must target the final NIST FIPS 204 / FIPS 205 algorithms, not an obsolete pre-standard Dilithium/SPHINCS+ encoding. A package name alone is not conformance evidence.

Do not add an unreviewed cryptography dependency merely to make a feature checkbox appear complete. Pin versions, run govulncheck and license review, retain test vectors, and document any unsupported platforms.

## 6. Current implementation status

- Active V2 transaction signatures: Ed25519.
- Schnorr: not implemented or enabled.
- BLS aggregation: not implemented or enabled.
- zk-SNARK / zk-STARK verification: not implemented or enabled.
- ML-DSA / SLH-DSA transaction or wallet signing: not implemented or enabled.
- No PQC, BLS, Schnorr, or ZK capability may be advertised as active until code, interoperability tests, security review, and an explicit protocol activation are complete.

This document is a design boundary and implementation plan, not a security certification.
