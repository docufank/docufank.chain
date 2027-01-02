package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestNewDatabaseV2(t *testing.T) {
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2 failed: %v", err)
	}

	if err := db.Validate(); err != nil {
		t.Fatalf("database validation failed: %v", err)
	}

	if len(db.Blocks) != 1 {
		t.Fatalf("expected 1 genesis block, got %d", len(db.Blocks))
	}

	if db.GenesisHash != utxoblock.GenesisHashV2 {
		t.Fatal("unexpected genesis hash")
	}

	if db.TotalIssued <= 0 {
		t.Fatal("expected initial issuance")
	}

	if len(db.UTXOs) != 1 {
		t.Fatalf("expected 1 genesis UTXO, got %d", len(db.UTXOs))
	}
}

func TestSaveAndLoadV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")

	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}

	if err := SaveV2(path, db); err != nil {
		t.Fatalf("SaveV2 failed: %v", err)
	}

	loaded, err := LoadV2(path)
	if err != nil {
		t.Fatalf("LoadV2 failed: %v", err)
	}

	if loaded.GenesisHash != db.GenesisHash {
		t.Fatal("genesis hash mismatch")
	}

	if loaded.TotalIssued != db.TotalIssued {
		t.Fatal("total issued mismatch")
	}

	if len(loaded.Blocks) != len(db.Blocks) {
		t.Fatal("block count mismatch")
	}

	if len(loaded.UTXOs) != len(db.UTXOs) {
		t.Fatal("UTXO count mismatch")
	}

	state, err := loaded.RestoreConsensusState()
	if err != nil {
		t.Fatalf("RestoreConsensusState failed: %v", err)
	}

	if state.TotalIssued != db.TotalIssued {
		t.Fatal("restored consensus issuance mismatch")
	}

	if state.UTXO.Len() != len(db.UTXOs) {
		t.Fatal("restored UTXO count mismatch")
	}
}

func TestInitializeV2RejectsExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")

	first, err := InitializeV2(path)
	if err != nil {
		t.Fatalf("InitializeV2 failed: %v", err)
	}

	if first == nil {
		t.Fatal("expected initialized database")
	}

	if _, err := InitializeV2(path); err != ErrV2FileExists {
		t.Fatalf("expected ErrV2FileExists, got %v", err)
	}
}

func TestLoadV2RejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")

	if err := os.WriteFile(path, []byte("{invalid json"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadV2(path); err == nil {
		t.Fatal("expected invalid JSON error")
	}
}

func TestLoadV2RejectsWrongGenesis(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")

	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}

	db.GenesisHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	if err := SaveV2(path, db); err == nil {
		t.Fatal("expected SaveV2 to reject wrong genesis")
	}
}

func TestLoadV2RejectsEmptyBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")

	if err := os.WriteFile(
		path,
		[]byte(`{"version":2,"genesis_hash":"x","blocks":[]}`),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadV2(path); err == nil {
		t.Fatal("expected empty blocks error")
	}
}

func TestSaveV2DoesNotLeaveTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "docufank-v2.json")

	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}

	if err := SaveV2(path, db); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != 1 {
		t.Fatalf("expected only database file, found %d files", len(entries))
	}
}

func TestLoadV2RejectsTrailingJSONValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")
	db, err := NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(db)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte(" {}")...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadV2(path); err == nil {
		t.Fatal("database with trailing JSON value was accepted")
	}
}

func TestSaveV2RepeatedAtomicReplacementRemainsReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docufank-v2.json")
	for i := 0; i < 12; i++ {
		db, err := NewDatabaseV2()
		if err != nil {
			t.Fatal(err)
		}
		if err := SaveV2(path, db); err != nil {
			t.Fatalf("replacement %d failed: %v", i, err)
		}
		loaded, err := LoadV2(path)
		if err != nil {
			t.Fatalf("database unreadable after replacement %d: %v", i, err)
		}
		if err := loaded.Validate(); err != nil {
			t.Fatalf("database invalid after replacement %d: %v", i, err)
		}
	}
}
