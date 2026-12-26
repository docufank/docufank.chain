// Package bankingaudit provides a tamper-evident, hybrid-signed audit
// trail for banking operations.
//
// Each Entry is chained to the previous one via SHA-256 over the
// previous hash, sequence number, timestamp, tenant/actor references,
// operation, and payload. Modifying any entry breaks the chain and is
// detected by Verify.
//
// Every entry carries two independent signatures:
//
//   - Ed25519 (stdlib crypto/ed25519)
//   - HMAC-SHA256 over the entry hash with a shared secret
//
// The HMAC signature is a placeholder for a post-quantum signature
// (ML-DSA / Dilithium). It provides defense-in-depth: even if Ed25519
// is broken by a future quantum computer, the HMAC signature (using a
// secret that is never transmitted) still binds the entry to the trail
// owner. Upgrade path: replace hmacSign/hmacVerify with ML-DSA-65 once
// the project adopts a post-quantum library such as cloudflare/circl.
package bankingaudit