// Package zkproof implements a Schnorr proof of knowledge over the
// NIST P-256 curve. Given a secret scalar x and public point Y = x*G,
// the prover can convince a verifier that they know x without
// revealing x.
//
// This is a non-interactive proof via the Fiat-Shamir heuristic. It is
// suitable for proving ownership of a key or knowledge of a preimage
// without disclosing the secret.
package zkproof
