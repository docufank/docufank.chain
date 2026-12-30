# DOCUFANK UTXO V2 Exchange Indexer

Status: persistent index prototype; not production exchange-ready.

The exchange read API now uses a local persistent transaction/address index
instead of scanning all blocks for each transaction or address request.

## Index files and lifecycle

The API creates a sidecar file next to the node database:

`<node-database-path>.exchange-index.json`

The file contains:
- indexed active-chain block hashes by height;
- transaction ID to transaction/block metadata;
- address to currently unspent outputs.

The index file is written atomically using a temporary file, fsync, and rename,
with restrictive file permissions. It contains public chain data only, never
wallet secrets or signing material.

On API startup and before transaction/address queries, the indexer compares
its stored block-hash sequence with the current active chain. If any height,
tip, or hash differs, it rebuilds the complete index from the supplied active
chain. This makes reorganization handling deterministic: stale fork records
are discarded rather than reported as confirmed.

## Correctness boundary

- The node must provide a chain already validated by its consensus replay.
- The indexer also checks genesis identity, contiguous heights, and previous
  block links before replacing the current index.
- The indexer processes transactions in block order, removes spent outputs
  from address UTXO sets, and adds newly created outputs.
- Transaction lookups return only transactions in the current active chain.
- Confirmations are calculated against the active tip and can decrease after
  a reorganization. Exchange crediting must wait for its configured
  confirmation threshold and reverse pending credits after a reorg.
- The indexer rebuilds the full chain on any active-chain change. This is
  intentionally simple and safe for the initial implementation, but can be
  expensive for long chains.

## Deployment requirements still outstanding

1. Run index synchronization as a supervised background service rather than
   relying only on request-triggered synchronization.
2. Add a database-backed or append-only journal index for large-chain
   incremental updates and bounded reorg rollback.
3. Add integration fixtures containing ordinary spends, multiple outputs,
   same-block spends where consensus permits them, and competing-chain reorgs.
4. Add corruption recovery, concurrent process locking, backup/restore, and
   index rebuild observability.
5. Put the API behind TLS/mTLS, request/concurrency limits, firewall rules,
   and a private gateway. The handler itself does not implement those
   deployment controls.
6. Benchmark index rebuild and query latency on a representative testnet
   dataset before publishing capacity claims.

The current implementation is a step toward exchange integration, not proof
of production throughput or exchange readiness. No withdrawal or founder
wallet access is exposed.
