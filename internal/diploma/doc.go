// Package diploma provides a tamper-evident digital diploma registry
// built on top of the existing docufank.chain primitives: SHA-256
// document hashing and Ed25519 institutional signatures.
//
// A DiplomaRecord binds a diploma number to an institution, an opaque
// graduate reference, a program, a graduation year, and the SHA-256
// hash of the diploma file. The record is signed by the issuing
// institution's Ed25519 key, so any modification to the record or to
// the file is detectable.
//
// Verification is public and stateless: given a diploma number, the
// registry returns the record; given a file, it computes the SHA-256
// and compares it against the recorded hash. Revocation marks a
// record as invalid without deleting it, preserving the audit trail.
//
// Every issuance and revocation is also appended to a bankingaudit
// Trail, forming a hash-chained, hybrid-signed log of all registry
// operations.
package diploma