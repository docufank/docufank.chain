package state

import "testing"

func TestApplyTx(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100, Nonce: 0}
	if err := s.ApplyTx("alice", "bob", 30, 0); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if s.Balance("alice") != 70 || s.Balance("bob") != 30 {
		t.Fatalf("unexpected balances: alice=%d bob=%d", s.Balance("alice"), s.Balance("bob"))
	}
	if s.Nonce("alice") != 1 {
		t.Fatalf("nonce should be 1, got %d", s.Nonce("alice"))
	}
}

func TestApplyTxFailsInsufficientBalance(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 10, Nonce: 0}
	if err := s.ApplyTx("alice", "bob", 30, 0); err == nil {
		t.Fatal("expected insufficient balance error")
	}
}

func TestApplyTxFailsNonceMismatch(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100, Nonce: 0}
	if err := s.ApplyTx("alice", "bob", 10, 1); err == nil {
		t.Fatal("expected nonce mismatch error")
	}
}
