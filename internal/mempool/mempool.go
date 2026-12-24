package mempool

import (
	"fmt"
	"sort"

	// "github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/state"
	"github.com/docufank/docufank.chain/internal/tx"
)

type Mempool struct {
	Txs []tx.Transaction `json:"txs"`
}

func New() *Mempool {
	return &Mempool{}
}

// Add memvalidasi transaksi terhadap state + transaksi pending, lalu menyimpannya.
func (m *Mempool) Add(t tx.Transaction, st *state.State) error {
	if !t.Verify() {
		return fmt.Errorf("invalid signature")
	}
	if m.has(t) {
		return fmt.Errorf("tx already in mempool")
	}
	// hitung nonce dan saldo yang tersedia setelah tx pending
	pendingNonce := st.Nonce(t.From)
	pendingSpend := int64(0)
	for _, p := range m.Txs {
		if p.From == t.From {
			pendingNonce++
			pendingSpend += p.Amount
		}
	}
	if t.Nonce != pendingNonce {
		return fmt.Errorf("nonce mismatch: want %d, got %d", pendingNonce, t.Nonce)
	}
	if st.Balance(t.From)-pendingSpend < t.Amount {
		return fmt.Errorf("insufficient balance")
	}
	m.Txs = append(m.Txs, t)
	return nil
}

func (m *Mempool) has(t tx.Transaction) bool {
	for _, p := range m.Txs {
		if p.Hash() == t.Hash() {
			return true
		}
	}
	return false
}

// Drain mengembalikan semua tx dan mengosongkan mempool.
func (m *Mempool) Drain() []tx.Transaction {
	out := m.Txs
	m.Txs = nil
	return out
}

// Sorted mengembalikan tx terurut berdasarkan nonce per pengirim.
func (m *Mempool) Sorted() []tx.Transaction {
	out := make([]tx.Transaction, len(m.Txs))
	copy(out, m.Txs)
	sort.Slice(out, func(i, j int) bool {
		if out[i].From == out[j].From {
			return out[i].Nonce < out[j].Nonce
		}
		return out[i].From < out[j].From
	})
	return out
}
