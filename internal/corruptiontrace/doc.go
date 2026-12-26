// Package corruptiontrace provides tools for reconstructing fund flows
// from on-chain transfer data, detecting suspicious patterns, and
// producing a tamper-evident audit trail of the analysis.
//
// It works only on on-chain data (addresses, amounts, timestamps).
// Linking an address to a real identity requires off-chain evidence
// (exchange records, bank accounts, seized devices) and is out of
// scope for this package. The package is an investigative aid, not a
// replacement for law enforcement.
//
// Core capabilities:
//
//   - Directed transfer graph with amounts and timestamps
//   - Fund-flow reconstruction from a source address to a target
//   - Suspicious pattern detection (fan-out/fan-in "mule" structures,
//     rapid layering, large transfers)
//   - Per-address and per-transaction risk scoring
//   - Optional bankingaudit Trail integration for a hash-chained
//     record of every analysis operation
package corruptiontrace