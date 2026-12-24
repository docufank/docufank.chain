package state

import (
	"fmt"

	"github.com/docufank/docufank.chain/internal/block"
)

type Account struct {
	Balance int64 `json:"balance"`
	Nonce   int64 `json:"nonce"`
}

type State struct {
	Accounts map[string]Account `json:"accounts"`
}

func New() *State {
	return &State{Accounts: map[string]Account{}}
}

// ApplyBlock menerapkan semua transaksi dalam blok ke state.
func (s *State) ApplyBlock(b block.Block) error {
	for _, t := range b.Transactions {
		if err := s.ApplyTx(t.From, t.To, t.Amount, t.Nonce); err != nil {
			return err
		}
	}
	return nil
}

func (s *State) ApplyTx(from, to string, amount, nonce int64) error {
	sender := s.Accounts[from]
	if sender.Nonce != nonce {
		return fmt.Errorf("nonce mismatch for %s: want %d, got %d", from, sender.Nonce, nonce)
	}
	if sender.Balance < amount {
		return fmt.Errorf("insufficient balance for %s: have %d, need %d", from, sender.Balance, amount)
	}
	sender.Balance -= amount
	sender.Nonce++
	s.Accounts[from] = sender

	receiver := s.Accounts[to]
	receiver.Balance += amount
	s.Accounts[to] = receiver
	return nil
}

func (s *State) Balance(addr string) int64 {
	return s.Accounts[addr].Balance
}

func (s *State) ApplyGenesis(alloc map[string]int64) {
	for addr, amt := range alloc {
		acc := s.Accounts[addr]
		acc.Balance += amt
		s.Accounts[addr] = acc
	}
}

func (s *State) Nonce(addr string) int64 {
	return s.Accounts[addr].Nonce
}
