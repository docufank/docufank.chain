package p2p_utxo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const crashHelperEnv = "DOCUFANK_P2P_CRASH_HELPER"

// TestCrashRecoveryHelperProcess is launched as a separate OS process by the
// parent test. It exits without running defers after staging an incomplete
// sync, approximating an abrupt node-process termination.
func TestCrashRecoveryHelperProcess(t *testing.T) {
	if os.Getenv(crashHelperEnv) != "1" {
		return
	}

	path := os.Getenv("DOCUFANK_P2P_DATABASE")
	db, _, err := storage.LoadV2Verified(path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		os.Exit(31)
	}
	node, err := NewNode(db, path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		os.Exit(32)
	}

	staged := buildTestChain(t, 1, 0)
	checkpoint := &SyncCheckpoint{
		Version:      SyncCheckpointVersion,
		NetworkID:    NetworkID,
		GenesisHash:  db.GenesisHash,
		RemoteHeight: 3,
		RemoteTip:    strings.Repeat("f", 64),
		NextHeight:   uint64(len(staged.Blocks)),
		Blocks:       append([]utxoblock.BlockV2(nil), staged.Blocks...),
	}
	if err := SaveSyncCheckpoint(path+".sync-checkpoint", checkpoint); err != nil {
		os.Exit(33)
	}

	partial := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), staged.Blocks...),
		remoteHeight: checkpoint.RemoteHeight,
		remoteTip:    checkpoint.RemoteTip,
	}
	node.peersMu.Lock()
	node.peers["crash-test"] = partial
	node.peersMu.Unlock()

	// The database remains at Genesis, while a durable but incomplete sync
	// checkpoint survives the abrupt process exit without Node.Close.
	os.Exit(23)
}

// TestProcessCrashDuringSyncRestartsFromLastCommittedChain starts a real child
// process, terminates it with an uncommitted sync session, then starts a fresh
// Node from disk and completes a clean full-history replay.
func TestProcessCrashDuringSyncRestartsFromLastCommittedChain(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "node-v2.json")
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(databasePath, genesis); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashRecoveryHelperProcess$")
	cmd.Env = append(os.Environ(),
		crashHelperEnv+"=1",
		"DOCUFANK_P2P_DATABASE="+databasePath,
	)
	output, runErr := cmd.CombinedOutput()
	if exitErr, ok := runErr.(*exec.ExitError); !ok || exitErr.ExitCode() != 23 {
		t.Fatalf("crash helper exit = %v, output=%s; want deliberate exit code 23", runErr, output)
	}

	// A process restart must see the last committed database plus the last
	// durable incomplete checkpoint—not an activated partial chain.
	checkpoint, err := LoadSyncCheckpoint(databasePath + ".sync-checkpoint")
	if err != nil {
		t.Fatalf("durable checkpoint did not survive abrupt process exit: %v", err)
	}
	if checkpoint.NextHeight != 2 || checkpoint.RemoteHeight != 3 {
		t.Fatalf("unexpected recovered checkpoint progress: next=%d remote=%d", checkpoint.NextHeight, checkpoint.RemoteHeight)
	}
	recovered, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("database is not replay-valid after abrupt process exit: %v", err)
	}
	if got := len(recovered.Blocks); got != 1 {
		t.Fatalf("restart loaded %d blocks after uncommitted sync crash; want Genesis only", got)
	}

	restarted, err := NewNode(recovered, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("node refused verified database after restart: %v", err)
	}
	defer restarted.Close()

	sourceChain := buildTestChain(t, 3, 0)
	retry := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), sourceChain.Blocks...),
		remoteHeight: uint64(len(sourceChain.Blocks) - 1),
		remoteTip:    sourceChain.Blocks[len(sourceChain.Blocks)-1].Hash,
	}
	if !restarted.completeSync(retry) {
		t.Fatal("fresh complete sync was not accepted after process restart")
	}

	finalDB, _, err := storage.LoadV2Verified(databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("recovered database failed full consensus replay: %v", err)
	}
	if got, want := finalDB.Blocks[len(finalDB.Blocks)-1].Hash, sourceChain.Blocks[len(sourceChain.Blocks)-1].Hash; got != want {
		t.Fatalf("recovered tip hash = %s, want %s", got, want)
	}
	if got, want := restarted.Height(), uint64(len(sourceChain.Blocks)-1); got != want {
		t.Fatalf("restarted node height = %d, want %d", got, want)
	}
}
