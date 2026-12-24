package utxomempool

import (
	"fmt"
	"sync"

	"github.com/docufank/docufank.chain/internal/utxo"
)

// Mempool menyimpan transaksi UTXO yang belum masuk block.
//
// Urutan transaksi dipertahankan agar transaksi yang menggunakan
// output dari transaksi pending sebelumnya dapat divalidasi.
type Mempool struct {
	mu  sync.RWMutex
	Txs []utxo.Transaction `json:"txs"`
}

// New membuat UTXO mempool baru.
func New() *Mempool {
	return &Mempool{
		Txs: make([]utxo.Transaction, 0),
	}
}

// cloneSet membuat salinan UTXO set.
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

// validatePending menerapkan seluruh transaksi pending
// ke salinan UTXO set.
//
// Fungsi ini dipanggil ketika mutex Mempool sudah terkunci.
func (m *Mempool) validatePending(
	base *utxo.UTXOSet,
) (*utxo.UTXOSet, error) {
	candidate, err := cloneSet(base)
	if err != nil {
		return nil, err
	}

	for index, transaction := range m.Txs {
		if transaction.Coinbase {
			return nil, fmt.Errorf(
				"pending transaction %d cannot be coinbase",
				index,
			)
		}

		if _, err := candidate.ApplyTransaction(transaction); err != nil {
			return nil, fmt.Errorf(
				"invalid pending transaction %d: %w",
				index,
				err,
			)
		}
	}

	return candidate, nil
}

// Add memvalidasi transaksi terhadap UTXO blockchain
// dan seluruh transaksi yang sudah berada di mempool.
func (m *Mempool) Add(
	transaction utxo.Transaction,
	base *utxo.UTXOSet,
) error {
	if m == nil {
		return fmt.Errorf("mempool is nil")
	}

	if base == nil {
		return fmt.Errorf("UTXO set is nil")
	}

	if transaction.Coinbase {
		return fmt.Errorf("coinbase transaction cannot enter mempool")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Periksa ID dan duplikasi transaksi.
	txID, err := transaction.ID()
	if err != nil {
		return fmt.Errorf("calculate transaction ID: %w", err)
	}

	for _, existing := range m.Txs {
		existingID, err := existing.ID()
		if err != nil {
			return fmt.Errorf("calculate pending transaction ID: %w", err)
		}

		if existingID == txID {
			return fmt.Errorf("transaction already in mempool")
		}
	}

	// Terapkan transaksi pending ke salinan UTXO set.
	candidate, err := m.validatePending(base)
	if err != nil {
		return fmt.Errorf("pending mempool state is invalid: %w", err)
	}

	// Validasi transaksi baru terhadap hasil transaksi pending.
	if _, err := candidate.ApplyTransaction(transaction); err != nil {
		return fmt.Errorf("transaction rejected: %w", err)
	}

	m.Txs = append(m.Txs, transaction)

	return nil
}

// Has memeriksa apakah transaksi sudah ada di mempool.
func (m *Mempool) Has(txID string) bool {
	if m == nil || txID == "" {
		return false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, transaction := range m.Txs {
		id, err := transaction.ID()
		if err == nil && id == txID {
			return true
		}
	}

	return false
}

// Len mengembalikan jumlah transaksi pending.
func (m *Mempool) Len() int {
	if m == nil {
		return 0
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.Txs)
}

// Snapshot menghasilkan salinan transaksi pending.
func (m *Mempool) Snapshot() []utxo.Transaction {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]utxo.Transaction, len(m.Txs))
	copy(result, m.Txs)

	return result
}

// Sorted mengembalikan transaksi dalam urutan penerimaan.
//
// Urutan ini dipertahankan karena transaksi berikutnya dapat
// menggunakan output transaksi pending sebelumnya.
func (m *Mempool) Sorted() []utxo.Transaction {
	return m.Snapshot()
}

// Drain mengambil seluruh transaksi dan mengosongkan mempool.
//
// Gunakan hanya setelah block berhasil disimpan dan diterima.
func (m *Mempool) Drain() []utxo.Transaction {
	if m == nil {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	result := make([]utxo.Transaction, len(m.Txs))
	copy(result, m.Txs)

	m.Txs = make([]utxo.Transaction, 0)

	return result
}

// Remove menghapus transaksi berdasarkan transaction ID.
//
// Transaksi turunan yang bergantung pada output transaksi ini
// juga dihapus agar mempool tidak menyimpan transaksi invalid.
func (m *Mempool) Remove(txID string) int {
	if m == nil || txID == "" {
		return 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	removeIDs := map[string]bool{
		txID: true,
	}

	// Temukan transaksi turunan secara berulang.
	changed := true

	for changed {
		changed = false

		for _, transaction := range m.Txs {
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

	remaining := make([]utxo.Transaction, 0, len(m.Txs))
	removed := 0

	for _, transaction := range m.Txs {
		id, err := transaction.ID()

		if err == nil && removeIDs[id] {
			removed++
			continue
		}

		remaining = append(remaining, transaction)
	}

	m.Txs = remaining

	return removed
}
