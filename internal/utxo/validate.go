package utxo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/docufank/docufank.chain/internal/crypto"
)

func hashHex(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// ValidateTransaction memvalidasi transaksi tanpa mengubah UTXO set.
// Mengembalikan fee jika valid.
func ValidateTransaction(s *UTXOSet, t Transaction) (int64, error) {
	if s == nil {
		return 0, fmt.Errorf("UTXO set is nil")
	}

	if t.Coinbase {
		return 0, fmt.Errorf("coinbase cannot be validated as regular transaction")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	next := make(map[OutPoint]TxOutput, len(s.entries))

	for outpoint, output := range s.entries {
		next[outpoint] = output
	}

	return validateAndApply(next, t)
}

func validateAndApply(
	entries map[OutPoint]TxOutput,
	t Transaction,
) (int64, error) {
	if t.Coinbase {
		return 0, fmt.Errorf("coinbase is not a regular transaction")
	}
	if t.ExtraNonce != 0 {
		return 0, fmt.Errorf("extra nonce is reserved for coinbase transactions")
	}

	if t.Version == 0 {
		return 0, fmt.Errorf("invalid transaction version")
	}

	if len(t.Inputs) == 0 {
		return 0, fmt.Errorf("transaction requires at least one input")
	}

	if len(t.Outputs) == 0 {
		return 0, fmt.Errorf("transaction requires at least one output")
	}

	var inputTotal int64

	seen := make(map[OutPoint]bool)

	for index, input := range t.Inputs {
		if err := input.PreviousOutPoint.Validate(); err != nil {
			return 0, fmt.Errorf("input %d: %w", index, err)
		}

		if seen[input.PreviousOutPoint] {
			return 0, fmt.Errorf("duplicate transaction input")
		}

		seen[input.PreviousOutPoint] = true

		previous, exists := entries[input.PreviousOutPoint]
		if !exists {
			return 0, fmt.Errorf(
				"input %d references missing or spent UTXO",
				index,
			)
		}

		if !publicKeyMatchesAddress(input.PublicKey, previous.Address) {
			return 0, fmt.Errorf(
				"input %d public key does not own referenced UTXO",
				index,
			)
		}

		message, err := t.SignatureHash(index)
		if err != nil {
			return 0, err
		}

		if !crypto.Verify(input.PublicKey, message, input.Signature) {
			return 0, fmt.Errorf("input %d signature verification failed", index)
		}

		if previous.Value > math.MaxInt64-inputTotal {
			return 0, fmt.Errorf("input value overflow")
		}

		inputTotal += previous.Value
	}

	var outputTotal int64

	for index, output := range t.Outputs {
		if err := output.Validate(); err != nil {
			return 0, fmt.Errorf("output %d: %w", index, err)
		}

		if output.Value > math.MaxInt64-outputTotal {
			return 0, fmt.Errorf("output value overflow")
		}

		outputTotal += output.Value
	}

	if outputTotal > inputTotal {
		return 0, fmt.Errorf("outputs exceed inputs")
	}

	fee := inputTotal - outputTotal

	txid, err := t.ID()
	if err != nil {
		return 0, err
	}

	// Cek seluruh output baru sebelum mengubah UTXO set.
	for index := range t.Outputs {
		if uint64(index) > math.MaxUint32 {
			return 0, fmt.Errorf("too many transaction outputs")
		}

		outpoint := OutPoint{
			TxID:  txid,
			Index: uint32(index),
		}

		if _, exists := entries[outpoint]; exists {
			return 0, fmt.Errorf("transaction output already exists")
		}
	}

	// Hapus input yang sudah dibelanjakan.
	for _, input := range t.Inputs {
		delete(entries, input.PreviousOutPoint)
	}

	// Masukkan output baru.
	for index, output := range t.Outputs {
		outpoint := OutPoint{
			TxID:  txid,
			Index: uint32(index),
		}

		entries[outpoint] = output
	}

	return fee, nil
}

func validateCoinbase(
	entries map[OutPoint]TxOutput,
	t Transaction,
	maxReward int64,
) error {
	if !t.Coinbase {
		return fmt.Errorf("transaction is not coinbase")
	}

	if len(t.Inputs) != 0 {
		return fmt.Errorf("coinbase cannot contain regular inputs")
	}

	if len(t.Outputs) == 0 {
		return fmt.Errorf("coinbase requires at least one output")
	}

	if maxReward <= 0 {
		return fmt.Errorf("maximum coinbase reward must be positive")
	}

	var total int64

	for index, output := range t.Outputs {
		if err := output.Validate(); err != nil {
			return fmt.Errorf("coinbase output %d: %w", index, err)
		}

		if output.Value > math.MaxInt64-total {
			return fmt.Errorf("coinbase amount overflow")
		}

		total += output.Value
	}

	if total > maxReward {
		return fmt.Errorf("coinbase exceeds allowed reward")
	}

	txid, err := t.ID()
	if err != nil {
		return err
	}

	for index := range t.Outputs {
		if uint64(index) > math.MaxUint32 {
			return fmt.Errorf("too many coinbase outputs")
		}

		outpoint := OutPoint{
			TxID:  txid,
			Index: uint32(index),
		}

		if _, exists := entries[outpoint]; exists {
			return fmt.Errorf("coinbase output already exists")
		}
	}

	return nil
}
