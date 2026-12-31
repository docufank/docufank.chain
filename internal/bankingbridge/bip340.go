package bankingbridge

import (
	"context"
	"errors"
	"fmt"

	"github.com/btcsuite/btcd/btcec/v2/schnorr"
)

type BIP340Verifier struct {
	Keys *KeyRegistry
}

func (v BIP340Verifier) VerifySchnorr(message [32]byte, signature Signature) error {
	if signature.Scheme != SchemeBIP340 || signature.KeyID == "" || v.Keys == nil {
		return errors.New("BIP-340 signature metadata or key registry is missing")
	}
	record, ok := v.Keys.lookup(signature.KeyID, SchemeBIP340)
	if !ok {
		return fmt.Errorf("unknown BIP-340 key %q", signature.KeyID)
	}
	pub, err := schnorr.ParsePubKey(record.PublicKey)
	if err != nil {
		return errors.New("registered BIP-340 public key is invalid")
	}
	sig, err := schnorr.ParseSignature(signature.Bytes)
	if err != nil {
		return errors.New("invalid BIP-340 signature encoding")
	}
	if !sig.Verify(message[:], pub) {
		return errors.New("BIP-340 signature verification failed")
	}
	return nil
}

// HSM is a narrow adapter contract. Implementations must map mechanism names
// to vendor-approved HSM operations and must never export private key bytes.
type HSM interface {
	Sign(context.Context, string, string, []byte) ([]byte, error)
	PublicKey(context.Context, string, string) ([]byte, error)
}

type HSMBIP340Signer struct {
	Provider HSM
	KeyID    string
	Verifier BIP340Verifier
}

func (s HSMBIP340Signer) SignSchnorr(ctx context.Context, digest [32]byte) (Signature, error) {
	if s.Provider == nil || s.KeyID == "" || s.Verifier.Keys == nil {
		return Signature{}, errors.New("HSM provider, key ID, and verification registry are required")
	}
	raw, err := s.Provider.Sign(ctx, s.KeyID, SchemeBIP340, digest[:])
	if err != nil {
		return Signature{}, fmt.Errorf("HSM BIP-340 signing: %w", err)
	}
	result := Signature{Scheme: SchemeBIP340, KeyID: s.KeyID, Bytes: append([]byte(nil), raw...)}
	if err := s.Verifier.VerifySchnorr(digest, result); err != nil {
		return Signature{}, fmt.Errorf("HSM returned an invalid BIP-340 signature: %w", err)
	}
	return result, nil
}
