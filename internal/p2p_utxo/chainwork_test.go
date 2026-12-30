package p2p_utxo

import (
	"math/big"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func testChainWithDifficulties(t *testing.T, difficulties ...uint8) []utxoblock.BlockV2 {
	t.Helper()
	genesis, err := utxoblock.GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}
	blocks := []utxoblock.BlockV2{*genesis}
	previous := genesis.Hash
	for index, difficulty := range difficulties {
		block, err := utxoblock.NewBlockV2(uint64(index+1), previous, nil, difficulty)
		if err != nil {
			t.Fatal(err)
		}
		if err := block.Mine(); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, *block)
		previous = block.Hash
	}
	return blocks
}

func TestCumulativeWorkUsesExpectedHexDifficulty(t *testing.T) {
	blocks := testChainWithDifficulties(t, 1, 2)
	work, err := CumulativeWork(blocks)
	if err != nil {
		t.Fatal(err)
	}
	want := big.NewInt(272) // 16^1 + 16^2
	if work.Cmp(want) != 0 {
		t.Fatalf("cumulative work = %s, want %s", work, want)
	}
}

func TestCompareCumulativeWorkPrefersMoreWork(t *testing.T) {
	local := testChainWithDifficulties(t, 1, 1)
	candidate := testChainWithDifficulties(t, 2)
	comparison, err := CompareCumulativeWork(local, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if comparison <= 0 {
		t.Fatalf("candidate comparison = %d, want candidate to have more work", comparison)
	}
}

func TestCumulativeWorkRejectsWrongGenesis(t *testing.T) {
	blocks := testChainWithDifficulties(t, 1)
	blocks[0].Hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := CumulativeWork(blocks); err == nil {
		t.Fatal("expected wrong genesis to be rejected")
	}
}

func TestCumulativeWorkRejectsBrokenLink(t *testing.T) {
	blocks := testChainWithDifficulties(t, 1, 1)
	blocks[2].PreviousHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := CumulativeWork(blocks); err == nil {
		t.Fatal("expected broken chain link to be rejected")
	}
}
