package state

import (
	"math"
	"testing"

	"github.com/docufank/docufank.chain/internal/block"
	"github.com/docufank/docufank.chain/internal/tx"
)

func TestApplyTx(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100}

	if err := s.ApplyTx("alice", "bob", 30, 0); err != nil {
		t.Fatalf("ApplyTx failed: %v", err)
	}

	if s.Balance("alice") != 70 {
		t.Fatalf("alice balance: got %d, want 70", s.Balance("alice"))
	}

	if s.Balance("bob") != 30 {
		t.Fatalf("bob balance: got %d, want 30", s.Balance("bob"))
	}

	if s.Nonce("alice") != 1 {
		t.Fatalf("alice nonce: got %d, want 1", s.Nonce("alice"))
	}
}

func TestApplyTxRejectsInvalidTransactions(t *testing.T) {
	tests := []struct {
		name   string
		from   string
		to     string
		amount int64
		nonce  int64
	}{
		{"empty sender", "", "bob", 10, 0},
		{"empty recipient", "alice", "", 10, 0},
		{"zero amount", "alice", "bob", 0, 0},
		{"negative amount", "alice", "bob", -10, 0},
		{"negative nonce", "alice", "bob", 10, -1},
		{"incorrect nonce", "alice", "bob", 10, 5},
		{"insufficient balance", "alice", "bob", 200, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := New()
			s.Accounts["alice"] = Account{Balance: 100}

			err := s.ApplyTx(tt.from, tt.to, tt.amount, tt.nonce)
			if err == nil {
				t.Fatal("expected transaction error")
			}
		})
	}
}

func TestApplyTxSelfTransfer(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100}

	if err := s.ApplyTx("alice", "alice", 50, 0); err != nil {
		t.Fatal(err)
	}

	if s.Balance("alice") != 100 {
		t.Fatal("self-transfer changed balance")
	}

	if s.Nonce("alice") != 1 {
		t.Fatal("self-transfer did not increment nonce")
	}
}

func TestApplyTxBalanceOverflow(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100}
	s.Accounts["bob"] = Account{Balance: math.MaxInt64}

	if err := s.ApplyTx("alice", "bob", 1, 0); err == nil {
		t.Fatal("expected balance overflow error")
	}

	if s.Balance("alice") != 100 {
		t.Fatal("sender balance changed after failed transaction")
	}
}

func TestApplyTxNonceOverflow(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{
		Balance: 100,
		Nonce:   math.MaxInt64,
	}

	if err := s.ApplyTx("alice", "bob", 10, math.MaxInt64); err == nil {
		t.Fatal("expected nonce overflow error")
	}
}

func TestApplyBlockAtomic(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100}

	b := block.Block{
		Transactions: []tx.Transaction{
			{From: "alice", To: "bob", Amount: 30, Nonce: 0},
			{From: "alice", To: "charlie", Amount: 200, Nonce: 1},
		},
	}

	if err := s.ApplyBlock(b); err == nil {
		t.Fatal("expected block application error")
	}

	if s.Balance("alice") != 100 {
		t.Fatal("state changed despite failed block")
	}

	if s.Balance("bob") != 0 {
		t.Fatal("partial transaction was applied")
	}
}

func TestApplyGenesisChecked(t *testing.T) {
	s := New()

	alloc := map[string]int64{
		"alice": 100,
		"bob":   200,
	}

	if err := s.ApplyGenesisChecked(alloc); err != nil {
		t.Fatal(err)
	}

	if s.Balance("alice") != 100 || s.Balance("bob") != 200 {
		t.Fatal("genesis allocation mismatch")
	}
}

func TestApplyGenesisRejectsInvalidAllocation(t *testing.T) {
	tests := []struct {
		name  string
		alloc map[string]int64
	}{
		{"empty address", map[string]int64{"": 100}},
		{"negative allocation", map[string]int64{"alice": -100}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := New()

			if err := s.ApplyGenesisChecked(tt.alloc); err == nil {
				t.Fatal("expected genesis validation error")
			}
		})
	}
}

func TestApplyGenesisOverflow(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: math.MaxInt64}

	err := s.ApplyGenesisChecked(map[string]int64{
		"alice": 1,
	})

	if err == nil {
		t.Fatal("expected genesis overflow error")
	}
}

func TestClone(t *testing.T) {
	s := New()
	s.Accounts["alice"] = Account{Balance: 100, Nonce: 2}

	cloned := s.Clone()
	cloned.Accounts["alice"] = Account{Balance: 500}

	if s.Balance("alice") != 100 {
		t.Fatal("clone modified original state")
	}
}
