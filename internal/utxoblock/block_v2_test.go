package utxoblock

import (
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxo"
)

func TestNewBlockV2(t *testing.T) {
	previousHash := strings.Repeat("0", 64)

	block, err := NewBlockV2(
		1,
		previousHash,
		nil,
		1,
	)
	if err != nil {
		t.Fatalf("NewBlockV2 failed: %v", err)
	}

	if block.Version != BlockV2Version {
		t.Fatalf("unexpected version: got %d", block.Version)
	}

	if block.Height != 1 {
		t.Fatalf("unexpected height: got %d", block.Height)
	}

	if block.PreviousHash != previousHash {
		t.Fatal("previous hash mismatch")
	}
}

func TestNewBlockV2RejectsInvalidPreviousHash(t *testing.T) {
	_, err := NewBlockV2(1, "invalid", nil, 1)
	if err == nil {
		t.Fatal("expected invalid previous hash error")
	}
}

func TestCalculateMerkleRootEmpty(t *testing.T) {
	block := BlockV2{}

	root, err := block.CalculateMerkleRoot()
	if err != nil {
		t.Fatalf("CalculateMerkleRoot failed: %v", err)
	}

	if root != strings.Repeat("0", 64) {
		t.Fatalf("unexpected empty merkle root: %s", root)
	}
}

func TestCalculateMerkleRootDeterministic(t *testing.T) {
	block := BlockV2{
		Transactions: []utxo.Transaction{
			{Version: 1},
			{Version: 1, Coinbase: true},
		},
	}

	first, err := block.CalculateMerkleRoot()
	if err != nil {
		t.Fatalf("first calculation failed: %v", err)
	}

	second, err := block.CalculateMerkleRoot()
	if err != nil {
		t.Fatalf("second calculation failed: %v", err)
	}

	if first != second {
		t.Fatal("merkle root is not deterministic")
	}

	if len(first) != 64 {
		t.Fatalf("unexpected merkle root length: %d", len(first))
	}
}

func TestBlockV2MineAndValidate(t *testing.T) {
	block, err := NewBlockV2(
		1,
		strings.Repeat("0", 64),
		nil,
		1,
	)
	if err != nil {
		t.Fatalf("NewBlockV2 failed: %v", err)
	}

	if err := block.Mine(); err != nil {
		t.Fatalf("Mine failed: %v", err)
	}

	if err := block.ValidateProofOfWork(); err != nil {
		t.Fatalf("ValidateProofOfWork failed: %v", err)
	}

	if !strings.HasPrefix(block.Hash, "0") {
		t.Fatalf("hash does not meet difficulty: %s", block.Hash)
	}
}

func TestBlockV2RejectsModifiedHeader(t *testing.T) {
	block, err := NewBlockV2(
		1,
		strings.Repeat("0", 64),
		nil,
		1,
	)
	if err != nil {
		t.Fatalf("NewBlockV2 failed: %v", err)
	}

	if err := block.Mine(); err != nil {
		t.Fatalf("Mine failed: %v", err)
	}

	block.Height++

	if err := block.ValidateProofOfWork(); err == nil {
		t.Fatal("expected modified header to be rejected")
	}
}

func TestBlockV2RejectsInvalidDifficulty(t *testing.T) {
	_, err := NewBlockV2(
		1,
		strings.Repeat("0", 64),
		nil,
		MaxBlockV2Difficulty+1,
	)

	if err == nil {
		t.Fatal("expected invalid difficulty error")
	}
}
