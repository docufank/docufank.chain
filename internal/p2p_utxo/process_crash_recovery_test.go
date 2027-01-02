package p2p_utxo

import (
	"os"
	"os/exec"
	"path/filepath"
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

	partial := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), db.Blocks...),
		remoteHeight: uint64(len(db.Blocks) + 2),
		remoteTip:    "intentionally-unavailable-tip",
	}
	node.peersMu.Lock()
	node.peers["crash-test"] = partial
	node.peersMu.Unlock()

	// Deliberately bypass Node.Close and all deferred cleanup: the operating
	// system terminates this test process while uncommitted sync data is only
	// in memory.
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

	// A process restart must see exactly the last committed database, not the
	// child's incomplete in-memory staging session.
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
