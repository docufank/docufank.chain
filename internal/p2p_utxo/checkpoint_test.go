package p2p_utxo

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func checkpointForTest(t *testing.T, height int) *SyncCheckpoint {
	t.Helper()
	db := buildTestChain(t, height, 0)
	return &SyncCheckpoint{
		Version:      SyncCheckpointVersion,
		NetworkID:    NetworkID,
		GenesisHash:  db.GenesisHash,
		RemoteHeight: uint64(len(db.Blocks) - 1),
		RemoteTip:    db.Blocks[len(db.Blocks)-1].Hash,
		NextHeight:   uint64(len(db.Blocks)),
		Blocks:       append([]utxoblock.BlockV2(nil), db.Blocks...),
	}
}

func TestSyncCheckpointRoundTripAndAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync", "node.checkpoint")
	first := checkpointForTest(t, 1)
	if err := SaveSyncCheckpoint(path, first); err != nil {
		t.Fatalf("save first checkpoint: %v", err)
	}
	loaded, err := LoadSyncCheckpoint(path)
	if err != nil {
		t.Fatalf("load checkpoint: %v", err)
	}
	if loaded.RemoteTip != first.RemoteTip || loaded.NextHeight != first.NextHeight {
		t.Fatal("loaded checkpoint metadata differs from saved checkpoint")
	}

	second := checkpointForTest(t, 3)
	if err := SaveSyncCheckpoint(path, second); err != nil {
		t.Fatalf("atomically replace checkpoint: %v", err)
	}
	loaded, err = LoadSyncCheckpoint(path)
	if err != nil {
		t.Fatalf("load replaced checkpoint: %v", err)
	}
	if loaded.RemoteTip != second.RemoteTip || loaded.NextHeight != second.NextHeight {
		t.Fatal("checkpoint replacement did not persist newest progress")
	}
	if err := DeleteSyncCheckpoint(path); err != nil {
		t.Fatalf("delete checkpoint: %v", err)
	}
	if _, err := LoadSyncCheckpoint(path); err == nil {
		t.Fatal("deleted checkpoint unexpectedly remained readable")
	}
}

func TestSyncCheckpointRejectsWrongNetworkAndInvalidProgress(t *testing.T) {
	valid := checkpointForTest(t, 2)

	wrongNetwork := *valid
	wrongNetwork.NetworkID = "other-network"
	if err := wrongNetwork.Validate(); err == nil {
		t.Fatal("checkpoint from another network was accepted")
	}

	wrongGenesis := *valid
	wrongGenesis.GenesisHash = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := wrongGenesis.Validate(); err == nil {
		t.Fatal("checkpoint with wrong genesis was accepted")
	}

	wrongProgress := *valid
	wrongProgress.NextHeight++
	if err := wrongProgress.Validate(); err == nil {
		t.Fatal("checkpoint with inconsistent next height was accepted")
	}

	wrongTip := *valid
	wrongTip.RemoteTip = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := wrongTip.Validate(); err == nil {
		t.Fatal("complete checkpoint with mismatched remote tip was accepted")
	}
}

func TestLoadSyncCheckpointRejectsUnknownFieldsAndCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.checkpoint")
	if err := os.WriteFile(path, []byte(`{"version":1,"unexpected":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSyncCheckpoint(path); err == nil {
		t.Fatal("checkpoint with unknown field was accepted")
	}
	if err := os.WriteFile(path, []byte(`{}`+" "+`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSyncCheckpoint(path); err == nil {
		t.Fatal("checkpoint with trailing JSON value was accepted")
	}
	if err := os.WriteFile(path, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSyncCheckpoint(path); err == nil {
		t.Fatal("corrupted checkpoint was accepted")
	}
}

func TestSyncCheckpointConcurrentReplacementAndReaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.checkpoint")
	first := checkpointForTest(t, 1)
	second := checkpointForTest(t, 2)
	if err := SaveSyncCheckpoint(path, first); err != nil {
		t.Fatal(err)
	}

	const writers = 4
	const readers = 4
	const iterations = 8
	start := make(chan struct{})
	errs := make(chan error, writers+readers)
	var group sync.WaitGroup

	for i := 0; i < writers; i++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			<-start
			for j := 0; j < iterations; j++ {
				candidate := first
				if (index+j)%2 == 0 {
					candidate = second
				}
				if err := SaveSyncCheckpoint(path, candidate); err != nil {
					errs <- err
					return
				}
			}
		}(i)
	}
	for i := 0; i < readers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			for j := 0; j < iterations*2; j++ {
				loaded, err := LoadSyncCheckpoint(path)
				if err != nil {
					errs <- err
					return
				}
				if loaded.RemoteTip != first.RemoteTip && loaded.RemoteTip != second.RemoteTip {
					errs <- fmt.Errorf("reader observed unknown checkpoint tip %q", loaded.RemoteTip)
					return
				}
			}
		}()
	}
	close(start)
	group.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent checkpoint operation failed: %v", err)
	}
}
