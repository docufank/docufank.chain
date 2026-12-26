package storageengine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestOpenEmptyDoesNotCreateGenesis(t *testing.T) {
	root := t.TempDir()

	engine, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	_, _, exists, err := engine.Tip()
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("empty storage unexpectedly has a tip")
	}
}

func TestExplicitGenesisAndReopen(t *testing.T) {
	root := t.TempDir()

	engine, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := engine.InitializeGenesis(); err != nil {
		t.Fatal(err)
	}

	height, hash, exists, err := engine.Tip()
	if err != nil {
		t.Fatal(err)
	}
	if !exists || height != 0 {
		t.Fatalf("unexpected tip: height=%d exists=%v", height, exists)
	}

	genesis, err := utxoblock.GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}
	if hash != genesis.Hash {
		t.Fatal("genesis hash mismatch")
	}

	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}

	engine, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	height, hash, exists, err = engine.Tip()
	if err != nil {
		t.Fatal(err)
	}
	if !exists || height != 0 || hash != genesis.Hash {
		t.Fatal("tip was not recovered correctly")
	}

	loaded, err := engine.GetBlock(0)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Hash != genesis.Hash {
		t.Fatal("loaded genesis hash mismatch")
	}
}

func TestInitializeGenesisOnlyOnce(t *testing.T) {
	engine, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	if err := engine.InitializeGenesis(); err != nil {
		t.Fatal(err)
	}
	if err := engine.InitializeGenesis(); !errors.Is(err, ErrAlreadyInit) {
		t.Fatalf("expected ErrAlreadyInit, got %v", err)
	}
}

func TestAppendWithoutGenesisRejected(t *testing.T) {
	engine, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	block := utxoblock.BlockV2{}
	if err := engine.AppendBlock(block); !errors.Is(err, ErrNoGenesis) {
		t.Fatalf("expected ErrNoGenesis, got %v", err)
	}
}

func TestRecoveryTruncatesIncompleteTail(t *testing.T) {
	root := t.TempDir()

	engine, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.InitializeGenesis(); err != nil {
		t.Fatal(err)
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}

	blockPath := filepath.Join(root, "blocks", blockFileName)
	file, err := os.OpenFile(blockPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("DOCU")); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	engine, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	info, err := os.Stat(blockPath)
	if err != nil {
		t.Fatal(err)
	}
	block, err := engine.GetBlock(0)
	if err != nil {
		t.Fatal(err)
	}
	if block.Height != 0 {
		t.Fatal("recovered genesis has wrong height")
	}
	if info.Size() < headerSize {
		t.Fatal("block file unexpectedly truncated below genesis record")
	}
}
