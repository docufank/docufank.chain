# DOCUFANK Multi-chain Interoperability Architecture

Status: design specification only. No external token contracts, bridge, Taproot Asset, or cross-chain transfer is claimed to be deployed or production-ready.

## 1. Canonical asset and supply

- DOCUFANK V2 remains the canonical native ledger and source of truth.
- Preserve the existing V2 Genesis, network ID `docufank-utxo-v2-mainnet`, 21,000,000 DOCU maximum supply, 7,000,000 DOCU Genesis allocation, and all V2 consensus rules.
- 1 DOCU = 100,000,000 duf. External representations should use 8 decimals and an explicitly documented conversion.
- A wrapped DOCU token is a redeemable representation of native DOCU locked in custody; it is not a second independent issuance.
- Aggregate wrapped balances across all destination chains must never exceed the corresponding native DOCU escrow balance. The bridge must maintain a global reserve ledger, not independent per-chain mint allowances.
- Do not mint or deploy any external token until custody, finality, redemption, emergency, and independent audit controls are operational.

## 2. Initial network adapters

| Network | Representation / protocol | Required integration |
| --- | --- | --- |
| Ethereum | ERC-20 | EVM contract, chain-ID binding, event verification, finality policy |
| BNB Smart Chain | BEP-20-compatible ERC-20 interface | Separate deployment, chain-ID and contract-address binding |
| TRON | TRC-20 | TVM contract, TRON address conversion, energy/bandwidth and finality handling |
| Solana | SPL Token (select and pin the exact token program) | Mint authority custody, decimals, metadata, program-ID and commitment verification |
| Bitcoin | Taproot Assets | Bitcoin Taproot UTXOs, asset genesis/proofs, Schnorr/Taproot wallet integration, proof/Universe handling |

Every adapter has a unique immutable tuple: network family, chain ID/genesis identity, token contract or mint/asset ID, decimals, and confirmation/finality policy. Never identify a token by ticker or name alone. Wallets must display the exact chain and contract/mint/asset identifier before sending or receiving.

## 3. Bridge model and V2 limitation

V2 currently validates a single Ed25519 public-key signature for each UTXO input. It has no native script/multisig covenant or bridge-specific consensus operation. Therefore, a trustless on-chain multi-signature escrow cannot be claimed on V2 without a consensus upgrade, which is explicitly out of scope.

A first bridge compatible with unchanged V2 would necessarily be a **federated custody / threshold-signing bridge**:
- A dedicated DOCUFANK bridge escrow key is controlled by a separately audited threshold Ed25519 MPC/HSM custody system. The private signing shares never reside on a single online bridge server.
- Destination token contracts use independent threshold-controlled mint/burn authority.
- Independent watchers observe deposits, withdrawals, contract state, reserves, and chain reorganizations.
- The bridge is explicitly disclosed as federated/custodial until the source chain supports verifiable script-level escrow.
- Do not use the founder wallet or founder address as bridge custody. Founder Vault and bridge custody are separate security domains.

### Lock / mint

1. User sends native DOCU to the published bridge escrow address with a unique deposit reference.
2. Multiple independent watchers validate the transaction, output, amount, destination chain, and source-chain finality.
3. A threshold quorum approves exactly one mint instruction after the source finality threshold is met.
4. Destination contract mints the same number of 8-decimal units to the recipient.
5. The global reserve ledger increments locked native units and minted representation units atomically in its auditable state machine.

### Burn / release

1. User burns the destination representation for a specified DOCUFANK address.
2. Watchers verify the burn event and destination finality.
3. The bridge rejects duplicate event IDs, wrong chain IDs, wrong contract/mint IDs, or already-consumed withdrawals.
4. Threshold custody authorizes release of the matching native DOCU amount, less an explicitly disclosed fee if applicable.
5. The reserve ledger decrements the outstanding representation and escrowed native balance together.

A bridge must never mint on an unfinalized deposit or release on an unfinalized burn. Each message has a unique domain-separated ID binding source chain, destination chain, contract/mint, amount, recipient, nonce, and event/transaction reference.

## 4. High-assurance bridge controls

- Threshold MPC/HSM keys with independent operators and geographically separated signers.
- No founder key, wallet password, seed phrase, or Founder Vault backup in bridge infrastructure.
- Per-chain finality rules and reorg monitoring; do not use one generic confirmation count for every chain.
- Independent watchers and reproducible verification of source and destination events.
- Global mint caps, per-transaction caps, daily caps, rate limits, and reserve reconciliation.
- Emergency pause for new mints/releases, with a documented recovery path and no unilateral arbitrary confiscation.
- Timelocked administrative changes, on-chain role separation, contract upgrade restrictions, and public audit logs.
- Replay protection and chain/contract domain separation on every message.
- Independent contract audits, MPC review, testnet adversarial testing, fuzzing, and bug bounty before mainnet.
- Publish proof-of-reserves and liabilities per chain; reconcile total minted supply against escrowed DOCU continuously.
- Never promise instant, trustless, or atomic bridging until the actual implementation provides those guarantees.

## 5. Bitcoin Taproot and Taproot Assets

Bitcoin Taproot is not simply a new address prefix. Native Taproot support requires Bitcoin transaction construction and validation, BIP340 Schnorr signatures, BIP341 Taproot output/key-path and script-path handling, Bech32m address handling, and PSBT support. DOCUFANK's current Ed25519 transaction format is not Bitcoin-compatible and must remain separate.

For a DOCU asset on Bitcoin, the intended path is a Taproot Assets integration, not representing DOCU as BTC and not inventing a custom `bc1p` token format. The adapter must use a reviewed Taproot Assets implementation, verify asset genesis and transfer proofs, manage proof/Universe data, and pay Bitcoin network fees in BTC. Asset issuance must be backed by the bridge's locked DOCU reserve. Lightning transfers require compatible Taproot Assets channel/edge liquidity and are a later milestone.

## 6. Jombang and Bojonegoro native ecosystem

Initial safe interpretation: **DOCUFANK Jombang** and **DOCUFANK Bojonegoro** are named regional node/community hubs that connect to the same canonical DOCUFANK V2 mainnet. They do not create separate token supplies, Genesis blocks, consensus identities, or duplicate founder allocations.

Each hub may operate independently available full nodes, public RPC/explorer endpoints, community wallets, merchant/payment integrations, and geographically separate bridge watchers. Every node must verify the same V2 Genesis and network ID.

If the intention is instead to create two sovereign native chains with separate chain IDs and Genesis blocks, that is a separate protocol project requiring explicit supply, bridge, and security decisions. Do not create such chains implicitly or duplicate the 21 million DOCU cap.

## 7. Delivery phases and release gates

1. Complete and audit the V2 offline Founder Signer and signed transaction importer.
2. Specify a canonical bridge message schema and global reserve accounting model.
3. Build isolated testnet adapters and token contracts for Ethereum/BNB, TRON, and Solana.
4. Build independent watcher/finality services, threshold custody, and incident controls.
5. Integrate Taproot Assets using a maintained upstream implementation and proof verification.
6. Run public testnets, adversarial bridge tests, independent audits, and staged caps.
7. Mainnet deployment only after independent review, transparent token identifiers, published reserve accounting, and a tested pause/recovery process.

No step in this document changes V2 consensus, Genesis, founder wallet custody, or monetary rules.
