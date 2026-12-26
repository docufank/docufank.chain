# P2P V2 transport foundation

This package is an isolated transport foundation for the separate docufank V2 network.

## Included

- Symmetric JSON-line handshake with explicit network ID, protocol version, and Genesis hash.
- Rejects peers from a different network, Genesis, or protocol version.
- Bounded inbound and outbound message sizes.
- Handshake, read, and write deadlines.
- Optional integration with the local `quantumdefense.Guard` for malformed messages and protocol violations.

## Deliberate limitations

This is **not a complete P2P node** and is not yet wired into the CLI or V2 storage. It does not synchronize blocks, relay transactions, select a chain, validate blocks, or persist peer state. The caller must validate every application message using the existing V2 consensus and storage APIs before applying it.

The caller must supply the real V2 NetworkID, protocol version, Genesis hash, local height, and local tip hash. No public listen address or bootstrap peer is enabled by default. The package does not modify legacy `internal/p2p`, `chain.json`, V2 Genesis, consensus, wallet, or `chain-v2.json`.

Quantum Defense is a local abuse-control hook, not quantum cryptography or a claim of quantum resistance.
