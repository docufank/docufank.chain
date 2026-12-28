package p2p_utxo

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func buildOneBlockTestDatabase(t *testing.T) *storage.DatabaseV2 {
	t.Helper()
	genesisDB, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	reward, err := monetary.Subsidy(1)
	if err != nil {
		t.Fatal(err)
	}
	coinbase := utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Inputs:   []utxo.TxInput{},
		Outputs: []utxo.TxOutput{{
			Value:   reward,
			Address: utxoblock.GenesisWalletAddress,
		}},
	}
	block, err := utxoblock.NewBlockV2(
		1,
		genesisDB.Blocks[0].Hash,
		[]utxo.Transaction{coinbase},
		2,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := block.Mine(); err != nil {
		t.Fatal(err)
	}
	blocks := []utxoblock.BlockV2{genesisDB.Blocks[0], *block}
	candidate, err := storage.BuildDatabaseV2FromBlocks(blocks, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("build one-block candidate: %v", err)
	}
	return candidate
}

func TestTwoNodesSynchronizeAndVerifyFullChain(t *testing.T) {
	longChain := buildOneBlockTestDatabase(t)
	longPath := filepath.Join(t.TempDir(), "long-chain.json")
	shortPath := filepath.Join(t.TempDir(), "short-chain.json")
	if err := storage.SaveV2(longPath, longChain); err != nil {
		t.Fatal(err)
	}
	shortChain, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}

	server, err := NewNode(longChain, longPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewNode(shortChain, shortPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	defer client.Close()

	if err := server.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	server.peersMu.Lock()
	address := server.listener.Addr().String()
	server.peersMu.Unlock()

	if err := client.Connect(address); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if client.Height() == 1 && client.Peers() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := client.Height(); got != 1 {
		t.Fatalf("client height = %d, want synchronized height 1", got)
	}
	if got := client.Peers(); got != 1 {
		t.Fatalf("client peers = %d, want 1 ready peer", got)
	}

	verified, _, err := storage.LoadV2Verified(shortPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("synced chain failed full replay: %v", err)
	}
	if verified.Blocks[1].Hash != longChain.Blocks[1].Hash {
		t.Fatal("client synchronized a different block than server")
	}
}
