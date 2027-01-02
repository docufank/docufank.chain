# DOCUFANK UTXO V2 Node Operations Runbook

Status: local-development and CI runbook. This document does not claim that
public testnet, production infrastructure, or redundant nodes have been deployed.

## Scope and invariants

- Operate UTXO V2 as its own protocol/network; do not modify V2 genesis,
  consensus, monetary parameters, or historical chain data during operations work.
- Keep node data directories separate. Never let two node processes write the
  same chain database or sidecar index path.
- Keep API tokens, wallet files, private keys, seeds, and encrypted wallet
  backups outside source control and outside public logs.
- Do not enable exchange deposits or withdrawals in a local testnet exercise.

## Local multi-node exercise

1. Build and test the same commit on every node.
2. Give each node its own data directory, listen address, peer configuration,
   log destination, and API index path.
3. Use isolated test keys and test funds only. Never copy a founder or operator
   private key into a test fixture.
4. Start nodes on a private host-only network first. Confirm each node reports
   the expected network ID, protocol version, and genesis hash.
5. Connect peers and verify that block height and best-block hash converge.
6. Stop one node, restart it from its own data directory, and verify that it
   recovers the same active chain.
7. Exercise a controlled reorganization in a disposable test chain and verify
   that index queries no longer report transactions from the abandoned branch.
8. Capture logs, test output, resource use, and the exact commit SHA.

Do not infer production readiness from a successful local exercise.

## Health and readiness

- `GET /health`: liveness only.
- `GET /readyz`: checks for a non-empty chain, matching genesis hash, and
  coherent tip height. It does not perform full consensus validation or prove
  peer connectivity.
- Authenticated `GET /v1/exchange/chain`: inspect network ID, protocol,
  genesis, height, best block, UTXO count, and issued amount.

Keep these endpoints private until a reviewed gateway and access policy exist.
Do not expose the exchange API directly to the public Internet.

## Monitoring baseline to collect

For each node, record:
- process uptime and restart count;
- active peer count and peer connection failures;
- chain height, best-block hash, and time since last accepted block;
- block validation failures and reorganization depth;
- API request count, latency percentiles, 4xx/5xx counts, and rate-limit hits;
- CPU, resident memory, disk free space, disk I/O, and network bandwidth;
- index rebuild duration, index file size, and index synchronization failures.

Alert thresholds must be set from measured testnet baselines, not guessed.
Avoid logging bearer tokens, transaction signing material, or personal data.

## Backup and recovery exercise

1. Stop the node cleanly before taking a filesystem-level snapshot unless the
   storage layer explicitly guarantees a consistent online snapshot.
2. Back up chain data and its required metadata as one versioned recovery set.
3. Record commit SHA, network ID, genesis hash, backup timestamp, and checksum.
4. Restore into a new isolated directory; never overwrite the only copy.
5. Start the restored node in isolation and verify chain integrity and expected
   tip before reconnecting peers.
6. Record recovery time and data-loss window. Repeat periodically.

A JSON sidecar index can be rebuilt from validated chain data; it must not be
treated as the authoritative consensus database.

## Production gates still open

- no physical server, VPS, PostgreSQL, or deployed monitoring stack is currently
  assumed by this repository work;
- no independently operated public testnet nodes or redundant gateway;
- no TLS/mTLS deployment, certificate lifecycle, firewall, or edge DDoS service;
- no measured capacity target or load-test report;
- no automated off-host backup, restore drill, or disaster-recovery evidence;
- no independent security audit or exchange partner certification.

Complete and retain evidence for these gates before any public mainnet or
exchange-facing service is announced.
