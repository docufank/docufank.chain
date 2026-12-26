package storage

import (
	"errors"
	"fmt"

	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

// DifficultyRuleV2 menentukan difficulty yang wajib digunakan
// untuk sebuah blok berdasarkan tinggi dan blok sebelumnya.
//
// Aturan ini harus berasal dari parameter konsensus jaringan,
// bukan dari nilai difficulty yang dipilih oleh penambang.
type DifficultyRuleV2 func(
	height uint64,
	previous utxoblock.BlockV2,
) (uint8, error)

// ReplayV2 membangun ulang consensus state dari Genesis V2.
//
// Fungsi ini:
//   - memvalidasi database;
//   - memulai ulang state dari Genesis V2;
//   - memvalidasi dan menerapkan seluruh blok berikutnya;
//   - memeriksa total penerbitan;
//   - membandingkan UTXO hasil replay dengan UTXO tersimpan.
//
// Fungsi tidak mengubah database yang diberikan.
func ReplayV2(
	db *DatabaseV2,
	difficultyRule DifficultyRuleV2,
) (*utxoblock.ConsensusState, error) {
	if db == nil {
		return nil, errors.New("V2 database is nil")
	}

	if err := db.Validate(); err != nil {
		return nil, fmt.Errorf(
			"V2 database structural validation failed: %w",
			err,
		)
	}

	if len(db.Blocks) == 0 {
		return nil, errors.New("V2 database has no blocks")
	}

	genesis, state, err := utxoblock.NewGenesisStateV2()
	if err != nil {
		return nil, fmt.Errorf("initialize replay genesis: %w", err)
	}

	if db.Blocks[0].Hash != genesis.Hash {
		return nil, errors.New("replay genesis hash mismatch")
	}

	// Genesis sudah divalidasi dan dimasukkan ke state oleh
	// NewGenesisStateV2. Replay dimulai dari blok setelah genesis.
	for index := 1; index < len(db.Blocks); index++ {
		current := &db.Blocks[index]
		previous := db.Blocks[index-1]

		if difficultyRule == nil {
			return nil, errors.New(
				"difficulty rule is required to replay non-genesis blocks",
			)
		}

		expectedDifficulty, err := difficultyRule(
			current.Height,
			previous,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"determine difficulty at height %d: %w",
				current.Height,
				err,
			)
		}

		if err := utxoblock.ValidateBlockV2(
			current,
			state,
			uint64(index),
			previous.Hash,
			expectedDifficulty,
		); err != nil {
			return nil, fmt.Errorf(
				"replay rejected block at height %d: %w",
				current.Height,
				err,
			)
		}
	}

	if state.TotalMiningIssued != db.TotalMiningIssued {
		return nil, fmt.Errorf(
			"mining issuance mismatch: replay=%d database=%d",
			state.TotalMiningIssued,
			db.TotalMiningIssued,
		)
	}

	if state.TotalIssued != db.TotalIssued {
		return nil, fmt.Errorf(
			"total issuance mismatch: replay=%d database=%d",
			state.TotalIssued,
			db.TotalIssued,
		)
	}

	if err := compareUTXOSnapshots(
		state.UTXO.Snapshot(),
		db.UTXOs,
	); err != nil {
		return nil, fmt.Errorf(
			"UTXO replay verification failed: %w",
			err,
		)
	}

	return state, nil
}

// compareUTXOSnapshots membandingkan UTXO hasil replay
// dengan UTXO yang disimpan dalam database.
func compareUTXOSnapshots(
	replayed map[utxo.OutPoint]utxo.TxOutput,
	stored []UTXOEntryV2,
) error {
	if len(replayed) != len(stored) {
		return fmt.Errorf(
			"UTXO count mismatch: replay=%d database=%d",
			len(replayed),
			len(stored),
		)
	}

	for index, entry := range stored {
		output, exists := replayed[entry.OutPoint]
		if !exists {
			return fmt.Errorf(
				"stored UTXO at index %d does not exist in replayed state",
				index,
			)
		}

		if output != entry.Output {
			return fmt.Errorf(
				"stored UTXO output mismatch at index %d",
				index,
			)
		}
	}

	return nil
}

// LoadV2Verified membuka database V2 dan memverifikasi seluruh
// riwayat blockchain dengan membangun ulang consensus state dari Genesis.
//
// Database dengan blok non-genesis wajib menggunakan difficulty rule.
func LoadV2Verified(
	path string,
	difficultyRule DifficultyRuleV2,
) (*DatabaseV2, *utxoblock.ConsensusState, error) {
	db, err := LoadV2(path)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"load V2 database: %w",
			err,
		)
	}

	state, err := ReplayV2(db, difficultyRule)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"verify V2 blockchain: %w",
			err,
		)
	}

	return db, state, nil
}

// ConsensusDifficultyRuleV2 menerapkan aturan konsensus V2:
// Genesis memiliki difficulty 0, sedangkan seluruh blok non-genesis
// wajib menggunakan difficulty 2.
func ConsensusDifficultyRuleV2(
	height uint64,
	_ utxoblock.BlockV2,
) (uint8, error) {
	if height == 0 {
		return 0, errors.New("difficulty rule is not applicable to genesis")
	}

	return 2, nil
}
