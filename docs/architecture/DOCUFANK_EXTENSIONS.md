# DOCUFANK Extension Architecture

## Product boundary

DOCUFANK Jombang and DOCUFANK Bojonegoro are extension/support profiles within the
DOCUFANK ecosystem. They are not separate coins, independent blockchains, or
independent consensus networks.

Both profiles use the native DOCUFANK blockchain as their underlying ledger.
They must not create a second monetary supply, independent Genesis block,
independent consensus rules, or a competing native token.

## Analogy to Bitcoin output capabilities

The intended relationship is comparable at a high level to Bitcoin supporting
multiple output/script capabilities such as Native SegWit and Taproot while
remaining on the same Bitcoin network.

This is an architectural analogy only. DOCUFANK Jombang and DOCUFANK Bojonegoro
must not be described as implementations of Bitcoin SegWit or Taproot, and the
analogy does not imply protocol compatibility with Bitcoin.

## Required invariants

- Native DOCUFANK remains the source of truth for DOCU balances and transaction
  settlement.
- Jombang and Bojonegoro extensions must use the native DOCUFANK transaction,
  address, and verification interfaces unless a separately versioned extension
  specification explicitly defines an adapter.
- Extension metadata, APIs, user interfaces, or service integrations must not
  alter V2 Genesis, block validation, transaction encoding, signature hashing,
  subsidy, halving, or maximum supply.
- Extensions must not mint DOCU or represent a second supply.
- Cross-profile references must resolve to native DOCUFANK transaction IDs and
  verifiable on-chain records; off-chain extension data must be clearly
  distinguished from consensus data.
- Extension-specific features must be versioned and tested independently.
  They must not be activated as consensus rules by documentation or UI changes.
- Founder wallet files, private keys, seeds, passwords, and recovery material
  must never be stored in or published through extension repositories,
  configuration, logs, or deployment artifacts.

## Registry and activation boundary

The application registry exposes both profiles as enabled service profiles:
- `jombang` — DOCUFANK Jombang
- `bojonegoro` — DOCUFANK Bojonegoro

Both resolve to the same native network ID, `docufank-utxo-v2-mainnet`. The
`docufank extensions` CLI command lists the registered profiles and their
native network binding. This enables profile discovery and selection at the
application layer; it does not imply that profile-specific services, operators,
endpoints, or infrastructure have been deployed.

## Scope still requiring a feature specification

The names Jombang and Bojonegoro identify extension profiles, not yet a complete
technical protocol. Before implementing profile-specific behavior, define the
supported services, identity/authorization model, data schema, API boundaries,
availability requirements, and how each profile references native DOCUFANK
transactions. Keep all such behavior outside V2 consensus unless a separately
reviewed protocol upgrade is explicitly approved.
