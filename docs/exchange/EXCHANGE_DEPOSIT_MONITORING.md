# DOCUFANK UTXO V2 Exchange Deposit Monitoring

Status: local in-memory observation prototype; not a deposit-crediting service.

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
- The tracker state is process-local and is lost on restart.
- There is no durable event outbox, ledger transaction, or cross-process
  idempotency store yet.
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
