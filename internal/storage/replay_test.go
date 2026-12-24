package storage

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func testDifficultyRule(
	height uint64,
	previous utxoblock.BlockV2,
) (uint8, error) {
	return previous.Difficulty, nil
}

func TestReplayV2Genesis(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2() error = %v", err)
	}

	state, err := ReplayV2(db, testDifficultyRule)
	if err != nil {
		t.Fatalf("ReplayV2() error = %v", err)
	}

	if state == nil {
		t.Fatal("ReplayV2() returned nil state")
	}

	if state.TotalIssued != db.TotalIssued {
		t.Fatalf(
			"total issued mismatch: got %d, want %d",
			state.TotalIssued,
			db.TotalIssued,
		)
	}

	if state.TotalMiningIssued != db.TotalMiningIssued {
		t.Fatalf(
			"mining issuance mismatch: got %d, want %d",
			state.TotalMiningIssued,
			db.TotalMiningIssued,
		)
	}
}

func TestReplayV2RejectsTamperedUTXO(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2() error = %v", err)
	}

	if len(db.UTXOs) == 0 {
		t.Fatal("genesis database has no UTXO")
	}

	db.UTXOs[0].Output.Value++

	_, err = ReplayV2(db, testDifficultyRule)
	if err == nil {
		t.Fatal("ReplayV2() accepted tampered UTXO")
	}
}

func TestReplayV2RejectsMissingDifficultyRule(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2() error = %v", err)
	}

	// Database yang hanya berisi Genesis tidak membutuhkan rule.
	_, err = ReplayV2(db, nil)
	if err != nil {
		t.Fatalf("ReplayV2() rejected genesis-only database: %v", err)
	}
}

func TestReplayV2WithTransactions(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2() error = %v", err)
	}

	genesis, state, err := utxoblock.NewGenesisStateV2()
	if err != nil {
		t.Fatalf("NewGenesisStateV2() error = %v", err)
	}

	miner, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair() error = %v", err)
	}

	minerAddress := wallet.AddressFromPublic(miner.Public)

	const subsidy int64 = 3_333_333_333
	const fee int64 = 10

	// BLOK 1: Coinbase menerima subsidi pertama.
	coinbase1 := utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Outputs: []utxo.TxOutput{
			{
				Value:   subsidy,
				Address: minerAddress,
			},
		},
	}

	block1, err := utxoblock.NewBlockV2(
		1,
		genesis.Hash,
		[]utxo.Transaction{coinbase1},
		0,
	)
	if err != nil {
		t.Fatalf("NewBlockV2(1) error = %v", err)
	}

	if err := block1.Mine(); err != nil {
		t.Fatalf("Mine block 1 error = %v", err)
	}

	if err := utxoblock.ValidateBlockV2(
		block1,
		state,
		1,
		genesis.Hash,
		0,
	); err != nil {
		t.Fatalf("ValidateBlockV2(1) error = %v", err)
	}

	coinbase1ID, err := coinbase1.ID()
	if err != nil {
		t.Fatalf("coinbase1.ID() error = %v", err)
	}

	previousOutPoint := utxo.OutPoint{
		TxID:  coinbase1ID,
		Index: 0,
	}

	// BLOK 2: Belanjakan UTXO blok pertama.
	transaction := utxo.Transaction{
		Version: 1,
		Inputs: []utxo.TxInput{
			{
				PreviousOutPoint: previousOutPoint,
			},
		},
		Outputs: []utxo.TxOutput{
			{
				Value:   subsidy - fee,
				Address: minerAddress,
			},
		},
	}

	if err := transaction.SignInput(0, miner.Private); err != nil {
		t.Fatalf("SignInput() error = %v", err)
	}

	coinbase2 := utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Outputs: []utxo.TxOutput{
			{
				Value:   subsidy + fee,
				Address: minerAddress,
			},
		},
	}

	block2, err := utxoblock.NewBlockV2(
		2,
		block1.Hash,
		[]utxo.Transaction{
			coinbase2,
			transaction,
		},
		0,
	)
	if err != nil {
		t.Fatalf("NewBlockV2(2) error = %v", err)
	}

	if err := block2.Mine(); err != nil {
		t.Fatalf("Mine block 2 error = %v", err)
	}

	if err := utxoblock.ValidateBlockV2(
		block2,
		state,
		2,
		block1.Hash,
		0,
	); err != nil {
		t.Fatalf("ValidateBlockV2(2) error = %v", err)
	}

	if _, exists := state.UTXO.Get(previousOutPoint); exists {
		t.Fatal("previous UTXO was not spent")
	}

	// Masukkan riwayat blok dan state hasil validasi ke database.
	db.Blocks = append(db.Blocks, *block1, *block2)
	db.TotalIssued = state.TotalIssued
	db.TotalMiningIssued = state.TotalMiningIssued

	if err := db.captureUTXOs(state.UTXO); err != nil {
		t.Fatalf("captureUTXOs() error = %v", err)
	}

	// Replay harus membangun ulang state dari Genesis.
	replayed, err := ReplayV2(db, testDifficultyRule)
	if err != nil {
		t.Fatalf("ReplayV2() error = %v", err)
	}

	expectedMiningIssued := subsidy * 2

	if replayed.TotalMiningIssued != expectedMiningIssued {
		t.Fatalf(
			"unexpected mining issuance: got %d, want %d",
			replayed.TotalMiningIssued,
			expectedMiningIssued,
		)
	}

	if replayed.TotalIssued != db.TotalIssued {
		t.Fatalf(
			"total issued mismatch: got %d, want %d",
			replayed.TotalIssued,
			db.TotalIssued,
		)
	}

	if len(replayed.UTXO.Snapshot()) != len(db.UTXOs) {
		t.Fatalf(
			"UTXO count mismatch: replay=%d database=%d",
			len(replayed.UTXO.Snapshot()),
			len(db.UTXOs),
		)
	}

	if len(db.Blocks) != 3 {
		t.Fatalf(
			"expected genesis + 2 blocks, got %d",
			len(db.Blocks),
		)
	}
}
