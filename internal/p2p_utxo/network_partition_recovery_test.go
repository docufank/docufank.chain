package p2p_utxo

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
)

func TestNetworkPartitionRejoinsAndAdoptsHigherWorkAfterSeedRestart(t *testing.T) {
	initialRemote := buildTestChain(t, 2, 0)
	clientGenesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	remotePath := filepath.Join(t.TempDir(), "remote.json")
	clientPath := filepath.Join(t.TempDir(), "client.json")
	if err := storage.SaveV2(remotePath, initialRemote); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(clientPath, clientGenesis); err != nil {
		t.Fatal(err)
	}

	remote, err := NewNode(initialRemote, remotePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	remote.peersMu.Lock()
	address := remote.listener.Addr().String()
	remote.peersMu.Unlock()

	client, err := NewNode(clientGenesis, clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.AddSeed(address); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, client, 1, 8*time.Second)
	waitForHeight(t, client, 2, 8*time.Second)

	// Simulate a network partition: the only seed disappears. The client must
	// retain its last fully committed chain while disconnected.
	if err := remote.Close(); err != nil {
		t.Fatal(err)
	}
	waitForPeerCount(t, client, 0, 5*time.Second)
	if got := client.Height(); got != 2 {
		t.Fatalf("client lost committed height during partition: got %d, want 2", got)
	}

	// The seed returns with a strictly higher-work valid chain. Automatic seed
	// reconnection must resume synchronization and activate only after replay.
	replacementChain := buildTestChain(t, 4, 200)
	replacementPath := filepath.Join(t.TempDir(), "replacement.json")
	if err := storage.SaveV2(replacementPath, replacementChain); err != nil {
		t.Fatal(err)
	}
	replacement, err := NewNode(replacementChain, replacementPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	if err := replacement.Listen(address); err != nil {
		t.Fatalf("restart seed listener: %v", err)
	}

	waitForPeerCount(t, client, 1, 10*time.Second)
	waitForHeight(t, client, 4, 10*time.Second)
	verified, _, err := storage.LoadV2Verified(clientPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("client chain failed replay after partition recovery: %v", err)
	}
	wantTip := replacementChain.Blocks[len(replacementChain.Blocks)-1].Hash
	if got := verified.Blocks[len(verified.Blocks)-1].Hash; got != wantTip {
		t.Fatalf("client recovered tip = %s, want higher-work tip %s", got, wantTip)
	}
}

func waitForHeight(t *testing.T, node *Node, want uint64, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if node.Height() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("node height = %d, want %d", node.Height(), want)
}
