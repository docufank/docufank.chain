package mempool

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/tx"
)

func fundedState(addr string, balance int64) *state.State {
	s := state.New()
	s.Accounts[addr] = state.Account{Balance: balance, Nonce: 0}
	return s
}

func signedTx(t *testing.T, kp crypto.KeyPair, to string, amount, nonce int64) tx.Transaction {
	t.Helper()
	tr := tx.Transaction{From: kp.Public, To: to, Amount: amount, Nonce: nonce}
	if err := tr.Sign(kp.Private); err != nil {
		t.Fatalf("sign: %v", err)
	}
	return tr
}

func TestAddValidTx(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	st := fundedState(kp.Public, 100)
	m := New()
	if err := m.Add(signedTx(t, kp, "bob", 10, 0), st); err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(m.Txs) != 1 {
		t.Fatalf("expected 1 tx, got %d", len(m.Txs))
	}
}

func TestAddRejectsInvalidSignature(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	st := fundedState(kp.Public, 100)
	m := New()
	tr := tx.Transaction{From: kp.Public, To: "bob", Amount: 10, Nonce: 0}
	tr.Signature = "bad"
	if err := m.Add(tr, st); err == nil {
		t.Fatal("expected invalid signature error")
	}
}

func TestAddRejectsInsufficientBalance(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	st := fundedState(kp.Public, 5)
	m := New()
	if err := m.Add(signedTx(t, kp, "bob", 10, 0), st); err == nil {
		t.Fatal("expected insufficient balance error")
	}
}

func TestAddRejectsNonceGap(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	st := fundedState(kp.Public, 100)
	m := New()
	if err := m.Add(signedTx(t, kp, "bob", 10, 1), st); err == nil {
		t.Fatal("expected nonce mismatch error")
	}
}

func TestAddAccountsPendingSpend(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	st := fundedState(kp.Public, 15)
	m := New()
	if err := m.Add(signedTx(t, kp, "bob", 10, 0), st); err != nil {
		t.Fatalf("first add: %v", err)
	}
	// sisa 5, tidak cukup untuk 10
	if err := m.Add(signedTx(t, kp, "bob", 10, 1), st); err == nil {
		t.Fatal("expected insufficient balance error for second tx")
	}
}

func TestAddAccountsPendingNonce(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	st := fundedState(kp.Public, 100)
	m := New()
	if err := m.Add(signedTx(t, kp, "bob", 10, 0), st); err != nil {
		t.Fatalf("first add: %v", err)
	}
	// nonce berikutnya harus 1, bukan 0
	if err := m.Add(signedTx(t, kp, "bob", 10, 0), st); err == nil {
		t.Fatal("expected duplicate nonce error")
	}
	if err := m.Add(signedTx(t, kp, "bob", 10, 1), st); err != nil {
		t.Fatalf("second add: %v", err)
	}
}
