package p2p_utxo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/storage"
)

func TestPeerStorePersistsAndReloadsSeeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "peers.json")
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewNode(db, filepath.Join(t.TempDir(), "chain.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := first.AddSeed("127.0.0.1:18334"); err != nil {
		t.Fatal(err)
	}
	if err := first.AddSeed("localhost:18335"); err != nil {
		t.Fatal(err)
	}
	if err := first.SavePeerStore(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("peer store permissions = %o, want 600", info.Mode().Perm())
	}

	second, err := NewNode(db, filepath.Join(t.TempDir(), "chain.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := second.LoadPeerStore(path); err != nil {
		t.Fatal(err)
	}
	second.seedMu.Lock()
	defer second.seedMu.Unlock()
	if len(second.seeds) != 2 {
		t.Fatalf("loaded %d peers, want 2", len(second.seeds))
	}
}

func TestPeerStoreRejectsMalformedAndOversizedFiles(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(db, filepath.Join(t.TempDir(), "chain.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	path := filepath.Join(t.TempDir(), "peers.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"addresses":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := node.LoadPeerStore(path); err == nil {
		t.Fatal("unsupported peer store version accepted")
	}
	if err := os.WriteFile(path, make([]byte, (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := node.LoadPeerStore(path); err == nil {
		t.Fatal("oversized peer store accepted")
	}
}
