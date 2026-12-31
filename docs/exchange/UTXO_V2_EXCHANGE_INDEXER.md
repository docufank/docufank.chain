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
3. The test suite now exercises a competing-chain reorganization containing
   signed ordinary UTXO spends and verifies stale transaction/output removal.
4. The test suite now exercises recovery from a corrupt persisted snapshot.
   Concurrent process locking, backup/restore, and rebuild observability remain
   deployment work.
5. A 1,000-block rebuild benchmark is provided:

   `go test ./internal/p2p_utxo -run '^

The benchmark fixture builds a 1,000-block chain and measures full index
rebuild including JSON persistence. It is intentionally excluded from normal
CI test execution because benchmark results are hardware-dependent.

The current implementation is a step toward exchange integration, not proof
of production throughput or exchange readiness. No withdrawal or founder
wallet access is exposed.
 -bench BenchmarkExchangeIndexerRebuildLargeChain -benchmem`

   This is a reproducible local benchmark harness, not a published capacity
   result. Run it on the target deployment hardware and record Go version,
   CPU, RAM, storage type, ns/op, B/op, and allocs/op before setting limits.
6. Put the API behind TLS/mTLS, request/concurrency limits, firewall rules,
   and a private gateway. The handler itself does not implement those
   deployment controls.

The current implementation is a step toward exchange integration, not proof
of production throughput or exchange readiness. No withdrawal or founder
wallet access is exposed.
