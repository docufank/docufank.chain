package state

import (
	"fmt"
	"math"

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
	return &State{
		Accounts: make(map[string]Account),
	}
}

// ApplyBlock menerapkan seluruh transaksi secara atomik.
// Jika salah satu transaksi gagal, state asli tidak berubah.
func (s *State) ApplyBlock(b block.Block) error {
	if s == nil {
		return fmt.Errorf("state is nil")
	}

	next := s.Clone()

	for i, t := range b.Transactions {
		if err := next.ApplyTx(t.From, t.To, t.Amount, t.Nonce); err != nil {
			return fmt.Errorf("transaction %d: %w", i, err)
		}
	}

	s.Accounts = next.Accounts
	return nil
}

// ApplyTx menerapkan transaksi dengan validasi saldo, alamat,
// nonce, dan integer overflow.
func (s *State) ApplyTx(from, to string, amount, nonce int64) error {
	if s == nil {
		return fmt.Errorf("state is nil")
	}

	if s.Accounts == nil {
		return fmt.Errorf("state accounts are nil")
	}

	if from == "" || to == "" {
		return fmt.Errorf("sender and recipient addresses are required")
	}

	if amount <= 0 {
		return fmt.Errorf("amount must be greater than zero")
	}

	if nonce < 0 {
		return fmt.Errorf("nonce cannot be negative")
	}

	sender := s.Accounts[from]

	if sender.Nonce != nonce {
		return fmt.Errorf(
			"nonce mismatch for %s: want %d, got %d",
			from,
			sender.Nonce,
			nonce,
		)
	}

	if sender.Nonce == math.MaxInt64 {
		return fmt.Errorf("nonce overflow for %s", from)
	}

	if sender.Balance < amount {
		return fmt.Errorf(
			"insufficient balance for %s: have %d, need %d",
			from,
			sender.Balance,
			amount,
		)
	}

	// Self-transfer hanya menaikkan nonce.
	// Saldo tidak berubah.
	if from == to {
		sender.Nonce++
		s.Accounts[from] = sender
		return nil
	}

	receiver := s.Accounts[to]

	if receiver.Balance > math.MaxInt64-amount {
		return fmt.Errorf("balance overflow for %s", to)
	}

	// Semua validasi sudah selesai.
	// Mutasi dilakukan setelahnya agar tidak ada perubahan parsial.
	sender.Balance -= amount
	sender.Nonce++

	receiver.Balance += amount

	s.Accounts[from] = sender
	s.Accounts[to] = receiver

	return nil
}

// Balance mengembalikan saldo akun.
func (s *State) Balance(addr string) int64 {
	if s == nil || s.Accounts == nil {
		return 0
	}

	return s.Accounts[addr].Balance
}

// ApplyGenesis mempertahankan API lama.
// Untuk mendapatkan informasi error, gunakan ApplyGenesisChecked.
func (s *State) ApplyGenesis(alloc map[string]int64) {
	_ = s.ApplyGenesisChecked(alloc)
}

// ApplyGenesisChecked memvalidasi alokasi genesis sebelum menerapkannya.
func (s *State) ApplyGenesisChecked(alloc map[string]int64) error {
	if s == nil {
		return fmt.Errorf("state is nil")
	}

	if s.Accounts == nil {
		s.Accounts = make(map[string]Account)
	}

	// Validasi seluruh alokasi terlebih dahulu.
	for addr, amount := range alloc {
		if addr == "" {
			return fmt.Errorf("genesis address cannot be empty")
		}

		if amount < 0 {
			return fmt.Errorf("negative genesis allocation for %s", addr)
		}

		current := s.Accounts[addr]

		if current.Balance > math.MaxInt64-amount {
			return fmt.Errorf("genesis balance overflow for %s", addr)
		}
	}

	// Terapkan setelah semua validasi lolos.
	for addr, amount := range alloc {
		account := s.Accounts[addr]
		account.Balance += amount
		s.Accounts[addr] = account
	}

	return nil
}

// Nonce mengembalikan nonce akun.
func (s *State) Nonce(addr string) int64 {
	if s == nil || s.Accounts == nil {
		return 0
	}

	return s.Accounts[addr].Nonce
}

// Clone membuat salinan state.
func (s *State) Clone() *State {
	result := New()

	if s == nil || s.Accounts == nil {
		return result
	}

	for addr, account := range s.Accounts {
		result.Accounts[addr] = account
	}

	return result
}
