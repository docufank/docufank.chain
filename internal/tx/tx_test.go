package tx

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
)

func newTestTransaction(t *testing.T) (Transaction, crypto.KeyPair) {
	t.Helper()

	sender, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	receiver, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	return Transaction{
		From:       AddressFromPublic(sender.Public),
		FromPublic: sender.Public,
		To:         AddressFromPublic(receiver.Public),
		Amount:     10,
		Nonce:      0,
	}, sender
}

func TestSignAndVerify(t *testing.T) {
	tr, sender := newTestTransaction(t)

	if err := tr.Sign(sender.Private); err != nil {
		t.Fatalf("sign: %v", err)
	}

	if !tr.Verify() {
		t.Fatal("verify should succeed")
	}
}

func TestVerifyFailsForTamperedAmount(t *testing.T) {
	tr, sender := newTestTransaction(t)

	if err := tr.Sign(sender.Private); err != nil {
		t.Fatal(err)
	}

	tr.Amount = 20

	if tr.Verify() {
		t.Fatal("verify should fail after tampering amount")
	}
}

func TestVerifyFailsForWrongSenderAddress(t *testing.T) {
	tr, sender := newTestTransaction(t)

	if err := tr.Sign(sender.Private); err != nil {
		t.Fatal(err)
	}

	other, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	tr.From = AddressFromPublic(other.Public)

	if tr.Verify() {
		t.Fatal("verify should reject mismatched sender address")
	}
}

func TestSignRejectsWrongPrivateKey(t *testing.T) {
	tr, _ := newTestTransaction(t)

	other, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	if err := tr.Sign(other.Private); err == nil {
		t.Fatal("expected private key mismatch error")
	}
}

func TestVerifyFailsForInvalidFields(t *testing.T) {
	tr, sender := newTestTransaction(t)

	tr.Amount = 0

	if err := tr.Sign(sender.Private); err == nil {
		t.Fatal("sign should reject zero amount")
	}

	if tr.Verify() {
		t.Fatal("verify should reject zero amount")
	}
}
