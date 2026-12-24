package mempool

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/tx"
)

func fundedState(addr string, balance int64) *state.State {
	s := state.New()
	s.Accounts[addr] = state.Account{
		Balance: balance,
		Nonce:   0,
	}
	return s
}

func signedTx(
	t *testing.T,
	kp crypto.KeyPair,
	addr, to string,
	amount, nonce int64,
) tx.Transaction {
	t.Helper()

	tr := tx.Transaction{
		From:       addr,
		FromPublic: kp.Public,
		To:         to,
		Amount:     amount,
		Nonce:      nonce,
	}

	if err := tr.Sign(kp.Private); err != nil {
		t.Fatalf("sign: %v", err)
	}

	return tr
}

func testAddresses(t *testing.T) (crypto.KeyPair, string, string) {
	t.Helper()

	sender, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	receiver, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	return sender,
		tx.AddressFromPublic(sender.Public),
		tx.AddressFromPublic(receiver.Public)
}

func TestAddValidTx(t *testing.T) {
	kp, addr, to := testAddresses(t)
	st := fundedState(addr, 100)
	m := New()

	tr := signedTx(t, kp, addr, to, 10, 0)

	if err := m.Add(tr, st); err != nil {
		t.Fatalf("add: %v", err)
	}

	if len(m.Txs) != 1 {
		t.Fatalf("expected 1 tx, got %d", len(m.Txs))
	}
}

func TestAddRejectsInvalidSignature(t *testing.T) {
	kp, addr, to := testAddresses(t)
	st := fundedState(addr, 100)
	m := New()

	tr := tx.Transaction{
		From:       addr,
		FromPublic: kp.Public,
		To:         to,
		Amount:     10,
		Nonce:      0,
		Signature:  "bad",
	}

	if err := m.Add(tr, st); err == nil {
		t.Fatal("expected invalid signature error")
	}
}

func TestAddRejectsInsufficientBalance(t *testing.T) {
	kp, addr, to := testAddresses(t)
	st := fundedState(addr, 5)
	m := New()

	tr := signedTx(t, kp, addr, to, 10, 0)

	if err := m.Add(tr, st); err == nil {
		t.Fatal("expected insufficient balance error")
	}
}

func TestAddRejectsNonceGap(t *testing.T) {
	kp, addr, to := testAddresses(t)
	st := fundedState(addr, 100)
	m := New()

	tr := signedTx(t, kp, addr, to, 10, 1)

	if err := m.Add(tr, st); err == nil {
		t.Fatal("expected nonce mismatch error")
	}
}

func TestAddAccountsPendingSpend(t *testing.T) {
	kp, addr, to := testAddresses(t)
	st := fundedState(addr, 15)
	m := New()

	first := signedTx(t, kp, addr, to, 10, 0)
	if err := m.Add(first, st); err != nil {
		t.Fatalf("first add: %v", err)
	}

	second := signedTx(t, kp, addr, to, 10, 1)
	if err := m.Add(second, st); err == nil {
		t.Fatal("expected insufficient balance error for second tx")
	}
}

func TestAddAccountsPendingNonce(t *testing.T) {
	kp, addr, to := testAddresses(t)
	st := fundedState(addr, 100)
	m := New()

	first := signedTx(t, kp, addr, to, 10, 0)
	if err := m.Add(first, st); err != nil {
		t.Fatalf("first add: %v", err)
	}

	duplicate := signedTx(t, kp, addr, to, 10, 0)
	if err := m.Add(duplicate, st); err == nil {
		t.Fatal("expected duplicate nonce error")
	}

	second := signedTx(t, kp, addr, to, 10, 1)
	if err := m.Add(second, st); err != nil {
		t.Fatalf("second add: %v", err)
	}
}
