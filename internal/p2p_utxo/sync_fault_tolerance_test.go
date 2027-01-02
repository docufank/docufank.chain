package p2p_utxo

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestInterruptedSyncNeverActivatesPartialChainAndCanRetry(t *testing.T) {
	localDB, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	databasePath := filepath.Join(t.TempDir(), "restart-sync.json")
	if err := storage.SaveV2(databasePath, localDB); err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(localDB, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()

	sourceChain := buildTestChain(t, 2, 0)
	interrupted := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), sourceChain.Blocks[:2]...),
		remoteHeight: 2,
		remoteTip:    sourceChain.Blocks[2].Hash,
	}

	if node.completeSync(interrupted) {
		t.Fatal("incomplete peer history unexpectedly activated")
	}
	if got := node.Height(); got != 0 {
		t.Fatalf("partial sync changed active height to %d, want Genesis height 0", got)
	}
	if interrupted.syncActive || len(interrupted.syncBlocks) != 0 || interrupted.syncBytes != 0 {
		t.Fatal("failed sync staging data was not cleared")
	}

	// A reconnect starts a fresh per-peer staging session and must provide the
	// complete Genesis-bound history before activation is considered.
	reconnected := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), sourceChain.Blocks...),
		remoteHeight: 2,
		remoteTip:    sourceChain.Blocks[2].Hash,
	}
	if !node.completeSync(reconnected) {
		t.Fatal("complete replay-valid sync was not accepted after interruption")
	}
	if got := node.Height(); got != 2 {
		t.Fatalf("reconnected node height = %d, want 2", got)
	}
	verified, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("reconnected chain did not persist as replay-valid: %v", err)
	}
	if verified.Blocks[2].Hash != sourceChain.Blocks[2].Hash {
		t.Fatal("persisted chain tip does not match complete source history")
	}
}

func TestPeerGuardAllowsReconnectAfterQuarantineExpires(t *testing.T) {
	guard := newPeerGuard(2)
	now := time.Unix(3000, 0)
	guard.now = func() time.Time { return now }

	for i := 0; i < failureBanThreshold; i++ {
		guard.recordFailure("192.0.2.44")
	}
	if err := guard.acquire("192.0.2.44"); err == nil {
		t.Fatal("peer should be quarantined after repeated protocol failures")
	}

	now = now.Add(peerBanDuration + time.Second)
	if err := guard.acquire("192.0.2.44"); err != nil {
		t.Fatalf("peer should reconnect after quarantine expires: %v", err)
	}
	guard.release("192.0.2.44")
}
