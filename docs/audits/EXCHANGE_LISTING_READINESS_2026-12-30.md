# DOCUFANK Exchange Listing Readiness Audit

**Audit date:** 2026-12-30  
**Repository:** `docufank/docufank.chain`  
**Scope:** Repository evidence only. This audit does not certify a deployed network, custody operation, legal status, or exchange acceptance.

## Executive decision

**DOCUFANK is not ready for production exchange listing or for enabling exchange deposits/withdrawals.** The repository contains UTXO V2 consensus and mining components, but the exchange-facing UTXO API, production traffic infrastructure, measured capacity evidence, and external exchange approval are not demonstrated.

Do not advertise DOCUFANK as exchange-ready and do not send founder funds to an exchange until the exchange confirms support for the exact DOCUFANK network and a deposit address is verified inside the authenticated exchange account.

## Readiness matrix

| Area | Repository evidence as of audit | Status | Required exit criteria |
|---|---|---|---|
| UTXO V2 exchange RPC | `internal/p2p_utxo/mining_api.go` exposes authenticated mining health/template/submit endpoints. It is a mining API, not an exchange deposit/withdrawal API. `internal/rpc/rpc.go` is legacy account/nonce RPC and is not a UTXO V2 exchange API. | **Not implemented** | Versioned UTXO V2 read API for network/chain info, blocks, transaction lookup, UTXO/address activity, mempool, plus authenticated raw transaction broadcast; integration tests and reorg-aware indexing. |
| Deposit indexer and confirmations | No verified exchange-grade address indexer, durable cursor, idempotent credit ledger, or reorg reconciliation was demonstrated by this audit. | **Not implemented / unverified** | Index every relevant output, persist cursors, handle reorgs, deduplicate credits, and publish confirmation/finality policy validated by tests. |
| Monitoring and load balancer | Repository tree contains a deployment inventory template with blank host values. No deployed monitoring stack, dashboard, alert rules, or load-balancer configuration/endpoint was evidenced. | **Not deployed** | Deploy redundant RPC gateways and health-aware load balancing; metrics, dashboards, alerts, logs, status page, on-call and incident runbooks. |
| Network capacity | No reproducible public testnet load report or measured TPS, p50/p95/p99 latency, bandwidth, peer scale, recovery, or reorg results was found in the reviewed repository evidence. | **Not tested** | Publish reproducible test environment, workload, commit, hardware, results, error rates, resource ceilings, failover and reorg test outcomes. |
| P2P security and reliability | The latest inspected follow-up CI for `fix/p2p-mtls-handshake-policy` failed on certificate allowlist/revocation and duplicate peer-count tests (run 52703777029). | **Blocking** | Fix the underlying TLS policy and peer deduplication defects; pass unit, integration, race, vet and security workflows on the exact release candidate. |
| Exchange adapter | No production exchange adapter, custody integration, deposit/withdrawal reconciliation, or partner acceptance was evidenced. | **Not implemented / unverified** | Implement against a named willing exchange's documented API; threat-model and test deposits, withdrawals, outages, idempotency and reconciliation. |
| Exchange listing approval | Listing is an external decision by each exchange; no written approval or listing agreement is present in repository evidence. | **Not approved** | Obtain written technical, compliance, legal and commercial approval from the exchange. |
| Founder custody | Founder wallet must remain outside GitHub, CI, deployment images, logs and exchange systems. | **Security condition** | Keep founder signing keys under founder control; verify exchange deposit network/address independently; test with a small amount only after support is confirmed. |

## Evidence reviewed

- `internal/p2p_utxo/mining_api.go`: authenticated mining API endpoints for health, template and submit; not a wallet/deposit RPC.
- `internal/rpc/rpc.go`: legacy account/nonce RPC methods such as `getbalance`, `sendrawtransaction`, and `getblocktemplate`; it is not the UTXO V2 exchange API.
- `deploy/global/inventory/servers.csv`: server role template with blank host values; not proof of deployed nodes.
- `internal/utxo`, `internal/utxoblock`, and `internal/utxomempool`: UTXO and block/mempool code exists, but this does not by itself provide exchange deposit indexing or operational readiness.
- GitHub Actions: the inspected `feat/wallet-encrypted-default` Go CI run 52672510541 passed for its commit. Separately, the inspected P2P follow-up run 52703777029 failed. A passing CI run on another branch does not clear the P2P blocker or certify a release candidate.

## Release gates (must all pass)

1. Freeze a release candidate and publish the network manifest: Network ID, protocol/consensus version, Genesis hash, address format, units, ports, seed policy, and upgrade policy.
2. Resolve P2P mutual-TLS certificate-policy and duplicate-peer failures; run full CI, race, vet, security scans and fuzz/property tests on the same candidate SHA.
3. Implement the UTXO V2 exchange RPC and reorg-aware deposit indexer. Keep legacy account RPC clearly separated.
4. Deploy redundant nodes, RPC gateways, load balancing, monitoring, alerting, backup/restore, incident response and status communications.
5. Operate a public testnet and publish independently reproducible load, failover, restart, catch-up, duplicate transaction and reorganization test results.
6. Complete independent consensus/security review and penetration testing; publish signed release artifacts and checksums.
7. Complete exchange adapter integration and obtain written exchange approval before enabling production deposits/withdrawals.

## Protocol and custody safeguards

- Preserve DOCUFANK V2 consensus and monetary rules; do not change Genesis or supply as part of listing preparation.
- Never commit or upload founder wallet files, encrypted wallet files, private keys, seed phrases, recovery material or passwords.
- Never expose a wallet-unlock or private-key signing endpoint to the public exchange RPC.
- Never claim a TPS, uptime, confirmation guarantee or security certification without measured and reviewable evidence.

## Conclusion

**Current result: NOT READY FOR EXCHANGE LISTING.** The repository is a development foundation, not proof of an operational mainnet or an approved exchange listing. Reassess only after all release gates above have objective evidence.
