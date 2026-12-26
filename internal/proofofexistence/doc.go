// Package proofofexistence provides anchored timestamp proofs: given
// a document, it produces a certificate that the document existed at
// a specific point in time, anchored to a Merkle root.
//
// The certificate is signed by the issuer's Ed25519 key and contains
// the document hash, the Merkle root, the leaf index, and the Merkle
// inclusion proof. Anyone can verify it without trusting the issuer,
// as long as they have the Merkle root.
package proofofexistence