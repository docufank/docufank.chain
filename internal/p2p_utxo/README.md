# UTXO V2 P2P foundation

This package is a separate P2P transport foundation for the UTXO V2 ledger. It deliberately does not replace or silently change the legacy account-chain P2P package.

## Network identity

The version handshake binds peers to all of:
- network ID: `docufank-utxo-v2-mainnet`
- protocol version range
- exact V2 Genesis hash: `55de6c23abc511ecb4f7fe2ab5a871dab9827e14ead6ce5e72be5ccc4d062e85`

A peer is rejected before block synchronization if its network ID, protocol range, or Genesis fingerprint differs.

## Current implementation

- bounded TCP peer count and JSON line size
- read/write/handshake deadlines
- strict JSON decoding (unknown fields and trailing values rejected)
- handshake and verack state checks
- sequential block batch download using tip heights (not block counts)
- explicit continuation request after every batch, including short final batches, followed by `syncdone`
- each received block is checked with the configured V2 difficulty rule and UTXO consensus validator
- local chain is fully replayed from Genesis before accepting peer data
- every candidate batch is replayed from Genesis and persisted through atomic `storage.SaveV2` only after verification
- replay rebuilds the UTXO set and issuance counters from the canonical Genesis, then compares the rebuilt state with the stored database snapshot

## Important limitations — not mainnet-ready

This is an initial transport/synchronization foundation, not a complete public network:
- no headers-first protocol or cumulative-work fork choice
- no fork discovery, chain reorganization, or rollback
- no transaction inventory/relay or UTXO mempool integration
- no peer discovery, seed list, address gossip, or reconnect manager
- no authenticated/encrypted transport, per-IP quotas, rate limiting, or peer ban scoring
- no RPC/CLI activation; the existing `serve` command remains on legacy account-chain P2P
- no V3 consensus activation or V3 block validation

Do not expose this listener to the public internet or advertise a mainnet launch based on this package. It must pass multi-node integration, race, fuzz, adversarial peer, fork/reorg, and independent security review first.

## Example integration (future operator command)

The intended constructor is:

```go
node, err := p2p_utxo.NewNode(db, "data/chain-v2.json", storage.ConsensusDifficultyRuleV2)
if err != nil {
    return err
}
if err := node.Listen(":19333"); err != nil {
    return err
}
```

The database must first be loaded and fully verified using `storage.LoadV2Verified`. Do not pass the legacy `chain.json` database to this package.
