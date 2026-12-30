# DOCU V2 External Miner

A standalone CPU miner that connects to the DOCU V2 Mining API, requests a
payout-bound work template, searches nonces using the repository's canonical
DOCU V2 header hash, and submits a valid solution automatically.

The miner does not hold private keys. The payout address is supplied to the
API when requesting a template; the node constructs the coinbase transaction.
The miner changes only the nonce and the resulting hash.

## Build

Requires the Go version declared by the repository's `go.mod` (Go 1.24.2).

```powershell
go build -o docufank-miner.exe ./cmd/docufank-miner
```

## Three-role multi-node integration test

Run the automated integration test with:

```powershell
go test ./cmd/docufank-miner -run TestExternalMinerSubmitsOverAPIAndBlockRelaysToMutualTLSPeer -v
```

The test creates two independent V2 nodes with ephemeral mutual-TLS certificates,
connects them over P2P, runs the authenticated mining API on the first node,
then exercises the external miner client and verifies that the accepted block
is relayed to and durably replayed by the second node.

## Run against a local node

Start a verified DOCU V2 node with the Mining API enabled first. In the same
PowerShell session used to run the miner, set the same API token as the node:

```powershell
$env:DOCUFANK_MINING_API_TOKEN = "YOUR_LONG_RANDOM_SECRET"
.\docufank-miner.exe --api http://127.0.0.1:18335 --address "YOUR_DOCU_ADDRESS" --workers 4
```

Or run directly without building:

```powershell
go run ./cmd/docufank-miner --api http://127.0.0.1:18335 --address "YOUR_DOCU_ADDRESS" --workers 4
```

For a remote mining API, use an HTTPS URL. The miner deliberately refuses to
send its bearer token over non-loopback plaintext HTTP. Never expose the
loopback-only node API directly to the Internet; put it behind a correctly
configured TLS reverse proxy and firewall.

## Options

- `--api`: API base URL (default `http://127.0.0.1:18335`).
- `--address`: DOCU payout address (required).
- `--workers`: CPU worker goroutines (default: logical CPU count; range 1–4096).

The token is read from `DOCUFANK_MINING_API_TOKEN`; it is never accepted as a
command-line argument and should not be committed to source control.

The miner displays job height/difficulty, approximate hash rate, total hashes,
and accepted block information. It requests a fresh template after each
accepted block and after a stale/expired job response. Ctrl+C stops workers
cleanly.

## Consensus compatibility

The miner calls the same `utxoblock.BlockV2.CalculateHash()` implementation
used by the node: fixed-width big-endian V2 header serialization and
double-SHA256, followed by the existing leading-hex-zero difficulty check.
No block, transaction, address, Genesis, subsidy, halving, or supply rules
are modified. This is a CPU reference miner for test-network development,
not a claim of production/mainnet readiness.
