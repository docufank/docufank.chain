package utxoblock

import (
	"fmt"
	"math"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/wallet"
)

const (
	// Identitas protokol Genesis V2 docufank.
	GenesisWalletAddress = "df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f"

	// Timestamp genesis tetap agar hash deterministik.
	GenesisTimestamp int64 = 1798070400

	GenesisDifficulty uint8 = 0

	// Previous hash untuk blok genesis.
	GenesisPreviousHash = "0000000000000000000000000000000000000000000000000000000000000000"

	// Hash dan Merkle Root resmi Genesis V2.
	GenesisHashV2 = "55de6c23abc511ecb4f7fe2ab5a871dab9827e14ead6ce5e72be5ccc4d062e85"

	GenesisMerkleRootV2 = "ba5cb5da7257853e1dffccbcdb21da7dd2ac8b6bfd468b9a3e6e4ac554a4baad"
)

// GenesisBlockV2 membuat blok genesis berdasarkan aturan protokol.
func GenesisBlockV2() (*BlockV2, error) {
	if !wallet.IsValidAddress(GenesisWalletAddress) {
		return nil, fmt.Errorf("invalid genesis wallet address")
	}

	if monetary.GenesisAllocation <= 0 {
		return nil, fmt.Errorf("invalid genesis allocation")
	}

	coinbase := utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Inputs:   []utxo.TxInput{},
		Outputs: []utxo.TxOutput{
			{
				Value:   monetary.GenesisAllocation,
				Address: GenesisWalletAddress,
			},
		},
	}

	block, err := NewBlockV2(
		0,
		GenesisPreviousHash,
		[]utxo.Transaction{coinbase},
		GenesisDifficulty,
	)
	if err != nil {
		return nil, fmt.Errorf("create genesis block: %w", err)
	}

	block.Timestamp = GenesisTimestamp

	block.MerkleRoot, err = block.CalculateMerkleRoot()
	if err != nil {
		return nil, fmt.Errorf("calculate genesis merkle root: %w", err)
	}

	// Pastikan Merkle Root sesuai identitas protokol.
	if block.MerkleRoot != GenesisMerkleRootV2 {
		return nil, fmt.Errorf(
			"genesis merkle root mismatch: expected %s, got %s",
			GenesisMerkleRootV2,
			block.MerkleRoot,
		)
	}

	block.Hash = block.CalculateHash()
	if block.Hash == "" {
		return nil, fmt.Errorf("calculate genesis block hash failed")
	}

	// Pastikan hash sesuai identitas protokol.
	if block.Hash != GenesisHashV2 {
		return nil, fmt.Errorf(
			"genesis hash mismatch: expected %s, got %s",
			GenesisHashV2,
			block.Hash,
		)
	}

	return block, nil
}

// ValidateGenesisBlockV2 memastikan blok sesuai genesis resmi docufank.
func ValidateGenesisBlockV2(block *BlockV2) error {
	if block == nil {
		return fmt.Errorf("genesis block is nil")
	}

	if len(block.Transactions) != 1 {
		return fmt.Errorf("genesis must contain exactly one transaction")
	}

	if block.Version != BlockV2Version {
		return fmt.Errorf("invalid genesis version")
	}

	if block.Height != 0 {
		return fmt.Errorf("invalid genesis height")
	}

	if block.Timestamp != GenesisTimestamp {
		return fmt.Errorf("invalid genesis timestamp")
	}

	if block.PreviousHash != GenesisPreviousHash {
		return fmt.Errorf("invalid genesis previous hash")
	}

	if block.MerkleRoot != GenesisMerkleRootV2 {
		return fmt.Errorf("invalid genesis merkle root")
	}

	if block.Nonce != 0 {
		return fmt.Errorf("invalid genesis nonce")
	}

	if block.Difficulty != GenesisDifficulty {
		return fmt.Errorf("invalid genesis difficulty")
	}

	if block.Hash != GenesisHashV2 {
		return fmt.Errorf("invalid genesis hash")
	}

	// Verifikasi ulang transaksi genesis.
	txid, err := block.Transactions[0].ID()
	if err != nil {
		return fmt.Errorf("calculate genesis transaction ID: %w", err)
	}

	expected, err := GenesisBlockV2()
	if err != nil {
		return err
	}

	expectedTxID, err := expected.Transactions[0].ID()
	if err != nil {
		return fmt.Errorf("calculate expected genesis transaction ID: %w", err)
	}

	if txid != expectedTxID {
		return fmt.Errorf("genesis transaction mismatch")
	}

	return block.ValidateProofOfWork()
}

// NewGenesisStateV2 membuat UTXO awal dan state suplai genesis.
//
// Fungsi ini membuat UTXO set baru.
// Jangan gunakan untuk menginisialisasi ulang chain yang sudah berjalan.
func NewGenesisStateV2() (*BlockV2, *ConsensusState, error) {
	block, err := GenesisBlockV2()
	if err != nil {
		return nil, nil, err
	}

	if err := ValidateGenesisBlockV2(block); err != nil {
		return nil, nil, err
	}

	coinbase := block.Transactions[0]

	var total int64

	for _, output := range coinbase.Outputs {
		if err := output.Validate(); err != nil {
			return nil, nil, err
		}

		if output.Value > math.MaxInt64-total {
			return nil, nil, fmt.Errorf("genesis allocation overflow")
		}

		total += output.Value
	}

	if total != monetary.GenesisAllocation {
		return nil, nil, fmt.Errorf(
			"genesis allocation mismatch: expected %d, got %d",
			monetary.GenesisAllocation,
			total,
		)
	}

	txid, err := coinbase.ID()
	if err != nil {
		return nil, nil, fmt.Errorf(
			"calculate genesis transaction ID: %w",
			err,
		)
	}

	set := utxo.NewUTXOSet()

	for index, output := range coinbase.Outputs {
		if uint64(index) > math.MaxUint32 {
			return nil, nil, fmt.Errorf("too many genesis outputs")
		}

		outpoint := utxo.OutPoint{
			TxID:  txid,
			Index: uint32(index),
		}

		if err := set.Add(outpoint, output); err != nil {
			return nil, nil, fmt.Errorf(
				"insert genesis UTXO: %w",
				err,
			)
		}
	}

	state, err := NewConsensusState(set, 0)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"create genesis consensus state: %w",
			err,
		)
	}

	return block, state, nil
}
