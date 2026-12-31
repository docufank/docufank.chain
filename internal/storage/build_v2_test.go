package storage

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestBuildDatabaseV2FromGenesis(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	built, err := BuildDatabaseV2FromBlocks(db.Blocks, nil)
	if err != nil {
		t.Fatalf("BuildDatabaseV2FromBlocks() error = %v", err)
	}
	if built.GenesisHash != db.GenesisHash {
		t.Fatalf("genesis hash = %s, want %s", built.GenesisHash, db.GenesisHash)
	}
	if len(built.Blocks) != 1 || built.Blocks[0].Hash != utxoblock.GenesisHashV2 {
		t.Fatal("rebuilt database does not contain the configured Genesis")
	}
	if built.TotalIssued != db.TotalIssued || built.TotalMiningIssued != db.TotalMiningIssued {
		t.Fatal("rebuilt issuance counters differ from Genesis database")
	}
}

func TestBuildDatabaseV2RejectsDifferentGenesis(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	blocks := append([]utxoblock.BlockV2(nil), db.Blocks...)
	blocks[0].Hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := BuildDatabaseV2FromBlocks(blocks, nil); err == nil {
		t.Fatal("expected candidate with different Genesis to be rejected")
	}
}
