# DOCUFANK V2 Offline Transaction Signing Design

Status: initial offline-signing and signed-transaction relay commands are implemented on a development branch. This remains an unaudited prototype; hardware-wallet support is not implemented.

## Scope and invariants

This design targets the V2 UTXO transaction model in `internal/utxo`. It does not change transaction serialization, signature hashing, block validation, network identifiers, genesis data, supply, subsidy, halving, or any other consensus rule.

The existing encrypted-wallet CLI is now used by the offline signer command, but the encrypted wallet itself remains on the offline device. Existing `wallet.encrypted.json` files must remain outside GitHub and must never be copied into the online node/miner repository or its CI environment.

## Intended operating model

1. The online node constructs an unsigned transaction request from its current UTXO view.
2. The request is exported as a data-only file. It contains no private key, seed, password, or wallet ciphertext.
3. The offline signing device independently checks the network identity, transaction outputs, fees, input ownership, and the referenced previous outputs before signing.
4. The signer displays human-readable details and requires explicit approval.
5. The offline device exports only the signed transaction.
6. The online node imports the signed transaction and performs full consensus/mempool validation against its current UTXO set. A stale or invalid request is rejected.

The online node must never receive the wallet password or decrypted private key.

## Required request envelope

The future request format should include:

- A format version and explicit network identifier (`docufank-utxo-v2-mainnet` for the current V2 network).
- A creation time and optional expiry for operator convenience. These fields are not consensus protections.
- The observed chain height and tip hash, clearly marked as informational freshness hints.
- The unsigned V2 transaction, including every input outpoint and every output.
- For each input, the claimed previous-output value and owner address, plus enough authenticated chain data for the signer to verify those claims.
- A canonical request digest shown to the operator and retained in the signed response.

The response should contain the exact signed transaction and the request digest. It must not contain wallet metadata or key material.

## Critical verification requirements

The current V2 `Transaction.SignatureHash` commits to the transaction version, input index, all previous outpoints, the signing public key, and all outputs. It does not itself commit to a network identifier, previous-output amount, or previous-output owner address.

Therefore:

- The offline signer must not trust previous-output values or addresses supplied by an untrusted online node without independently authenticating them.
- The signer must verify each previous output against a trusted V2 chain/UTXO view before signing. A proof format must be designed and reviewed before implementation; do not invent or assume an SPV proof that the current protocol does not provide.
- The signer must recompute input total, output total, and fee with overflow-safe arithmetic.
- The signer must reject duplicate inputs, missing inputs, unsupported transaction versions, malformed addresses, outputs exceeding inputs, and any unexpected coinbase/extra-nonce fields.
- The signer must show recipient addresses and exact amounts for every output, including change, and require explicit approval.
- The online node must revalidate the signed transaction against its own current UTXO set. Offline approval does not guarantee that the transaction remains valid or unspent when broadcast.
- Network binding is currently an operational check, not cryptographic domain separation. Adding network ID to the signature preimage would be a consensus-affecting protocol change and is out of scope for this V2 feature.

## Key custody and device boundaries

- Keep the founder encrypted wallet on a dedicated offline signing device.
- Never place the encrypted wallet, its backups, recovery material, or signing password in this repository, GitHub Actions, a build artifact, or the online node.
- Do not unlock the founder wallet on a device used for mining, browsing, email, or untrusted downloads.
- Transfer only unsigned request and signed transaction data. Review removable media handling and scan it on a trusted process without exposing wallet files.
- Maintain separate encrypted offline backups. Test recovery on a trusted offline device.
- Hardware-wallet support requires a documented device protocol and independent review; it must not be simulated by exporting a private key to a host process.

## Implementation phases

