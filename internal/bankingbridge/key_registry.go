package bankingbridge

import (
	"bytes"
	"errors"
	"sync"

	"github.com/btcsuite/btcd/btcec/v2/schnorr"
)

const (
	SchemeBIP340 = "BIP340/secp256k1"
	SchemeBLSPOP = "BLS12-381/G2-POP-SHA256"
)

type KeyRecord struct {
	ID                        string
	Scheme                    string
	PublicKey                 []byte
	ProofOfPossessionVerified bool
}

type KeyRegistry struct {
	mu   sync.RWMutex
	keys map[string]KeyRecord
}

func NewKeyRegistry() *KeyRegistry {
	return &KeyRegistry{keys: make(map[string]KeyRecord)}
}

func (r *KeyRegistry) RegisterSchnorr(keyID string, publicKey []byte) error {
	if r == nil || keyID == "" {
		return errors.New("key registry and key ID are required")
	}
	if _, err := schnorr.ParsePubKey(publicKey); err != nil {
		return errors.New("invalid BIP-340 x-only public key")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.keys[keyID]; ok {
		if existing.Scheme == SchemeBIP340 && bytes.Equal(existing.PublicKey, publicKey) {
			return nil
		}
		return errors.New("key ID is already registered with different key material")
	}
	r.keys[keyID] = KeyRecord{ID: keyID, Scheme: SchemeBIP340, PublicKey: append([]byte(nil), publicKey...)}
	return nil
}

func (r *KeyRegistry) lookup(keyID, scheme string) (KeyRecord, bool) {
	if r == nil {
		return KeyRecord{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	record, ok := r.keys[keyID]
	if !ok || record.Scheme != scheme {
		return KeyRecord{}, false
	}
	record.PublicKey = append([]byte(nil), record.PublicKey...)
	return record, true
}

func (r *KeyRegistry) revoke(keyID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.keys, keyID)
}
