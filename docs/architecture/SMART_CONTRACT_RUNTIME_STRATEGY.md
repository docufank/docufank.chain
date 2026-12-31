# DOCUFANK Smart-Contract Runtime Strategy

Status: implementation plan and isolation rules. No additional VM is enabled on the DOCUFANK V2 base chain by this document.

## Non-negotiable rule

DOCUFANK's current UTXO chain remains the authoritative native ledger. Smart-contract runtimes are isolated application execution environments until a versioned protocol proposal defines deterministic execution, state commitments, fees/gas, resource limits, transaction formats, chain identifiers, replay protection, upgrades, and consensus validation. Never interpret an EVM/Move/Cairo contract as active on the native chain merely because its source code exists in the repository.

## Runtime lanes

| Runtime / language | Role | Integration gate |
|---|---|---|
| Rust | Gateway, deterministic execution host, WASM/FFI boundary and performance-critical services | Memory-safety, deterministic-build and protocol review |
| Solidity | Primary EVM contract authoring lane | Select and audit one EVM runtime, define Chain ID, gas, precompiles and RPC compatibility |
| Vyper | Alternative EVM authoring lane for smaller restricted contracts | Same EVM runtime and audit gates as Solidity |
| Move | Resource-oriented asset/custody experiments | Select Move VM and define resource storage, abilities, gas and verifier rules |
| Cairo | STARK-oriented contract/proof experiments | Define Cairo VM version, proof verifier, state transition and prover/verifier economics |
| OCaml | Formal protocol model, state-machine specification and verification tooling | Model equivalence tests against production implementation |
| C++ | Narrow native/HSM vendor ABI and performance bridge | FFI boundary review, memory safety, sanitizers and fuzzing |
| Python | Research, simulation, data quality, AI model evaluation and offline risk experiments | Read-only; no private keys, no payment authorization or consensus execution |
| TypeScript | Web3 clients, API SDK, dApp and operator UI | Server-side policy remains authoritative |
| Ruby | Partner onboarding, integration tests, sandbox automation | No production secrets or blind payment retries |
| C# / .NET MAUI | Institutional operator and approval applications | Device-bound secure storage; backend dual approval remains mandatory |

## Execution sequencing

1. Freeze native UTXO and monetary consensus interfaces.
2. Publish a versioned transaction and asset interface specification.
3. Build deterministic Rust execution harness and differential test vectors.
4. Select one runtime lane first. Solidity/Vyper share an EVM runtime; Move and Cairo are separate runtimes and must not be combined into one execution path by assumption.
5. Run contract unit, property, fuzz, invariant, reentrancy, access-control, upgrade and gas-bound tests.
6. Add an independently audited state commitment and proof/validation path.
7. Add RPC, chain ID, wallet signing and explorer support only after the runtime is selected.
8. Keep cross-runtime bridges disabled until replay protection, message finality, asset accounting and failure recovery are independently reviewed.

## Financial contract rules

- Use integer minor units and explicit currency metadata; never use floating-point amounts.
- Bind each asset to a chain ID, issuer/authority, decimals/exponent, supply policy and canonical identifier.
- DOCU is not a fiat currency and must never be silently FX-converted.
- Do not bridge assets by trusting an unauthenticated event or an AI model.
- Use dual control for institutional administration and key changes.
- Use explicit expiry, nonce/idempotency, replay protection, pause/kill controls and audited upgrades.
- Contract events are not bank settlement receipts. Fiat settlement requires signed participant evidence and reconciliation.

## Current implementation status

- Go institutional SDK and sandbox rail contracts already exist on the integration branch.
- Rust fixed-point financial primitives are the first Rust code baseline.
- Python privacy-safe analytics and robust-statistics anomaly scoring are research-only baselines.
- Ruby and TypeScript have sandbox/API contract scaffolding.
- Solidity, Vyper, Move, Cairo, OCaml, C++ and .NET MAUI are mapped as isolated future workstreams, not claimed as compiled or deployed runtimes.
- No EVM, Move VM or Cairo VM is currently activated on DOCUFANK V2.
