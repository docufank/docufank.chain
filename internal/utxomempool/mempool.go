package utxomempool

import (
	"fmt"
	"sync"

	"github.com/docufank/docufank.chain/internal/utxo"
)

type Mempool struct {
	mu  sync.RWMutex
	txs []utxo.Transaction
}

func New() *Mempool {
	return &Mempool{txs: make([]utxo.Transaction, 0)}
}

func cloneTransaction(source utxo.Transaction) utxo.Transaction {
	result := source

	if source.Inputs != nil {
		result.Inputs = append([]utxo.TxInput(nil), source.Inputs...)
	}

	if source.Outputs != nil {
		result.Outputs = append([]utxo.TxOutput(nil), source.Outputs...)
	}

	return result
}

func cloneTransactions(source []utxo.Transaction) []utxo.Transaction {
	result := make([]utxo.Transaction, len(source))
	for i := range source {
		result[i] = cloneTransaction(source[i])
	}
	return result
}

func cloneSet(source *utxo.UTXOSet) (*utxo.UTXOSet, error) {
	if source == nil {
		return nil, fmt.Errorf("UTXO set is nil")
	}

	result := utxo.NewUTXOSet()
	for outpoint, output := range source.Snapshot() {
		if err := result.Add(outpoint, output); err != nil {
			return nil, fmt.Errorf("copy UTXO: %w", err)
		}
	}
	return result, nil
}

func (m *Mempool) validatePending(base *utxo.UTXOSet) (*utxo.UTXOSet, error) {
	candidate, err := cloneSet(base)
	if err != nil {
		return nil, err
	}

	for index, transaction := range m.txs {
		if transaction.Coinbase {
			return nil, fmt.Errorf("pending transaction %d cannot be coinbase", index)
		}
		if _, err := candidate.ApplyTransaction(transaction); err != nil {
			return nil, fmt.Errorf("invalid pending transaction %d: %w", index, err)
		}
	}
	return candidate, nil
}

func (m *Mempool) Add(transaction utxo.Transaction, base *utxo.UTXOSet) error {
	if m == nil {
		return fmt.Errorf("mempool is nil")
	}
	if base == nil {
		return fmt.Errorf("UTXO set is nil")
	}
	if transaction.Coinbase {
		return fmt.Errorf("coinbase transaction cannot enter mempool")
	}

	// Ambil snapshot transaksi pemanggil sebelum menyimpannya.
	candidateTx := cloneTransaction(transaction)

	m.mu.Lock()
	defer m.mu.Unlock()

	txID, err := candidateTx.ID()
	if err != nil {
		return fmt.Errorf("calculate transaction ID: %w", err)
	}

	for _, existing := range m.txs {
		existingID, err := existing.ID()
		if err != nil {
			return fmt.Errorf("calculate pending transaction ID: %w", err)
		}
		if existingID == txID {
			return fmt.Errorf("transaction already in mempool")
		}
	}

	candidate, err := m.validatePending(base)
	if err != nil {
		return fmt.Errorf("pending mempool state is invalid: %w", err)
	}

	if _, err := candidate.ApplyTransaction(candidateTx); err != nil {
		return fmt.Errorf("transaction rejected: %w", err)
	}

	m.txs = append(m.txs, candidateTx)
	return nil
}

func (m *Mempool) Has(txID string) bool {
	if m == nil || txID == "" {
		return false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, transaction := range m.txs {
		id, err := transaction.ID()
		if err == nil && id == txID {
			return true
		}
	}
	return false
}

func (m *Mempool) Len() int {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.txs)
}

func (m *Mempool) Snapshot() []utxo.Transaction {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneTransactions(m.txs)
}

func (m *Mempool) Sorted() []utxo.Transaction {
	return m.Snapshot()
}

func (m *Mempool) Drain() []utxo.Transaction {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	result := cloneTransactions(m.txs)
	m.txs = make([]utxo.Transaction, 0)
	return result
}

func (m *Mempool) Remove(txID string) int {
	if m == nil || txID == "" {
		return 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	removeIDs := map[string]bool{txID: true}

	changed := true
	for changed {
		changed = false
		for _, transaction := range m.txs {
			id, err := transaction.ID()
			if err != nil || removeIDs[id] {
				continue
			}
			for _, input := range transaction.Inputs {
				if removeIDs[input.PreviousOutPoint.TxID] {
					removeIDs[id] = true
					changed = true
					break
				}
			}
		}
	}

	remaining := make([]utxo.Transaction, 0, len(m.txs))
	removed := 0

	for _, transaction := range m.txs {
		id, err := transaction.ID()
		if err == nil && removeIDs[id] {
			removed++
			continue
		}
		remaining = append(remaining, transaction)
	}

	m.txs = remaining
	return removed
}
