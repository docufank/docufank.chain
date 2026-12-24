package tx

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
)

func TestSignAndVerify(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	tx := Transaction{From: kp.Public, To: "bob", Amount: 10, Nonce: 0}
	if err := tx.Sign(kp.Private); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !tx.Verify() {
		t.Fatal("verify should succeed")
	}
}

func TestVerifyFailsForTamperedAmount(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	tx := Transaction{From: kp.Public, To: "bob", Amount: 10, Nonce: 0}
	tx.Sign(kp.Private)
	tx.Amount = 20
	if tx.Verify() {
		t.Fatal("verify should fail after tampering amount")
	}
}

func TestVerifyFailsForInvalidFields(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	tx := Transaction{From: kp.Public, To: "bob", Amount: 0, Nonce: 0}
	tx.Sign(kp.Private)
	if tx.Verify() {
		t.Fatal("verify should fail for amount 0")
	}
}
