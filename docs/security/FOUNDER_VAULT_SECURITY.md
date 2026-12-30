# DOCUFANK Founder Vault Security Architecture

Status: architecture plus an initial offline-signing implementation. This is not a claim of audited production readiness, multisignature wallet support, hardware-wallet support, or production-grade mainnet security.

## Security objective

Protect the founder's long-term DOCU holdings with a public, independently verifiable on-chain record and an offline private-key custody boundary. The design follows the general self-custody principle associated with early Bitcoin holdings: public addresses and transactions are visible, while signing secrets remain private. It does not claim any relationship to, or knowledge of, Satoshi Nakamoto's custody practices.

## Founder identity and monetary invariants

- V2 founder address: `df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f`.
- The existing V2 Genesis allocation and all existing V2 monetary rules are immutable in this work.
- The chain records public addresses, transaction outputs, spends, and balances derived from UTXOs. It never stores a wallet file, ciphertext, password, seed phrase, recovery share, or private key.
- A public address is not proof that a particular person controls its private key. Control is demonstrated by a valid signature over a fresh, domain-separated challenge or a valid transaction signature.
- Do not create a second founder allocation, mint a special founder reward, or change coinbase routing as part of the vault feature.

## Assets and trust boundaries

### Public / on-chain

- Founder public address and public key when revealed by a spend.
- Genesis allocation and subsequent transaction history.
- UTXO set, block history, and independently authenticated checkpoint metadata.
- Signed transactions after the owner authorizes them.

### Secret / offline only

- `wallet.encrypted.json` and all encrypted backups.
- Decrypted private keys, passwords, seed/recovery material, and temporary signing buffers.
- Any hardware-wallet seed or device recovery material.

The encrypted wallet is sensitive even while encrypted. Never commit it, upload it to GitHub, attach it to issues/PRs, place it in CI, include it in a release artifact, or copy it to an online miner/node. Do not paste secrets into chat, logs, command-line arguments, or screenshots.

## Threat model

The design assumes the online node, its RPC responses, removable media, and an unsigned request can be malicious. It also considers accidental file disclosure, tampered snapshots, replayed requests, wrong-network transactions, stale/spent inputs, malicious output substitution, compromised online workstations, and interrupted file writes.

Encryption alone does not protect a wallet from malware running on the device while it is unlocked, keyloggers, memory inspection, compromised firmware, weak passwords, or physical coercion. An offline computer still needs power; "offline" means disconnected from networks, not independent of electricity.

## Required security controls

### 1. Key custody

- Keep the founder encrypted wallet on a dedicated, physically controlled offline signing device.
- Use a unique high-entropy passphrase, not a password stored beside the wallet.
- Keep at least two encrypted backups on separate controlled media; verify restoration periodically on a trusted offline device.
- Do not enable cloud sync, remote desktop, browser, email, clipboard sync, or automatic removable-media execution on the signer.
- Unlock only for a deliberate signing session. Never expose the passphrase to the online node.
- Wipe mutable temporary byte buffers where possible; document that Go strings and runtime-managed memory cannot be reliably zeroized.

### 2. Snapshot verification

- Verify the complete V2 block history from the hard-coded Genesis on the offline device.
- Require an exact network, height, and block-hash checkpoint obtained through an independently authenticated channel.
- Never accept a checkpoint copied from the same untrusted file or USB device as the snapshot.
- Rebuild UTXOs and issuance from replay; never trust cached UTXO state in a snapshot.
- Record the checkpoint provenance and verification result in a public, non-secret audit record.
- V2 fixed difficulty 2 is weak prototype proof-of-work. A checkpoint is mandatory; replay alone does not establish canonical-chain security or production mainnet finality.

### 3. Transaction approval and signing

The current offline signer implements the following controls, but remains an unaudited prototype:
- Parse a bounded, versioned, strict request; reject duplicate JSON keys, unknown fields, trailing data, expired requests, wrong network, duplicate inputs, and pre-signed inputs.
- Authenticate every previous output against the independently verified offline UTXO view, not online-node claims.
- Calculate input total, output total, and fee with overflow-safe arithmetic.
- Display every destination address and amount, change output, fee, network, checkpoint height/hash, and request digest in a human-readable confirmation screen.
- Require an explicit per-transaction approval. No unattended or background signing.
- Sign only inputs owned by accounts in the unlocked encrypted wallet.
- Verify the resulting signatures against the same trusted UTXO view before export.
- Export only the signed transaction and request digest; never export wallet metadata or key material.
- The online importer checks the request checkpoint against the active local chain, replays current UTXO state, validates the signed transaction, and relays it to ready V2 peers. It rejects stale/spent inputs. The current P2P protocol does not acknowledge remote mempool acceptance.

### 4. Transfer protocol

- Transfer only public snapshot/request data to the offline device and signed transaction data back.
- Use dedicated, labeled removable media; verify file hashes and inspect files before import.
- Do not place wallet files or backups on the transfer media.
- Treat all removable-media content as untrusted input.
- Prefer one-way transfer workflows where practical.

### 5. Defense in depth

- Keep Gitleaks full-history scanning, CodeQL, Go tests, race tests, go vet, and govulncheck in CI.
- Review every security-sensitive dependency update.
- Require code review for changes to wallet encryption, signing, transaction validation, snapshot verification, and consensus.
- Keep CI credentials read-only unless a workflow specifically requires more.
- Protect the release process with signed tags/releases and independently published checksums.
- Maintain an incident procedure for suspected secret exposure: stop signing, rotate/recover affected keys where possible, audit repository history and artifacts, and never rely on adding a .gitignore rule to remediate a leaked secret.

## Implementation status

Implemented on the offline-signing development branch:
- Encrypted wallet storage and integrity validation.
- Secret-file ignore rules and secret scanning automation.
- Strict unsigned V2 request envelope and structural validation.
- Previous-output claims authenticated against a separately supplied UTXO view.
- Full-history offline snapshot replay with an independently supplied checkpoint.
- Offline signer command with explicit typed approval, encrypted-wallet unlock on the signer, ownership checks, transaction display, signature self-verification, and signed-only output.
- Signed response envelope bound to the original request digest, strict JSON decoding, unchanged input/output checks, and current-UTXO signature validation.
- Online import command that checks the request checkpoint against the active local chain, validates against current UTXOs, and relays to ready V2 peers.

Still incomplete and not authorized for real-money use:
- Remote peer acceptance acknowledgement and durable mempool delivery semantics.
- Reviewed, repeatable provisioning and authentication of checkpoint anchors.
- A formal founder proof-of-control challenge workflow.
- Hardware-wallet or threshold/multisignature integration.
- Independent third-party security review and production-strength consensus/finality.
- Production cross-chain bridge, destination token contracts, and reserve monitoring.

## Release gate

Do not describe Founder Vault as production-ready or use it to authorize valuable transfers until the remaining items above are implemented, all negative tests pass, CI is green, checkpoint provisioning is independently reviewed, and an external security review has been completed. No consensus changes are permitted in this V2 security project.
