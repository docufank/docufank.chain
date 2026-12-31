# DOCUFANK Exchange Listing Readiness

Status: **NOT READY FOR A PUBLIC EXCHANGE LISTING**.

DOCUFANK UTXO V2 is a native UTXO coin/network, not merely an ERC-20 token.
A venue must explicitly support the DOCUFANK network and its deposit/withdrawal
semantics. An ERC-20-only listing path would be a separate wrapped/tokenized
asset design and must not be presented as native DOCU.

This checklist is a delivery gate, not a promise of listing. Only an exchange
can approve its listing, and each exchange may impose additional requirements.

## Current project position

| Workstream | Current evidence | Status |
|---|---|---|
| UTXO V2 consensus and monetary rules | Existing implementation and regression tests; V2 rules must remain frozen | Developed; independent audit outstanding |
| Exchange read API | Authenticated read-only handler prototype | Prototype |
| Transaction/address index | Checksummed sidecar index with active-chain rebuild | Prototype; scale and recovery validation outstanding |
| Deposit observation | Confirmation and reorg event tracker | Local implementation |
| Deposit ledger | Checksummed, atomic file snapshot; idempotent credits and reorg reversals | Single-process prototype |
| Restart reorg recovery | Monitor restores observations from ledger before scanning | CI validation required for latest revision |
| Withdrawal/custody service | No production signing/withdrawal service | Not implemented |
| Public RPC gateway | No deployed gateway, TLS/mTLS termination, WAF/rate limits or DDoS controls | Not deployed |
| Public explorer | No complete production explorer/API deployment | Not ready |
| Mainnet infrastructure | No production VPS/physical nodes, redundancy, monitoring or backups | Not deployed |
| Exchange integration | No partner sandbox certification or exchange acceptance | Not started |
| Security assurance | No independent full-chain/security audit | Outstanding |
| Legal/compliance | No jurisdiction-specific legal opinion or exchange compliance package | Outstanding |
| Liquidity/market operations | No approved market maker or venue liquidity arrangement | Not established |

## Mandatory release gates

### 1. Protocol and asset disclosure
- Publish and verify the exact V2 genesis hash, chain ID/network ID, address
  format, consensus parameters, monetary schedule and maximum supply.
- Publish circulating supply, total issued supply, founder allocation and
  mining distribution methodology with reproducible on-chain evidence.
- Keep V2 consensus and historical chain data unchanged; any future protocol
  upgrade must be versioned and activated transparently.
- Publish node, wallet, SDK and explorer releases with signed checksums and
  reproducible build provenance.

### 2. Mainnet operations
- Deploy multiple independently operated nodes and documented bootstrap peers.
- Operate redundant public RPC gateways behind TLS/mTLS, authentication,
  rate limits, network segmentation and DDoS protections.
- Add service health, chain-tip lag, peer diversity, disk, memory, CPU,
  bandwidth, RPC latency and error-rate monitoring with alerting.
- Test backup/restore, node replacement, reorg recovery and incident response.
- Publish uptime and capacity evidence from representative hardware.

### 3. Exchange deposits and withdrawals
- Replace the single-process file ledger with a shared transactional database
  and durable outbox; enforce unique deposit/event constraints atomically.
- Test deep reorgs, duplicate notifications, interrupted writes, process
  restarts, concurrent workers and recovery from corrupted backups.
- Define confirmation thresholds, coinbase maturity, minimum deposit,
  unsupported-output handling and credit/reversal accounting.
- Build withdrawals as a separate reviewed service with HSM-backed signing,
  dual control, withdrawal limits, address screening, approvals, audit trails,
  reconciliation and emergency pause controls.
- Never expose founder wallet material to RPC, exchange adapters, CI or GitHub.

### 4. Security and assurance
- Complete independent protocol, wallet, node, RPC, explorer, HSM and custody
  security reviews; remediate and publish findings responsibly.
- Perform external penetration testing, fuzzing, dependency/SBOM review,
  key-ceremony exercises and incident-response drills.
- Demonstrate fail-closed behavior for authentication, audit, signer failure,
  stale chain data, database outage and uncertain withdrawal outcomes.
- Keep AI risk scoring advisory; never let an ML model alter consensus,
  balances or settlement decisions autonomously.

### 5. Legal, compliance and exchange package
- Obtain jurisdiction-specific legal advice on asset classification, issuance,
  distribution, disclosures and operating obligations.
- Prepare entity, beneficial ownership, governance, sanctions/AML/KYC,
  privacy/data-protection, tax and market-integrity documentation as required
  by the target venue and jurisdiction.
- Prepare a complete technical integration pack, whitepaper, token/coin
  economics, founder/miner distribution disclosure, incident contacts,
  support procedures and business continuity plan.
- Complete the venue's technical review, test deposits/withdrawals, compliance
  due diligence, market-maker/liquidity arrangements and written approval.

## Safe implementation sequence while infrastructure is unavailable

1. Continue local deterministic tests and GitHub Actions CI.
2. Keep the file-backed ledger explicitly single-process and development-only.
3. Complete monitor/reorg failure tests and API contract tests.
4. Prepare infrastructure-as-code, deployment hardening and operational runbooks
   without claiming that a server has been deployed.
5. When a VPS or physical server is available, deploy a private testnet first,
   measure capacity, then conduct an independent review.
6. Only after the gates above pass, approach exchanges with the complete
   technical, legal and operational package.

## Important limitation

Passing CI proves only that the tested code and checks passed in that CI run.
It does not prove mainnet reliability, custody safety, legal compliance,
liquidity, exchange compatibility or listing approval. No deposits, withdrawals
or listing date should be announced before the relevant gates are complete.
