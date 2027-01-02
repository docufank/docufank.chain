# DOCUFANK UTXO V2 Exchange Deposit Monitoring

Status: local file-backed deposit ledger prototype; not production exchange-ready.

## Scope

The deposit observer is a read-only component over the validated active-chain
exchange index. It extracts ordinary (non-coinbase) transaction outputs paid
to configured DOCUFANK addresses and associates each address with an opaque
internal account reference.

It emits deterministic state-transition events:

- `pending`: the output is on the active chain but has fewer than the
  configured minimum confirmations.
- `confirmed`: the output has reached the configured threshold.
- `reorged`: a previously observed output is no longer on the active chain,
  or the same transaction output is now included under a different block hash.

A reorg event is emitted before a new pending event when the same transaction
output is re-included on a different fork. Event consumers must reverse any
prior credit and process every event idempotently using `event_id`.

## Local use

The component currently consists of:

- `ExchangeIndexer.ExchangeDepositOutputs(addressAccounts, tipHeight)`
- `NewExchangeDepositTracker(minConfirmations)`
- `ExchangeDepositTracker.Reconcile(activeObservations)`

Address mappings must contain valid DOCUFANK addresses and opaque account
references. Do not put customer names, email addresses, phone numbers, bank
account numbers, or other PII into account references or chain outputs.

Coinbase outputs are deliberately excluded in this initial version. Miner
payout deposits require a separately defined coinbase maturity policy before
they can be observed for exchange credit.

## Safety boundary

- This component does not credit exchange balances or move funds.
- It does not expose wallet unlock, signing, withdrawal, or private keys.
- It does not automatically retry or replay financial ledger operations.
- It is not wired to a public HTTP endpoint.
- The standalone tracker is process-local; when used through
  `ExchangeDepositMonitor`, it is rehydrated from the file-backed ledger on
  every scan and after restart.
- There is no durable transactional outbox or cross-process idempotency store.
- It has not been integrated with an exchange partner or tested against a
  deployed node.

The in-memory tracker is for deterministic unit/race testing only. Before any
real deposit crediting, implement a durable transactional ledger/outbox with
unique event IDs, exactly-once effect through idempotent processing, reorg
reversal accounting, confirmation policy by asset/network, and operator
reconciliation. A PostgreSQL-backed implementation can be added when the
user's database and server infrastructure is ready.

## Required production controls

1. Persist watcher cursor, observations, transition events, and ledger effects
   atomically in a shared durable store.
2. Use unique constraints for deposit identity and event ID, with atomic
   account credit/reversal and outbox insertion.
3. Reconcile active-chain block hashes continuously and detect deep reorgs.
4. Define confirmation thresholds and coinbase maturity per exchange policy.
5. Add authenticated monitoring, bounded queueing, alerting, audit retention,
   and backup/restore drills.
6. Independently review the exchange ledger and signing/custody boundary.
7. Run multi-node integration, failure injection, and capacity tests before
   enabling deposits.

This implementation advances exchange integration readiness but does not make
DOCUFANK mainnet or exchange listing production-ready.


## Phase 4B: local deposit ledger

A file-backed ledger prototype is available in
`internal/p2p_utxo/exchange_deposit_ledger.go`. It consumes tracker events and:

- records pending observations without crediting balances;
- posts a credit only for a confirmed event;
- appends an immutable reversal entry when a previously credited output is
  reorged;
- deduplicates event IDs and supports restart recovery from a checksummed,
  atomically replaced JSON snapshot;
- serializes concurrent calls made through the same ledger instance.

The ledger permits a negative account balance after a reorg reversal. This is
intentional debt visibility, not permission to withdraw: any exchange consumer
must freeze withdrawals and trigger reconciliation when an account is
negative. Never silently clamp a reversal to zero because that would hide an
uncollectable liability.

### Temporary-storage limitations

The file-backed store is a single-process development implementation. The
monitor restores its reorg cursor from the ledger after restart, but the store
does not provide a cross-process lock, shared multi-node transaction isolation,
replication, or a database-backed transactional outbox. Run only one writer
process against a given ledger file. A checksum detects accidental corruption,
not a malicious local rewrite. Backups and operator recovery are not yet
implemented. Do not use this prototype to custody customer funds or credit
real exchange accounts.

Use `NewExchangeDepositMonitor` to coordinate indexer observations, tracker
transitions, and ledger application. If a ledger write fails partway through a
batch, the monitor restores tracker state from the ledger so the next scan can
re-emit any unapplied transition.

The storage interface is the migration seam for a future PostgreSQL adapter.
That adapter must enforce unique event IDs and deposit transition constraints
inside database transactions, atomically write ledger entries and an outbox,
and support serializable or equivalent row-level concurrency control.

### Phase 4B tests

Local CI tests cover pending/no-credit, confirmed/credit, duplicate event
idempotency, reorg reversal, restart recovery, corrupt snapshot fail-closed,
concurrent duplicate submissions, restart recovery, reorg detection after
restart, and re-confirmation after a repeated reorg.
These tests do not establish multi-process or production durability.


## Phase 4D: exchange API request controls

The authenticated read API now applies a bounded process-local fixed-window
rate limit before serving health and exchange routes:

- default budget: 120 requests per direct client address per minute;
- tracked client state is capped at 4,096 entries and expired windows are
  reclaimed during requests;
- excess requests receive HTTP 429 and a `Retry-After` header;
- the limiter uses the socket peer address and deliberately does not trust
  caller-supplied `X-Forwarded-For` values.

This is a per-process abuse-control layer only. Behind a reverse proxy, the
socket peer may be the proxy; configure equivalent or stronger limits at the
trusted edge. Do not enable forwarded-address parsing without an explicit
trusted-proxy allowlist. The in-memory budget resets on restart and is not
shared across replicas. It does not provide DDoS protection, identity-based
quotas, distributed fairness, or production availability guarantees.

### Phase 4D verification boundary

Unit tests cover fixed-window reset, bounded client-state reclamation,
concurrent requests, HTTP 429 responses, and retry hints. GitHub Actions must
still execute the repository's complete test, race, vet, and cross-platform
checks for the commit. The API remains a read-only prototype; this phase does
not implement webhook delivery, a durable transactional outbox, withdrawals,
custody, partner certification, or production deployment.
