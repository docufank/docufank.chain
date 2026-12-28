# docufank Mainnet Readiness Audit

**Status: NOT READY FOR MAINNET**
**Audit type:** Static source review of the current `main` branch. This is not a cryptographic audit, runtime test, penetration test, or independent consensus review.
**Scope:** Genesis V2, monetary V2/V3 parameters, UTXO consensus and storage replay, and the existing P2P implementation.

## Executive summary

The repository contains meaningful building blocks, but the current P2P node is not yet the networking layer for the UTXO V2 chain. The inspected `internal/p2p/p2p.go` imports the legacy account-based `block`, `chain`, `mempool`, `state`, and `tx` packages. Its block synchronization validates a legacy `chain.Chain`; it does not exchange or validate `utxoblock.BlockV2` using `storage.ReplayV2` and the UTXO consensus state.

Do not announce or operate a public mainnet using this P2P implementation as if it were connected to the UTXO V2 ledger.

## Confirmed protocol parameters (preserve; do not silently modify)

### V2
- Founder/genesis address: `df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f`.
- Genesis timestamp: `1798070400`.
- Genesis difficulty: `0`; genesis previous hash is all zeroes.
- Genesis hash: `55de6c23abc511ecb4f7fe2ab5a871dab9827e14ead6ce5e72be5ccc4d062e85`.
- Genesis Merkle root: `ba5cb5da7257853e1dffccbcdb21da7dd2ac8b6bfd468b9a3e6e4ac554a4baad`.
- V2 genesis allocation is sourced from `monetary.GenesisAllocation`; the repository's established V2 allocation is 7,000,000 DOCU and remains part of the 21,000,000 DOCU cap.
- V2 non-genesis difficulty rule currently returns fixed difficulty 2 in `storage.ConsensusDifficultyRuleV2`.

### V3
- Initial subsidy: 50 DOCU per block.
- Halving interval: 210,000 blocks.
- Founder mining allocation: 7,000,000 DOCU.
- Public mining allocation: 14,000,000 DOCU.
- Maximum supply: 21,000,000 DOCU.
- V3 genesis allocation: 0 DOCU.
- V3 founder mining is a separate earned-mining allocation; do not confuse it with V2's genesis allocation.
- The reviewed `internal/monetary/v3.go` contains parameter and allocation helpers. This audit did not establish that a complete V3 block-validation, state-transition, persistence, and P2P activation path is implemented.

## Findings

### F-01 — Critical: P2P is connected to the legacy account chain, not UTXO V2
**Evidence:** `internal/p2p/p2p.go` imports legacy `internal/block`, `internal/chain`, `internal/mempool`, `internal/state`, and `internal/tx`. The wire `BlocksPayload` carries `[]block.Block`; incoming batches are appended to a copied legacy `chain.Chain` and checked with `candidate.Validate()`.
**Risk:** Nodes can appear connected and synchronize a different ledger model from the UTXO V2 chain used by the current wallet/consensus work.
**Required action:** Build a separate UTXO-native P2P service using `utxoblock.BlockV2`, `utxomempool`, `storage.DatabaseV2`, and replay/consensus validation. Do not retrofit by type-casting or trusting remote snapshots.

### F-02 — Critical: P2P handshake does not bind peers to the UTXO Genesis hash
**Evidence:** `VersionPayload` contains NetworkID, protocol versions, height, and tip only. It has no genesis hash, chain/consensus version, or feature negotiation.
**Risk:** A peer with a conflicting ledger that reuses the same NetworkID can pass the current network identity check.
**Required action:** The UTXO protocol handshake must include and strictly compare network magic/ID, protocol version range, ledger/consensus version, and the exact expected Genesis hash before accepting inventory or blocks.

### F-03 — High: Existing sync is height-oriented and lacks cumulative-work chain selection
**Evidence:** The current handshake requests blocks only when peer height is greater; equal-height differing tips are logged. The block path appends sequential indices to the local legacy chain.
**Risk:** Height is not a safe chain-selection metric when difficulty can vary. There is no demonstrated fork discovery, cumulative-work comparison, reorganization, or atomic UTXO rollback/replay for UTXO V2.
**Required action:** Define and test fork-choice using the consensus-defined cumulative work. Implement bounded headers-first sync, common-ancestor discovery, candidate validation, reorg handling, and atomic state/database replacement.

