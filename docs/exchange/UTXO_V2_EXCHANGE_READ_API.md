# DOCUFANK UTXO V2 Exchange Read API

Status: implementation prototype; **not production exchange-ready**.

This package adds an authenticated, read-only HTTP handler for exchange deposit
watchers. It is separate from the legacy account/nonce RPC and does not alter
V2 consensus, Genesis, block rewards, supply, or wallet custody.

## Handler

Create a verified V2 node and handler:

~~~go
db, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
if err != nil { return err }

node, err := p2p_utxo.NewNode(db, databasePath, storage.ConsensusDifficultyRuleV2)
if err != nil { return err }
defer node.Close()

handler, err := p2p_utxo.NewExchangeAPIHandler(node, exchangeReadToken)
if err != nil { return err }

// Serve handler only behind a TLS/mTLS reverse proxy and a rate-limited
// private gateway. Do not bind this handler directly to a public interface.
_ = handler
~~~

The bearer token must be generated outside source control and contain at least
32 characters. Never reuse a founder wallet password, key, or seed as an API
credential. Keep secrets in the deployment secret manager.

## Endpoints

All /v1/exchange/* endpoints require Authorization: Bearer <token>.

| Method | Path | Purpose |
|---|---|---|
| GET | /health | Process-level liveness only; no authentication |\n| GET | /readyz | Minimal active-chain readiness check; no authentication |
| GET | /v1/exchange/network | Network ID, protocol, genesis hash and unit metadata |
| GET | /v1/exchange/chain | Active tip, height, UTXO count and issued supply in duf |
| GET | /v1/exchange/blocks?limit=25&offset=0 | Bounded block listing with pagination |\n| GET | /v1/exchange/block/{height} | Block data and active-chain confirmations |
| GET | /v1/exchange/transaction/{txid} | Find a transaction in the active chain and return confirmations |
| GET | /v1/exchange/address/{address}/utxos | Current unspent outputs and balance in duf |\n| GET | /v1/exchange/address/{address}/transactions?limit=25&offset=0 | Address transaction history with pagination |

A transaction not found in the active chain returns 404. A transaction included
in a block on a side branch is not reported as confirmed. Confirmations are
computed from the current active tip and can decrease after a reorganization;
exchange crediting logic must therefore be reorg-aware and idempotent.


## Explorer query behavior

The read API now supports block listing and address transaction history.
Pagination accepts `limit` from 1 through 100 and a non-negative `offset`;
the default is 25 records from offset 0. Invalid values return HTTP 400.
Responses include `items`, `limit`, `offset`, and `total`.

Address history includes transactions that either create an output for the
address or spend an output previously controlled by the address. Results are
ordered newest block first. The current implementation derives history by
scanning the sidecar transaction index; it is a correctness-first development
implementation and is not suitable for high-volume public traffic. A dedicated
persisted address-history index with incremental journal updates is still
required before production-scale explorer deployment.

The `/v1/exchange/blocks` and address-history routes require the same bearer
authentication as other exchange routes. They are not a public anonymous RPC
contract. A future public explorer should use a separately deployed read-only
gateway with independent rate limits, caching, query budgets and monitoring.

## Operational probes\n\n- `GET /health` is a liveness probe only. It confirms that the handler responds; it does not assert that chain data is usable.\n- `GET /readyz` checks that a non-empty active-chain snapshot exists, the genesis hash matches the first block, and the tip height matches the block count. It is a lightweight readiness signal, not full consensus revalidation and not a check of peer quorum, disk durability, or external gateway health.\n- Keep probe endpoints on a private network or restrict them at the gateway. They reveal only a boolean status and no chain metadata.\n\n## Important limitations before production

- The current transaction and address lookups scan block/UTXO data. They are
  correctness-oriented prototypes, not indexed high-volume queries.
- A persistent transaction/address indexer is now implemented as a sidecar JSON index.
  See `UTXO_V2_EXCHANGE_INDEXER.md` for its rebuild and reorganization behavior.
  It currently rebuilds the full index when the active tip changes; incremental
  journal-based updates are still required for large production chains.
- The handler itself does not start an HTTP listener, configure TLS, enforce
  mTLS, provide rate limiting, or perform DDoS protection. Those controls must
  be supplied by the deployment gateway before any network exposure.
- There is no withdrawal endpoint, wallet unlock, signing, private-key export,
  or founder-wallet access in this API. Withdrawals require a separately
  reviewed signing service and exchange-specific integration.
- Deposit crediting, confirmation policy, exchange callbacks/webhooks,
  idempotency storage, and exchange credentials are not implemented here.
- No production node, load balancer, monitoring stack, capacity benchmark, or
  exchange partner approval is implied by this code.

## Required next steps

1. Add a persistent reorg-aware transaction/address indexer and tests.
2. Add explicit request-rate and concurrency limits at the API gateway, plus
   mTLS, firewall policy, secret rotation, and audit logging.
3. Add integration tests against a multi-block test chain, including reorgs,
   spent outputs, duplicate notifications, malformed requests, and concurrent
   reads while the active tip changes.
4. Deploy redundant testnet nodes and an RPC gateway; measure latency,
   throughput, memory, CPU, disk I/O and bandwidth.
5. Run independent security review and exchange integration tests before
   enabling any deposits or withdrawals.

## Consensus and custody invariants

- Network: docufank-utxo-v2-mainnet.
- Base unit: duf; 1 DOCU = 100,000,000 duf.
- V2 Genesis, monetary rules, and historical chain data remain unchanged.
- This API never needs the founder's private key or wallet file. Founder wallet
  material must remain outside GitHub, CI, node RPC hosts, and exchange systems.