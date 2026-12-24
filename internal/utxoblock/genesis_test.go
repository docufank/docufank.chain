package utxoblock

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/utxo"
)

func TestGenesisBlockV2(t *testing.T) {
	block, err := GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}

	if err := ValidateGenesisBlockV2(block); err != nil {
		t.Fatalf("genesis validation failed: %v", err)
	}

	if block.Height != 0 {
		t.Fatalf("expected genesis height 0, got %d", block.Height)
	}

	if len(block.Transactions) != 1 {
		t.Fatalf("expected one genesis transaction")
	}

	output := block.Transactions[0].Outputs[0]

	if output.Address != GenesisWalletAddress {
		t.Fatalf("unexpected genesis address: %s", output.Address)
	}

	if output.Value != monetary.GenesisAllocation {
		t.Fatalf("unexpected genesis allocation: %d", output.Value)
	}
}

func TestGenesisBlockV2Deterministic(t *testing.T) {
	first, err := GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}

	second, err := GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}

	if first.Hash != second.Hash {
		t.Fatal("genesis hash is not deterministic")
	}

	if first.MerkleRoot != second.MerkleRoot {
		t.Fatal("genesis merkle root is not deterministic")
	}
}

func TestGenesisStateV2(t *testing.T) {
	block, state, err := NewGenesisStateV2()
	if err != nil {
		t.Fatal(err)
	}

	if state.TotalIssued != monetary.GenesisAllocation {
		t.Fatalf(
			"expected total issued %d, got %d",
			monetary.GenesisAllocation,
			state.TotalIssued,
		)
	}

	if state.TotalMiningIssued != 0 {
		t.Fatal("genesis must not issue mining rewards")
	}

	if state.UTXO.Len() != 1 {
		t.Fatalf(
			"expected one genesis UTXO, got %d",
			state.UTXO.Len(),
		)
	}

	txid, err := block.Transactions[0].ID()
	if err != nil {
		t.Fatal(err)
	}

	output, exists := state.UTXO.Get(utxo.OutPoint{
		TxID:  txid,
		Index: 0,
	})

	if !exists {
		t.Fatal("genesis UTXO not found")
	}

	if output.Value != monetary.GenesisAllocation {
		t.Fatalf(
			"unexpected UTXO value: got %d, want %d",
			output.Value,
			monetary.GenesisAllocation,
		)
	}

	if output.Address != GenesisWalletAddress {
		t.Fatalf(
			"unexpected UTXO address: got %s, want %s",
			output.Address,
			GenesisWalletAddress,
		)
	}
}

func TestGenesisBlockV2RejectsModifiedBlock(t *testing.T) {
	block, err := GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}

	block.Timestamp++

	if err := ValidateGenesisBlockV2(block); err == nil {
		t.Fatal("expected modified genesis to be rejected")
	}
}