### F-04 — High: V2 difficulty is fixed at 2 for every non-genesis block
**Evidence:** `storage.ConsensusDifficultyRuleV2` returns 2 for all heights greater than zero.
**Risk:** This is not a difficulty retarget algorithm. Real-world block timing and miner hash-rate changes can make block production stall or become too fast. Changing it after launch would be a consensus fork.
**Required action:** Treat the current fixed rule as a consensus parameter, not an incidental implementation detail. Before mainnet, either explicitly approve a deterministic retarget rule with test vectors and a new protocol/genesis version, or document and accept the fixed-difficulty behavior. Never silently change the existing V2 rule.

### F-05 — High: V3 parameters are not proof of a launch-ready V3 consensus
**Evidence:** Reviewed V3 file provides subsidy and allocation arithmetic helpers. The reviewed UTXO V2 replay uses V2 state and V2 difficulty rule.
**Risk:** Publishing V3 parameters without a complete and activated V3 validation/replay/network path can cause nodes to disagree about subsidy, founder/public allocation, and valid blocks.
**Required action:** Require a complete versioned V3 consensus specification, block/state validation, founder mining gate, subsidy/fee accounting, replay, storage migration, and cross-version rejection tests before enabling V3 on any public network.

### F-06 — High: UTXO database structural validation is not a substitute for replay
**Evidence:** `DatabaseV2.Validate` checks structural fields, links, proof of work, issuance bounds, and duplicate UTXOs. `ReplayV2` rebuilds state from genesis and compares issuance and UTXO snapshots.
**Risk:** Callers that use `LoadV2`/structural validation alone may treat a database as fully verified without replaying transaction/state transitions.
**Required action:** All node startup, peer import, backup restore, and operator verification paths must use verified replay with the correct consensus difficulty rule. Audit every caller before launch.

### F-07 — High: P2P transport lacks demonstrated production abuse controls
**Evidence:** Existing P2P uses newline-delimited JSON over TCP and message-size caps/timeouts, but the reviewed file does not demonstrate peer authentication, encrypted transport, per-peer rate limits, connection quotas, address scoring/ban policy, or bounded aggregate memory/work budgets.
**Risk:** Public nodes may be exposed to resource exhaustion, peer spoofing, traffic observation, and abusive message floods.
**Required action:** Add explicit connection and per-IP limits, message-specific bounds, rate limiting, peer scoring/bans, safe logging, authenticated/encrypted transport strategy, and adversarial tests. Do not treat a network ID as authentication.

### F-08 — Medium: Mainnet identity and release operations are incomplete
**Evidence:** The legacy P2P has a hard-coded `docufank-mainnet` NetworkID, but the UTXO handshake does not bind to the fixed V2 Genesis hash. The reviewed scope did not establish a signed release process, seed-node governance, reproducible builds, or an operator runbook.
**Risk:** Misconfigured or unofficial binaries and seed lists can split or impersonate the intended network.
**Required action:** Publish a versioned network manifest, genesis fingerprint, protocol compatibility policy, signed checksums/releases, reproducible build instructions, seed-node policy, and incident/upgrade process.

## Required mainnet gates

- [ ] Freeze and independently verify the exact V2 Genesis block, transaction ID, Merkle root, hash, timestamp, address, and monetary constants against reproducible test vectors.
- [ ] Publish an explicit V2-versus-V3 protocol activation policy; preserve V2 behavior and legacy data.
- [ ] Implement UTXO-native P2P and handshake bound to exact Genesis hash and consensus version.
- [ ] Implement fork-choice by cumulative work, reorg safety, headers-first sync, and atomic verified state updates.
- [ ] Ensure all untrusted blocks are validated by consensus and all imported databases pass full replay.
- [ ] Add fuzzing, race tests, property tests, malformed-message tests, disconnect/reconnect tests, partition/reorg tests, and multi-node integration tests.
- [ ] Add peer quotas, rate limits, bans/scoring, transport security, and resource ceilings.
- [ ] Audit wallet signing, key storage, RPC authentication, filesystem permissions, backups, and secret handling.
- [ ] Run a public testnet with independently operated nodes and publish test results before any mainnet announcement.
- [ ] Obtain independent security and consensus review; document unresolved findings and sign-off.

## Launch decision

**NO-GO.** This repository snapshot is not approved for public mainnet operation. The first implementation milestone should be a UTXO-native P2P node and a Genesis-bound handshake, followed by verified synchronization and fork-choice. This audit document intentionally does not alter Genesis, monetary rules, difficulty, wallet keys, or consensus behavior.
