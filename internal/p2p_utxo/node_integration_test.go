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

func buildTestChain(t *testing.T, count int, timestampOffset int64) *storage.DatabaseV2 {
	t.Helper()
	genesisDB, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	blocks := []utxoblock.BlockV2{genesisDB.Blocks[0]}
	for height := 1; height <= count; height++ {
		reward, err := monetary.Subsidy(height)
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
		previous := blocks[len(blocks)-1]
		block, err := utxoblock.NewBlockV2(
			uint64(height),
			previous.Hash,
			[]utxo.Transaction{coinbase},
			2,
		)
		if err != nil {
			t.Fatal(err)
		}
		block.Timestamp += timestampOffset
		if err := block.Mine(); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, *block)
	}
	candidate, err := storage.BuildDatabaseV2FromBlocks(blocks, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("build candidate chain: %v", err)
	}
	return candidate
}

func TestTwoNodesSynchronizeAndReorganizeToHigherWork(t *testing.T) {
	// The local node starts on a different valid one-block fork. The peer
	// offers a two-block chain with strictly greater cumulative work.
	serverChain := buildTestChain(t, 2, 0)
	clientChain := buildTestChain(t, 1, 100)
	if serverChain.Blocks[1].Hash == clientChain.Blocks[1].Hash {
		t.Fatal("test setup did not create divergent forks")
	}

	serverPath := filepath.Join(t.TempDir(), "server-chain.json")
	clientPath := filepath.Join(t.TempDir(), "client-chain.json")
	if err := storage.SaveV2(serverPath, serverChain); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(clientPath, clientChain); err != nil {
		t.Fatal(err)
	}

	server, err := NewNode(serverChain, serverPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewNode(clientChain, clientPath, storage.ConsensusDifficultyRuleV2)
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

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if client.Height() == 2 && client.Peers() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := client.Height(); got != 2 {
		t.Fatalf("client height = %d, want reorganized height 2", got)
	}
	if got := client.Peers(); got != 1 {
		t.Fatalf("client peers = %d, want 1 ready peer", got)
	}

	verified, _, err := storage.LoadV2Verified(clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("reorganized chain failed full replay: %v", err)
	}
	if verified.Blocks[1].Hash != serverChain.Blocks[1].Hash ||
		verified.Blocks[2].Hash != serverChain.Blocks[2].Hash {
		t.Fatal("client did not reorganize to the higher-work peer chain")
	}
}