1. Define and test a strict versioned request/response schema with canonical encoding and size limits. (Implemented.)
2. Add offline validation helpers that authenticate previous-output data and calculate amounts/fees without mutating a wallet or chain. (Implemented.)
3. Add a signer command that accepts only a request file, verifies a checkpointed snapshot, unlocks the encrypted wallet locally after typed approval, displays all outputs, signs only matching owned inputs, and writes a signed response without overwriting an existing file. (Initial implementation added.)
4. Add an online import command that checks the request digest and fully validates the transaction against the current UTXO set before relay to ready peers. (Initial implementation added; remote mempool acceptance is not acknowledged.)
5. Add negative tests for tampering, wrong network, stale/missing UTXOs, duplicate inputs, altered outputs, wrong keys, overflow, path traversal/symlinks, and interrupted writes. (Partial test coverage added; filesystem fault-injection and end-to-end relay tests remain.)
6. Review the design and implementation independently before describing it as production-ready.
7. Explore hardware-wallet integration only after the request format and signing boundary are stable.

## Explicit non-goals

- No changes to V2 consensus or transaction signature hashing.
- No private-key export, plaintext wallet file, or key upload.
- No automatic signing or unattended approval.
- No claim that removable media, an offline computer, or encryption alone guarantees malware immunity.
- No claim of hardware-wallet support until a real device integration has been implemented and tested.

## Current status

The repository currently supports encrypted wallet storage and ordinary transaction signing through the existing CLI. The V2 UTXO transaction model supports per-input Ed25519 signatures, but there is not yet a complete offline request/import workflow, authenticated previous-output proof format, or hardware-wallet adapter.

## Implementation status: request envelope

The first transport-schema slice is now implemented in `internal/utxo/offline_signing_request.go`:

- Versioned envelope with an explicit V2 network ID, creation/expiry timestamps, chain height/tip hints, unsigned transaction, and previous-output claims.
- A 1 MiB payload limit and limits of 100 inputs and 100 outputs.
- Strict unknown-field and trailing-JSON rejection.
- Structural checks for network mismatch, expiry/future timestamps, malformed chain-tip hashes, coinbase/extra-nonce fields, duplicate inputs/claims, missing claims, invalid outputs, and pre-populated signatures.
- A SHA-256 digest of the decoded request's deterministic Go JSON representation.

This is deliberately only a transport and structural-validation layer. The previous-output claims remain untrusted. The digest is not a signature, does not prove authenticity, and does not prevent an attacker from constructing a different request. No signer command, trusted UTXO proof verification, wallet unlock flow, or online import command is implemented yet. Do not use this envelope to authorize a real transfer until those missing controls are implemented and independently reviewed.

## Implementation status: trusted UTXO claim validation

The next validation slice is implemented in `internal/utxo/offline_signing_validation.go`:

- The caller must supply a separately obtained UTXO set; a nil view is rejected.
- Every claimed previous output must exist in that view and match its exact value and owner address.
- Input and output totals are calculated with signed-integer overflow checks.
- The validator rejects outputs exceeding authenticated inputs and returns input total, output total, and fee without mutating the UTXO set.
- Tests cover valid fee calculation, tampered value/address claims, missing/nil UTXO views, overspending, and input-total overflow.

This helper does not establish that a supplied UTXO set is trustworthy. The offline device must build it from an independently validated chain snapshot or another reviewed authenticated state-transfer mechanism. The online node's claims, request digest, chain-tip hint, and an unverified database file are not trust anchors. The helper does not sign, unlock a wallet, import a transaction, or authorize broadcasting.

## Implementation status: offline V2 chain snapshot verification

Implemented in `internal/storage/offline_snapshot_v2.go` with CLI support:

- `docufank export-snapshot-v2 <output-file> [database-path]` first loads and fully replays the local V2 database, then writes a bounded portable snapshot using a temporary file and restrictive permissions. It refuses an existing destination.
- `docufank verify-snapshot-v2 <snapshot-file> <trusted-height> <trusted-block-hash>` works locally without network access. The expected height and hash are supplied separately from the snapshot.
- The verifier rejects oversized input, symlinks/non-regular files, unknown JSON fields, duplicate JSON members, trailing JSON, wrong network/format, inconsistent tip metadata, and a snapshot that does not match the independently supplied anchor.
- It rebuilds the complete UTXO and issuance state from the hard-coded V2 Genesis by replaying every block under the supplied V2 difficulty rule. Cached UTXOs and issuance values in the snapshot are never trusted; they must exactly match replay output.
- The resulting verified database is reconstructed from block history, not restored from attacker-controlled cached UTXOs.

