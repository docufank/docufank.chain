//go:build cgo

package bankingbridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	blst "github.com/supranational/blst/bindings/go"
)

const (
	BLSProfile = "draft-irtf-cfrg-bls-signature-06"
	// Pinned to draft-irtf-cfrg-bls-signature-06, Section 4.2.3,
	// minimal-public-key-size Proof-of-Possession variant.
	BLSSignatureDST = "BLS_SIG_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_"
	BLSPopDST       = "BLS_POP_BLS12381G2_XMD:SHA-256_SSWU_RO_POP_"
)

type BLSVerifier struct {
	Keys *KeyRegistry
}

func (r *KeyRegistry) RegisterBLS(keyID string, publicKey, proofOfPossession []byte) error {
	if r == nil || keyID == "" {
		return errors.New("key registry and key ID are required")
	}
	pk := new(blst.P1Affine).Uncompress(publicKey)
	if pk == nil || !pk.KeyValidate() {
		return errors.New("invalid BLS12-381 public key or subgroup")
	}
	pop := new(blst.P2Affine).Uncompress(proofOfPossession)
	if pop == nil || !pop.SigValidate(true) ||
		!pop.Verify(true, pk, true, publicKey, []byte(BLSPopDST)) {
		return errors.New("BLS proof of possession is invalid")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.keys[keyID]; ok {
		if existing.Scheme == SchemeBLSPOP && bytes.Equal(existing.PublicKey, publicKey) && existing.ProofOfPossessionVerified {
			return nil
		}
		return errors.New("key ID is already registered with different key material")
	}
	r.keys[keyID] = KeyRecord{
		ID:                        keyID,
		Scheme:                    SchemeBLSPOP,
		PublicKey:                 append([]byte(nil), publicKey...),
		ProofOfPossessionVerified: true,
	}
	return nil
}

func (v BLSVerifier) VerifyBLS(message [32]byte, signature Signature) error {
	if signature.Scheme != SchemeBLSPOP || signature.KeyID == "" || v.Keys == nil {
		return errors.New("BLS signature metadata or key registry is missing")
	}
	record, ok := v.Keys.lookup(signature.KeyID, SchemeBLSPOP)
	if !ok || !record.ProofOfPossessionVerified {
		return fmt.Errorf("BLS key %q is not registered with a valid proof of possession", signature.KeyID)
	}
	pk := new(blst.P1Affine).Uncompress(record.PublicKey)
	if pk == nil || !pk.KeyValidate() {
		return errors.New("registered BLS public key is invalid")
	}
	sig := new(blst.P2Affine).Uncompress(signature.Bytes)
	if sig == nil || !sig.SigValidate(true) ||
		!sig.Verify(true, pk, true, message[:], []byte(BLSSignatureDST)) {
		return errors.New("BLS12-381 signature verification failed")
	}
	return nil
}

type HSMBLSSigner struct {
	Provider HSM
	KeyID    string
	Verifier BLSVerifier
}

func (s HSMBLSSigner) SignBLS(ctx context.Context, digest [32]byte) (Signature, error) {
	if s.Provider == nil || s.KeyID == "" || s.Verifier.Keys == nil {
		return Signature{}, errors.New("HSM provider, key ID, and verification registry are required")
	}
	raw, err := s.Provider.Sign(ctx, s.KeyID, SchemeBLSPOP+";"+BLSSignatureDST, digest[:])
	if err != nil {
		return Signature{}, fmt.Errorf("HSM BLS signing: %w", err)
	}
	result := Signature{Scheme: SchemeBLSPOP, KeyID: s.KeyID, Bytes: append([]byte(nil), raw...)}
	if err := s.Verifier.VerifyBLS(digest, result); err != nil {
		return Signature{}, fmt.Errorf("HSM returned an invalid BLS signature: %w", err)
	}
	return result, nil
}

// AggregateBLSSignatures aggregates signatures over the same message. Every
// participant key must be registered with a verified proof of possession
// before FastAggregateVerify is allowed.
func AggregateBLSSignatures(signatures [][]byte) ([]byte, error) {
	if len(signatures) < 2 {
		return nil, errors.New("at least two BLS signatures are required for aggregation")
	}
	parsed := make([]*blst.P2Affine, 0, len(signatures))
	for _, raw := range signatures {
		sig := new(blst.P2Affine).Uncompress(raw)
		if sig == nil || !sig.SigValidate(true) {
			return nil, errors.New("invalid BLS signature in aggregate")
		}
		parsed = append(parsed, sig)
	}
	aggregate := new(blst.P2Aggregate)
	if !aggregate.Aggregate(parsed, true) {
		return nil, errors.New("BLS signature aggregation failed")
	}
	return aggregate.ToAffine().Compress(), nil
}

func (v BLSVerifier) FastAggregateVerify(message [32]byte, aggregateSignature []byte, keyIDs []string) error {
	if v.Keys == nil || len(keyIDs) < 2 {
		return errors.New("key registry and at least two signer keys are required")
	}
	pks := make([]*blst.P1Affine, 0, len(keyIDs))
	seen := make(map[string]struct{}, len(keyIDs))
	for _, keyID := range keyIDs {
		if _, exists := seen[keyID]; exists {
			return fmt.Errorf("duplicate BLS key ID %q", keyID)
		}
		seen[keyID] = struct{}{}
		record, ok := v.Keys.lookup(keyID, SchemeBLSPOP)
		if !ok || !record.ProofOfPossessionVerified {
			return fmt.Errorf("BLS key %q lacks a verified proof of possession", keyID)
		}
		pk := new(blst.P1Affine).Uncompress(record.PublicKey)
		if pk == nil || !pk.KeyValidate() {
			return fmt.Errorf("BLS key %q is invalid", keyID)
		}
		pks = append(pks, pk)
	}
	sig := new(blst.P2Affine).Uncompress(aggregateSignature)
	if sig == nil || !sig.SigValidate(true) ||
		!sig.FastAggregateVerify(true, pks, message[:], []byte(BLSSignatureDST)) {
		return errors.New("BLS fast aggregate verification failed")
	}
	return nil
}
