package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/chain"
)

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")

	original := chain.New()

	if err := Save(path, original); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if len(loaded.Blocks) != len(original.Blocks) {
		t.Fatalf(
			"block count mismatch: got %d, want %d",
			len(loaded.Blocks),
			len(original.Blocks),
		)
	}

	if loaded.Blocks[0].Hash != original.Blocks[0].Hash {
		t.Fatal("genesis hash mismatch")
	}
}

func TestSaveReplacesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")

	first := chain.New()
	if err := Save(path, first); err != nil {
		t.Fatal(err)
	}

	second := chain.New()
	second.Alloc["alice"] = 100

	if err := Save(path, second); err != nil {
		t.Fatalf("replacement failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if loaded.Alloc["alice"] != 100 {
		t.Fatal("replacement data was not saved")
	}
}

func TestSaveRejectsNilChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")

	if err := Save(path, nil); err == nil {
		t.Fatal("expected error for nil chain")
	}
}

func TestSaveRejectsEmptyChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")

	if err := Save(path, &chain.Chain{}); err == nil {
		t.Fatal("expected error for empty chain")
	}
}

func TestLoadRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")

	if err := os.WriteFile(path, []byte("{invalid json"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid JSON error")
	}
}

func TestLoadRejectsEmptyChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain.json")

	if err := os.WriteFile(
		path,
		[]byte(`{"blocks":[]}`),
		0600,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected empty chain error")
	}
}

func TestSaveDoesNotLeaveTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chain.json")

	if err := Save(path, chain.New()); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("temporary file was not cleaned up: %s", entry.Name())
		}
	}
}
