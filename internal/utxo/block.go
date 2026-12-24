package utxo

import (
	"fmt"
	"math"
)

// ApplyBlock menerapkan seluruh transaksi dalam satu blok secara atomik.
// regular berisi transaksi reguler, sedangkan coinbase adalah transaksi
// coinbase blok tersebut.
//
// Jika salah satu transaksi gagal, UTXO set asli tidak berubah.
// Nilai yang dikembalikan adalah total transaction fee.
func (s *UTXOSet) ApplyBlock(
	regular []Transaction,
	coinbase Transaction,
	maxReward int64,
) (int64, error) {
	if s == nil {
		return 0, fmt.Errorf("UTXO set is nil")
	}

	if !coinbase.Coinbase {
		return 0, fmt.Errorf("block coinbase transaction is missing")
	}

	if coinbase.Version == 0 {
		return 0, fmt.Errorf("invalid coinbase transaction version")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Kerjakan seluruh perubahan pada salinan.
	next := make(map[OutPoint]TxOutput, len(s.entries))

	for outpoint, output := range s.entries {
		next[outpoint] = output
	}

	var totalFees int64

	// Transaksi reguler diproses sesuai urutan di dalam blok.
	for index, transaction := range regular {
		if transaction.Coinbase {
			return 0, fmt.Errorf(
				"unexpected coinbase at regular transaction index %d",
				index,
			)
		}

		fee, err := validateAndApply(next, transaction)
		if err != nil {
			return 0, fmt.Errorf(
				"transaction %d is invalid: %w",
				index,
				err,
			)
		}

		if fee > math.MaxInt64-totalFees {
			return 0, fmt.Errorf("total transaction fee overflow")
		}

		totalFees += fee
	}

	if maxReward < 0 {
		return 0, fmt.Errorf("invalid maximum coinbase reward")
	}
	if err := validateCoinbase(
		next,
		coinbase,
		maxReward,
	); err != nil {
		return 0, fmt.Errorf("invalid coinbase: %w", err)
	}

	coinbaseID, err := coinbase.ID()
	if err != nil {
		return 0, fmt.Errorf("calculate coinbase ID: %w", err)
	}

	for index, output := range coinbase.Outputs {
		if uint64(index) > math.MaxUint32 {
			return 0, fmt.Errorf("too many coinbase outputs")
		}

		outpoint := OutPoint{
			TxID:  coinbaseID,
			Index: uint32(index),
		}

		if _, exists := next[outpoint]; exists {
			return 0, fmt.Errorf("coinbase output already exists")
		}

		next[outpoint] = output
	}

	// Commit hanya setelah semua pemeriksaan berhasil.
	s.entries = next

	return totalFees, nil
}
