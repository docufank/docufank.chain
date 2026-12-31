//go:build cgo

package bankingbridge

import (
	"context"
	"encoding/hex"
	"testing"

	blst "github.com/supranational/blst/bindings/go"
)

func TestBIP340OfficialVector0(t *testing.T) {
	// Official vector 0 from bitcoin/bips bip-0340/test-vectors.csv.
	pub, _ := hex.DecodeString("F9308A019258C31049344F85F89D5229B531C845836F99B08601F113BCE036F9")
	msg, _ := hex.DecodeString("0000000000000000000000000000000000000000000000000000000000000000")
	sig, _ := hex.DecodeString("E907831F80848D1069A5371B402410364BDF1C5F8307B0084C55F1CE2DCA821525F66A4A85EA8B71E482A74F382D2CE5EBEEE8FDB2172F477DF4900D310536C0")
	var digest [32]byte
	copy(digest[:], msg)
	keys := NewKeyRegistry()
	if err := keys.RegisterSchnorr("bip340-vector-0", pub); err != nil {
		t.Fatal(err)
	}
	if err := (BIP340Verifier{Keys: keys}).VerifySchnorr(digest, Signature{
		Scheme: SchemeBIP340, KeyID: "bip340-vector-0", Bytes: sig,
	}); err != nil {
		t.Fatalf("official BIP-340 vector 0 failed: %v", err)
	}
	sig[0] ^= 1
	if err := (BIP340Verifier{Keys: keys}).VerifySchnorr(digest, Signature{
		Scheme: SchemeBIP340, KeyID: "bip340-vector-0", Bytes: sig,
	}); err == nil {
		t.Fatal("tampered BIP-340 signature was accepted")
	}
}

func makeBLSPOPKey(t *testing.T, seedByte byte, keyID string, registry *KeyRegistry) (*blst.SecretKey, []byte) {
	t.Helper()
	ikm := make([]byte, 32)
	for i := range ikm {
		ikm[i] = seedByte
	}
	sk := blst.KeyGen(ikm)
	if sk == nil {
		t.Fatal("BLS KeyGen failed")
	}
	pk := new(blst.P1Affine).From(sk).Compress()
	pop := new(blst.P2Affine).Sign(sk, pk, []byte(BLSPopDST)).Compress()
	if err := registry.RegisterBLS(keyID, pk, pop); err != nil {
		t.Fatalf("register BLS POP key: %v", err)
	}
	return sk, pk
}

func TestBLSPOPSignVerifyAndAggregate(t *testing.T) {
	registry := NewKeyRegistry()
	sk1, _ := makeBLSPOPKey(t, 0x11, "bank-validator-1", registry)
	sk2, _ := makeBLSPOPKey(t, 0x22, "bank-validator-2", registry)
	message := [32]byte{1, 2, 3, 4, 5}

	sig1 := new(blst.P2Affine).Sign(sk1, message[:], []byte(BLSSignatureDST)).Compress()
	sig2 := new(blst.P2Affine).Sign(sk2, message[:], []byte(BLSSignatureDST)).Compress()
	verifier := BLSVerifier{Keys: registry}
	if err := verifier.VerifyBLS(message, Signature{Scheme: SchemeBLSPOP, KeyID: "bank-validator-1", Bytes: sig1}); err != nil {
		t.Fatalf("BLS verification failed: %v", err)
	}
	aggregate, err := AggregateBLSSignatures([][]byte{sig1, sig2})
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.FastAggregateVerify(message, aggregate, []string{"bank-validator-1", "bank-validator-2"}); err != nil {
		t.Fatalf("BLS aggregate verification failed: %v", err)
	}
	message[0] ^= 0xff
	if err := verifier.FastAggregateVerify(message, aggregate, []string{"bank-validator-1", "bank-validator-2"}); err == nil {
		t.Fatal("BLS aggregate verified for a different message")
	}
}

type testHSM struct {
	signature []byte
	publicKey []byte
}

func (h testHSM) Sign(context.Context, string, string, []byte) ([]byte, error) {
	return append([]byte(nil), h.signature...), nil
}

func (h testHSM) PublicKey(context.Context, string, string) ([]byte, error) {
	return append([]byte(nil), h.publicKey...), nil
}

func TestHSMBIP340SignerVerifiesHSMOutput(t *testing.T) {
	pub, _ := hex.DecodeString("F9308A019258C31049344F85F89D5229B531C845836F99B08601F113BCE036F9")
	sig, _ := hex.DecodeString("E907831F80848D1069A5371B402410364BDF1C5F8307B0084C55F1CE2DCA821525F66A4A85EA8B71E482A74F382D2CE5EBEEE8FDB2172F477DF4900D310536C0")
	keys := NewKeyRegistry()
	if err := keys.RegisterSchnorr("hsm-key", pub); err != nil {
		t.Fatal(err)
	}
	signer := HSMBIP340Signer{Provider: testHSM{signature: sig}, KeyID: "hsm-key", Verifier: BIP340Verifier{Keys: keys}}
	var digest [32]byte
	if _, err := signer.SignSchnorr(context.Background(), digest); err != nil {
		t.Fatalf("valid HSM signature rejected: %v", err)
	}
}

type testApprovalVerifier struct{}

func (testApprovalVerifier) VerifyKeyOperation(context.Context, string, string, string, []InstitutionalApproval) error {
	return nil
}

func TestInstitutionalKeyManagerRequiresDualControlAndRevokesKey(t *testing.T) {
	pub, _ := hex.DecodeString("F9308A019258C31049344F85F89D5229B531C845836F99B08601F113BCE036F9")
	registry := NewKeyRegistry()
	manager, err := NewInstitutionalKeyManager(testHSM{publicKey: pub}, registry, testApprovalVerifier{})
	if err != nil {
		t.Fatal(err)
	}
	approvals := []InstitutionalApproval{
		{ActorID: "operator-a", ApprovalID: "approval-a", Signature: []byte{1}},
		{ActorID: "operator-b", ApprovalID: "approval-b", Signature: []byte{2}},
	}
	if _, err := manager.Activate(context.Background(), "bank-participant", "bank-key-v1", SchemeBIP340, approvals[:1]); err == nil {
		t.Fatal("single approval must not activate an institutional key")
	}
	metadata, err := manager.Activate(context.Background(), "bank-participant", "bank-key-v1", SchemeBIP340, approvals)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.State != KeyActive || metadata.ParticipantID != "bank-participant" {
		t.Fatalf("unexpected institutional key metadata: %+v", metadata)
	}
	if err := manager.Retire(context.Background(), "bank-key-v1", approvals); err != nil {
		t.Fatal(err)
	}
	if _, ok := registry.lookup("bank-key-v1", SchemeBIP340); ok {
		t.Fatal("retired key remains available to verifiers")
	}
	metadata, ok := manager.Get("bank-key-v1")
	if !ok || metadata.State != KeyRetired {
		t.Fatalf("retired key metadata was not persisted in manager: %+v", metadata)
	}
}
