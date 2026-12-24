package tx

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
)

func TestSignAndVerify(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	tr := Transaction{From: "df1abc", FromPublic: kp.Public, To: "df1def", Amount: 10, Nonce: 0}
	if err := tr.Sign(kp.Private); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !tr.Verify() {
		t.Fatal("verify should succeed")
	}
}

func TestVerifyFailsForTamperedAmount(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	tr := Transaction{From: "df1abc", FromPublic: kp.Public, To: "df1def", Amount: 10, Nonce: 0}
	tr.Sign(kp.Private)
	tr.Amount = 20
	if tr.Verify() {
		t.Fatal("verify should fail after tampering amount")
	}
}

func TestVerifyFailsForInvalidFields(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	tr := Transaction{From: "df1abc", FromPublic: kp.Public, To: "df1def", Amount: 0, Nonce: 0}
	tr.Sign(kp.Private)
	if tr.Verify() {
		t.Fatal("verify should fail for amount 0")
	}
}
