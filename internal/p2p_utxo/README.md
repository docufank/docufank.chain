# docufank UTXO V2 P2P

This package runs a separate Genesis-bound P2P network for the UTXO V2 ledger. It does not replace or modify the legacy account-chain P2P package. TCP is protected by mutual TLS 1.3 when configured; plaintext is restricted to explicit loopback listeners/connections.

## Network identity

The version handshake binds peers to:
- Network ID: `docufank-utxo-v2-mainnet`
- Compatible protocol version range
- Exact V2 Genesis hash: `55de6c23abc511ecb4f7fe2ab5a871dab9827e14ead6ce5e72be5ccc4d062e85`

A fresh Genesis-only node (height 0) is a valid peer. A mismatched network or Genesis is rejected.

## Implemented in this branch

- Bounded TCP peer count, per-message size, full-chain block count (100,000), and cumulative sync payload size (256 MiB per peer session).
- Handshake, verack, strict JSON decoding, and read/write deadlines.
- Correct tip-height reporting (Genesis is height 0).
- Full Genesis-first block download in batches; short final batches are followed by an explicit `syncdone`.
- Full candidate-chain reconstruction and UTXO/supply replay before activation.
- Cumulative-work calculation using the protocol's hexadecimal leading-zero difficulty.
- Fork detection by comparing peer tip hashes, including equal-height divergent tips.
- Reorganization only when a fully replay-validated candidate has strictly greater cumulative work. Equal-work candidates do not replace the active chain.
- UTXO mempool admission, duplicate/double-spend rejection through the existing mempool validator, and transaction relay to ready peers.
- Mempool revalidation after a chain update.
- Bounded peer address exchange, configured seed peers, and exponential reconnect attempts.
- Executable command `serve-v2`, separate from legacy `serve`.
- Multi-node tests for a higher-work fork reorganization and transaction relay.

## Mutual TLS transport

Call `Node.EnableMutualTLS(certFile, keyFile, caFile)` before `Listen`, `Connect`, or `AddSeed`. The node loads its own X.509 certificate/private key and a trusted CA bundle. Both sides must present certificates chaining to that CA; TLS 1.3 is the minimum and the dialer verifies the server name against the peer address.

For explicit node-level authorization, call `Node.SetPeerCertificatePolicy(allowedSHA256, revokedSHA256)` after enabling TLS and before opening network connections. The allowlist must contain at least one SHA-256 fingerprint of an authorized peer leaf certificate (64 hexadecimal characters; colons are accepted). A fingerprint on the revocation list is rejected even if it is also allowlisted. The policy is checked on both inbound and outbound TLS handshakes. Policy updates are concurrency-safe and apply to new handshakes; existing connections must be closed/reconnected to enforce a newly revoked fingerprint immediately. The `serve-v2` and `mine-v2` commands also accept `--tls-allowlist FILE` and optional `--tls-revoked FILE`. Each file contains one leaf-certificate SHA-256 fingerprint per line; blank lines and lines beginning with `#` are ignored. When a policy file is supplied, an allowlist is required. The revoked list is optional and takes precedence over the allowlist.

Use a unique certificate/private key for every node and distribute only the CA certificate. Protect private-key files with operating-system permissions. For rotation, deploy the new certificate fingerprint to peer allowlists before switching the node certificate; remove the old fingerprint after all peers have rotated. Do not reuse the same node certificate across production peers.

A node without mutual TLS may listen/connect only on loopback. Wildcard and non-loopback plaintext endpoints are rejected. Remote TLS peers require explicit certificate/CA configuration. Certificate fingerprint allowlisting and local revocation are available through both the Node API and `--tls-allowlist` / `--tls-revoked` CLI options. If no allowlist is configured, any certificate trusted by the configured CA and valid for the requested hostname is accepted.

## Start a local node

Initialize a new V2 database only if one does not already exist:

```bash
go run ./cmd/docufank init-v2
```

Start the first node listening on TCP port 18334:

```bash
go run ./cmd/docufank serve-v2 127.0.0.1:18334
```

In a second terminal, create a separate Genesis database and start the second node:

```bash
go run ./cmd/docufank init-v2 chain-v2-node2.json
go run ./cmd/docufank serve-v2 127.0.0.1:18335 127.0.0.1:18334 chain-v2-node2.json
```

Each process must use its own database file. Do not run two node processes against the same `chain-v2.json` file.
### Start remote nodes with mutual TLS

Create a certificate and private key for each node, signed by the same trusted CA. The certificate SAN must include the exact DNS name or IP address used in that node's seed address. Keep each private key readable only by the service account.

Example commands (replace the example hostnames and file names with your actual infrastructure):

    go run ./cmd/docufank serve-v2 0.0.0.0:18334 "" chain-v2.json --tls-cert node1.crt --tls-key node1.key --tls-ca network-ca.crt
    go run ./cmd/docufank serve-v2 0.0.0.0:18335 node1.example.net:18334 chain-v2-node2.json --tls-cert node2.crt --tls-key node2.key --tls-ca network-ca.crt

The positional order remains listen-address, seed list, database path; TLS flags may appear anywhere after the command. All three transport flags are required together. For example, add `--tls-allowlist allowed-peers.txt --tls-revoked revoked-peers.txt` to enforce the peer identity policy. Generate fingerprints from each authorized peer leaf certificate with `openssl x509 -in peer.crt -noout -fingerprint -sha256`; copy the value after `=` into the file (the `SHA256 Fingerprint=` prefix is not part of the fingerprint). Colons may be kept or removed. The seed host must match a DNS SAN or IP SAN in the remote node certificate. The same flags are supported by mine-v2.

Do not use example hostnames or certificate files literally. Provision unique per-node identities, restrict P2P access with firewall rules, and never copy private keys into the repository.


The node refuses to start if the local V2 chain cannot pass full replay verification. Do not point it at the legacy `chain.json` database.

## Remaining production blockers

This is an integration/test foundation, not a public-mainnet launch:
- The current V2 difficulty rule remains fixed at difficulty 2; no dynamic difficulty adjustment is introduced here.
- Full-chain sync is used instead of a headers-first/locator protocol and is capped at 100,000 blocks per peer sync.
- Mutual TLS 1.3 with CA-verified client and server certificates is available through `Node.EnableMutualTLS` and the `serve-v2` / `mine-v2` flags `--tls-cert`, `--tls-key`, and `--tls-ca`. Non-loopback plaintext is rejected.
- Enforces a maximum of 4 simultaneous connections per source IP and the configured global peer limit.
- Applies a per-IP token bucket (120-message burst, 2 messages/second refill) to inbound protocol messages.
- Quarantines an IP for 5 minutes after 3 malformed or protocol-invalid sessions/messages.
- These controls are process-local and are not a substitute for firewall-level limits, authenticated transport, or distributed abuse detection.
- Durable mempool persistence and a public transaction-submission RPC remain incomplete.
- The UTXO mempool is in-memory; durable mempool persistence and a public transaction-submission RPC are not yet provided.
- The CLI starts the P2P listener, but production service supervision, metrics, backups, and multi-region deployment are not configured.
- V3 consensus activation, V3 mining rules, and V3 validation/replay are separate work and are not activated by this V2 node.

Keep the listener on localhost unless all mutual-TLS flags are configured with valid per-node identities and the remaining security work and independent review are complete. A green CI run is not proof of a live public network.
