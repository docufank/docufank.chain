package p2p_utxo

import (
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"

	"github.com/docufank/docufank.chain/internal/storage"
)

func TestExchangeIndexerPersistsAndReloadsGenesisIndex(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create V2 database: %v", err)
	}
	path := filepath.Join(t.TempDir(), "exchange-index.json")
	indexer, err := NewExchangeIndexer(path)
	if err != nil {
		t.Fatalf("create indexer: %v", err)
	}
	if err := indexer.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatalf("sync genesis: %v", err)
	}

	reloaded, err := NewExchangeIndexer(path)
	if err != nil {
		t.Fatalf("reload indexer: %v", err)
	}
	if err := reloaded.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatalf("verify persisted index: %v", err)
	}
	if len(reloaded.snapshot.BlockHashes) != len(db.Blocks) {
		t.Fatalf("indexed block count = %d, want %d", len(reloaded.snapshot.BlockHashes), len(db.Blocks))
	}
}

func TestExchangeIndexerRejectsWrongGenesisAndBrokenLinks(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("create V2 database: %v", err)
	}
	indexer, err := NewExchangeIndexer(filepath.Join(t.TempDir(), "exchange-index.json"))
	if err != nil {
		t.Fatalf("create indexer: %v", err)
	}

	if err := indexer.Sync("not-the-genesis", db.Blocks); err == nil {
		t.Fatal("expected genesis mismatch to be rejected")
	}
	broken := append([]utxoblock.BlockV2(nil), db.Blocks...)
	broken[0].Hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := indexer.Sync(db.GenesisHash, broken); err == nil {
		t.Fatal("expected genesis mismatch to be rejected")
	}
}
