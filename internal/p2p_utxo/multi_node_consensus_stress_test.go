package p2p_utxo

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
)

func TestMultiNodeConsensusStressConcurrentPeerFanIn(t *testing.T) {
	const peerCount = 8

	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	sharedChain := buildTestChain(t, 4, 0)

	hubPath := filepath.Join(t.TempDir(), "hub.json")
	if err := storage.SaveV2(hubPath, genesis); err != nil {
		t.Fatal(err)
	}
	hub, err := NewNode(genesis, hubPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	if err := hub.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	hub.peersMu.Lock()
	address := hub.listener.Addr().String()
	hub.peersMu.Unlock()

	peers := make([]*Node, peerCount)
	var wg sync.WaitGroup
	errs := make(chan error, peerCount)
	for i := 0; i < peerCount; i++ {
		peerPath := filepath.Join(t.TempDir(), fmt.Sprintf("peer-%d.json", i))
		if err := storage.SaveV2(peerPath, sharedChain); err != nil {
			t.Fatal(err)
		}
		peers[i], err = NewNode(sharedChain, peerPath, storage.ConsensusDifficultyRuleV2)
		if err != nil {
			t.Fatal(err)
		}
		defer peers[i].Close()

		wg.Add(1)
		go func(node *Node) {
			defer wg.Done()
			if err := node.Connect(address); err != nil {
				errs <- err
			}
		}(peers[i])
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent peer connect failed: %v", err)
	}

	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if hub.Peers() == peerCount && hub.Height() == 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := hub.Peers(); got != peerCount {
		t.Fatalf("hub ready peer count = %d, want %d", got, peerCount)
	}
	if got := hub.Height(); got != 4 {
		t.Fatalf("hub height after concurrent fan-in = %d, want 4", got)
	}

	wantTip := sharedChain.Blocks[len(sharedChain.Blocks)-1].Hash
	for i, node := range peers {
		if got := node.Height(); got != 4 {
			t.Errorf("peer %d height = %d, want 4", i, got)
		}
		version, err := node.version()
		if err != nil {
			t.Errorf("peer %d version: %v", i, err)
			continue
		}
		if version.Tip != wantTip {
			t.Errorf("peer %d tip = %s, want shared tip %s", i, version.Tip, wantTip)
		}
	}
	verified, _, err := storage.LoadV2Verified(hubPath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("hub chain failed full consensus replay after stress: %v", err)
	}
	if got := verified.Blocks[len(verified.Blocks)-1].Hash; got != wantTip {
		t.Fatalf("hub persisted tip = %s, want %s", got, wantTip)
	}
}