### Trust limitations that must remain explicit

The anchor is a separate trust input. Obtain its network, exact height, and block hash through a separately authenticated channel or provision it before taking the signing device offline. Never accept an anchor copied from the same untrusted USB/file as the snapshot. A matching anchor proves the snapshot reaches that checkpoint; it does not prove the checkpoint is the latest chain tip.

V2 currently requires fixed difficulty 2 for non-genesis blocks. This is deliberately weak prototype proof-of-work. Full replay plus the independent checkpoint anchor is safer than trusting a database dump, but it is not a substitute for strong cumulative-work/finality security. Do not claim that Genesis-only validation authenticates the canonical chain, and do not treat this prototype as production-secure mainnet.

The snapshot contains public chain history and UTXO state only. It must never contain the founder wallet, encrypted wallet file, private keys, seed, password, or recovery material. This feature does not require internet access during verification; the device still needs a charged battery or another power source.



## Implementation status: offline signer and signed response verification

Implemented in `internal/utxo/offline_signer.go` and `cmd/docufank/offline_v2_commands.go`:

- `docufank create-offline-package-v2 <from-address> <to-address> <amount-duf> <fee-duf> <request-file> <snapshot-file> [database-path]` selects confirmed source UTXOs deterministically and creates the unsigned request and matching full-chain snapshot from one verified database read. It uses an explicit fee in duf, returns change to the source address, and refuses to overwrite either output file.
- `docufank offline-sign-v2 <request-file> <snapshot-file> <trusted-height> <trusted-block-hash> <signed-output-file>` verifies the full snapshot against the independently supplied anchor and requires the request height/tip to match that exact checkpoint.
- Before wallet unlock, the command prints each previous output, every destination output, possible change labels, input/output totals, fee, network, checkpoint, and request digest. It requires an interactive terminal and the exact word `SIGN`.
- The encrypted wallet is unlocked only on the signer. Each input must belong to an account in that wallet. The generated transaction is self-verified against the same trusted UTXO view.
- The output envelope contains only the signed V2 transaction, network ID, timestamp, original request digest, and per-input Ed25519 approval attestations. Each off-chain approval signs a domain-separated message binding the network, request digest, transaction ID, and signing time. It is created as a new restrictive-permission file and never overwrites an existing file.
- `DecodeOfflineSignedTransaction` rejects oversized data, duplicate/unknown/trailing JSON, wrong network/version, timestamp errors, mismatched request digest, modified inputs/outputs, missing trusted UTXO view, invalid transaction signatures, missing/invalid request-approval attestations, and spent/missing inputs.
- `docufank import-signed-v2 <request-file> <signed-file> <peer-host:port[,peer...]> [database-path] [TLS flags]` checks that the request checkpoint belongs to the active local chain, validates the signed transaction against the current replay-derived UTXO view, then relays it through the existing V2 P2P mempool path to ready peers. It does not unlock or read the wallet.

Important operational limitations:
- The importer currently requires at least one ready peer and relays through the existing P2P protocol. That protocol does not return a remote mempool-acceptance acknowledgement; a successful relay is not proof of confirmation or inclusion in a block.
- The signer uses the existing V2 Ed25519 signature format. It does not add network ID, previous-output amount, or previous-output owner to the V2 signature preimage. The independently verified UTXO view is therefore mandatory; no consensus change was made.
- This implementation is not hardware-wallet support, not a threshold/multisig implementation, and not an external security audit.
- The online importer must run on a machine that has only public chain/request/signed-transaction data. Never copy `wallet.encrypted.json` to that machine.
