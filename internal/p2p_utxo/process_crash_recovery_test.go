package p2p_utxo

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const crashHelperEnv = "DOCUFANK_P2P_CRASH_HELPER"

// buildDeterministicCrashRecoveryChain creates the same test history in the
// child and parent processes. It deliberately avoids random miner keys and
// wall-clock timestamps so the persisted checkpoint tip is reproducible.
func buildDeterministicCrashRecoveryChain(t *testing.T, count int) *storage.DatabaseV2 {
	t.Helper()
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	blocks := []utxoblock.BlockV2{genesis.Blocks[0]}
	for height := 1; height <= count; height++ {
		reward, err := monetary.Subsidy(height)
		if err != nil {
			t.Fatal(err)
		}
		coinbase := utxo.Transaction{
			Version:    1,
			Coinbase:   true,
			ExtraNonce: uint64(height),
			Inputs:     []utxo.TxInput{},
			Outputs:    []utxo.TxOutput{{Value: reward, Address: utxoblock.GenesisWalletAddress}},
		}
		previous := blocks[len(blocks)-1]
		block, err := utxoblock.NewBlockV2(uint64(height), previous.Hash, []utxo.Transaction{coinbase}, 2)
		if err != nil {
			t.Fatal(err)
		}
		block.Timestamp = 1_700_000_000 + int64(height)
		if err := block.Mine(); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, *block)
	}
	db, err := storage.BuildDatabaseV2FromBlocks(blocks, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("build deterministic crash-recovery chain: %v", err)
	}
	return db
}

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

	sourceChain := buildDeterministicCrashRecoveryChain(t, 3)
	staged := append([]utxoblock.BlockV2(nil), sourceChain.Blocks[:2]...)
	checkpoint := &SyncCheckpoint{
		Version:      SyncCheckpointVersion,
		NetworkID:    NetworkID,
		GenesisHash:  db.GenesisHash,
		RemoteHeight: uint64(len(sourceChain.Blocks) - 1),
		RemoteTip:    sourceChain.Blocks[len(sourceChain.Blocks)-1].Hash,
		NextHeight:   uint64(len(staged)),
		Blocks:       append([]utxoblock.BlockV2(nil), staged...),
	}
	if err := SaveSyncCheckpoint(path+".sync-checkpoint", checkpoint); err != nil {
		os.Exit(33)
	}

	partial := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), staged...),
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
	sourceChain := buildDeterministicCrashRecoveryChain(t, 3)

	// Exercise the actual handshake resume path after the child process exits.
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	p := &peer{conn: serverConn}
	type wireResult struct {
		message Message
		err     error
	}
	wire := make(chan wireResult, 8)
	go func() {
		defer serverConn.Close()
		scanner := bufio.NewScanner(clientConn)
		for scanner.Scan() {
			var message Message
			if err := strictJSON(scanner.Bytes(), &message); err != nil {
				wire <- wireResult{err: err}
				return
			}
			wire <- wireResult{message: message}
		}
		if err := scanner.Err(); err != nil {
			wire <- wireResult{err: err}
		}
	}()
	readWire := func(want string) Message {
		t.Helper()
		select {
		case got := <-wire:
			if got.err != nil {
				t.Fatalf("read %s: %v", want, got.err)
			}
			if got.message.Type != want {
				t.Fatalf("wire message = %q, want %q", got.message.Type, want)
			}
			return got.message
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %s", want)
			return Message{}
		}
	}
	remoteVersion := VersionPayload{
		NetworkID:          NetworkID,
		ProtocolVersion:    ProtocolVersion,
		MinProtocolVersion: MinProtocolVersion,
		GenesisHash:        genesis.GenesisHash,
		Height:             uint64(len(sourceChain.Blocks) - 1),
		Tip:                sourceChain.Blocks[len(sourceChain.Blocks)-1].Hash,
	}
	versionPayload, err := json.Marshal(remoteVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !restarted.handleMessage(p, Message{Type: "version", Payload: versionPayload}) {
		t.Fatal("restarted node rejected remote version")
	}
	readWire("verack")
	ackPayload, _ := json.Marshal(map[string]bool{"accepted": true})
	if !restarted.handleMessage(p, Message{Type: "verack", Payload: ackPayload}) {
		t.Fatal("restarted node did not resume after verack")
	}
	readWire("getpeers")
	requestMessage := readWire("getblocks")
	var request GetBlocksPayload
	if err := strictJSON(requestMessage.Payload, &request); err != nil {
		t.Fatal(err)
	}
	if request.From != checkpoint.NextHeight {
		t.Fatalf("restart requested height %d, want checkpoint resume height %d", request.From, checkpoint.NextHeight)
	}
	blocksPayload, err := json.Marshal(BlocksPayload{Blocks: sourceChain.Blocks[request.From:]})
	if err != nil {
		t.Fatal(err)
	}
	if !restarted.handleMessage(p, Message{Type: "blocks", Payload: blocksPayload}) {
		t.Fatal("restarted node rejected remaining block batch")
	}
	readWire("getblocks")
	donePayload, _ := json.Marshal(map[string]bool{"complete": true})
	if !restarted.handleMessage(p, Message{Type: "syncdone", Payload: donePayload}) {
		t.Fatal("restarted node failed full sync activation")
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
