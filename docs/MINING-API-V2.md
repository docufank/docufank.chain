# DOCU V2 Native Mining API

This API supplies native DOCU V2 work. It is not Bitcoin GBT and does not
consume libblkmaker. It uses the existing DOCU V2 block header, Merkle-root,
double-SHA256, and leading-hex-zero proof-of-work rules.

## Security

A bearer token of at least 32 characters is mandatory. Bind the HTTP listener
to loopback or a trusted private interface, or place it behind TLS. Never
expose plain HTTP with a bearer token to the public Internet.
Send `Authorization: Bearer <token>`. JSON bodies reject unknown fields and
are limited to 1 MiB.

## Endpoints

- `GET /health`: authenticated network and height status.
- `POST /v1/mining/template`: JSON request `{"miner_address":"<DOCU address>"}`.
  Response includes `job_id`, `expires_at`, `network_id`, and the complete
  V2 block template. The coinbase payout address, transactions, Merkle root,
  timestamp, previous hash, height, version, and difficulty are fixed.
- `POST /v1/mining/submit`: JSON request
  `{"job_id":"<id>","nonce":123,"hash":"<64 hex chars>"}`.

The API reconstructs the candidate from its stored template, accepts only the
submitted nonce and hash, verifies proof of work, then uses the node's normal
full-chain consensus replay, durable persistence, and peer relay. Jobs expire
after ten minutes, are single-use, and are bounded to 256 active jobs.

## Consensus safety

No V2 serialization, hash, difficulty, subsidy, halving, Genesis, supply, or
transaction rule is changed. Coinbase is created for the address that
requested the work; the reward is not redirected to a founder wallet.
