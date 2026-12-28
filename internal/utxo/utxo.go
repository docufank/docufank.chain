package utxo

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/docufank/docufank.chain/internal/wallet"
)

// Transaction adalah transaksi UTXO.
type Transaction struct {
	Version    uint32     `json:"version"`
	Coinbase   bool       `json:"coinbase,omitempty"`
	ExtraNonce uint64     `json:"extra_nonce,omitempty"`
	Inputs     []TxInput  `json:"inputs,omitempty"`
	Outputs    []TxOutput `json:"outputs"`
}

// UTXOSet menyimpan seluruh output yang belum dibelanjakan.
type UTXOSet struct {
	mu      sync.RWMutex
	entries map[OutPoint]TxOutput
}

// NewUTXOSet membuat UTXO set kosong.
func NewUTXOSet() *UTXOSet {
	return &UTXOSet{
		entries: make(map[OutPoint]TxOutput),
	}
}

// ID menghitung transaction ID menggunakan SHA-256.
func (t Transaction) ID() (string, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return "", err
	}

	return hashHex(data), nil
}

// SignatureHash menghasilkan pesan yang ditandatangani oleh input.
//
// Signature mengikat:
// - versi transaksi
// - indeks input yang ditandatangani
// - seluruh previous outpoint
// - public key input yang sedang ditandatangani
// - seluruh output transaksi
//
// Public key input lain tidak dimasukkan agar proses signing
// beberapa input tidak membatalkan signature sebelumnya.
func (t Transaction) SignatureHash(inputIndex int) (string, error) {
	if inputIndex < 0 || inputIndex >= len(t.Inputs) {
		return "", fmt.Errorf("input index out of range")
	}

	type signingData struct {
		Version           uint32     `json:"version"`
		InputIndex        int        `json:"input_index"`
		PreviousOutPoints []OutPoint `json:"previous_outpoints"`
		PublicKey         string     `json:"public_key"`
		Outputs           []TxOutput `json:"outputs"`
	}

	data := signingData{
		Version:    t.Version,
		InputIndex: inputIndex,
		PublicKey:  t.Inputs[inputIndex].PublicKey,
		Outputs:    t.Outputs,
	}

	for _, input := range t.Inputs {
		data.PreviousOutPoints = append(
			data.PreviousOutPoints,
			input.PreviousOutPoint,
		)
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		return "", err
	}

	return hashHex(encoded), nil
}

// Add menambahkan satu UTXO.
func (s *UTXOSet) Add(outpoint OutPoint, output TxOutput) error {
	if s == nil {
		return fmt.Errorf("UTXO set is nil")
	}

	if err := outpoint.Validate(); err != nil {
		return err
	}

	if err := output.Validate(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.entries == nil {
		s.entries = make(map[OutPoint]TxOutput)
	}

	if _, exists := s.entries[outpoint]; exists {
		return fmt.Errorf("UTXO already exists")
	}

	s.entries[outpoint] = output
	return nil
}

// Get mengambil UTXO berdasarkan outpoint.
func (s *UTXOSet) Get(outpoint OutPoint) (TxOutput, bool) {
	if s == nil {
		return TxOutput{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	output, ok := s.entries[outpoint]
	return output, ok
}

// Len mengembalikan jumlah UTXO.
func (s *UTXOSet) Len() int {
	if s == nil {
		return 0
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return len(s.entries)
}

// Snapshot menghasilkan salinan UTXO set.
func (s *UTXOSet) Snapshot() map[OutPoint]TxOutput {
	result := make(map[OutPoint]TxOutput)

	if s == nil {
		return result
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	for outpoint, output := range s.entries {
		result[outpoint] = output
	}

	return result
}

// Spend menghapus satu UTXO.
// Penghapusan ini bersifat langsung; validasi transaksi dilakukan
// melalui ApplyTransaction.
func (s *UTXOSet) Spend(outpoint OutPoint) error {
	if s == nil {
		return fmt.Errorf("UTXO set is nil")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.entries[outpoint]; !exists {
		return fmt.Errorf("UTXO not found or already spent")
	}

	delete(s.entries, outpoint)
	return nil
}

// ApplyTransaction memvalidasi dan menerapkan transaksi secara atomik.
// Nilai yang dikembalikan adalah transaction fee.
func (s *UTXOSet) ApplyTransaction(t Transaction) (int64, error) {
	if s == nil {
		return 0, fmt.Errorf("UTXO set is nil")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	next := make(map[OutPoint]TxOutput, len(s.entries))

	for outpoint, output := range s.entries {
		next[outpoint] = output
	}

	fee, err := validateAndApply(next, t)
	if err != nil {
		return 0, err
	}

	s.entries = next
	return fee, nil
}

// ApplyCoinbase menerapkan coinbase dengan batas reward dari pemanggil.
// maxReward harus dihitung oleh konsensus: subsidy + transaction fees.
func (s *UTXOSet) ApplyCoinbase(t Transaction, maxReward int64) error {
	if s == nil {
		return fmt.Errorf("UTXO set is nil")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	next := make(map[OutPoint]TxOutput, len(s.entries))

	for outpoint, output := range s.entries {
		next[outpoint] = output
	}

	if err := validateCoinbase(next, t, maxReward); err != nil {
		return err
	}

	txid, err := t.ID()
	if err != nil {
		return err
	}

	for index, output := range t.Outputs {
		outpoint := OutPoint{
			TxID:  txid,
			Index: uint32(index),
		}

		if _, exists := next[outpoint]; exists {
			return fmt.Errorf("coinbase UTXO already exists")
		}

		next[outpoint] = output
	}

	s.entries = next
	return nil
}

// Pastikan alamat output konsisten dengan public key.
func publicKeyMatchesAddress(publicKey, address string) bool {
	return wallet.IsValidAddress(address) &&
		wallet.AddressFromPublic(publicKey) == address
}
