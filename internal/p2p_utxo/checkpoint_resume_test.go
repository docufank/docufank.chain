package p2p_utxo

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

// TestHandshakeResumesFromDurableCheckpoint verifies the restart path used by
// the real version/verack handshake. A partial checkpoint is accepted only as
// a download hint; the node requests the next missing height and still relies
// on complete consensus replay before activation.
func TestHandshakeResumesFromDurableCheckpoint(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "node-v2.json")
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(databasePath, genesis); err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(genesis, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()

	remote := buildTestChain(t, 3, 0)
	staged := append([]utxoblock.BlockV2(nil), remote.Blocks[:2]...)
	checkpoint := &SyncCheckpoint{
		Version:      SyncCheckpointVersion,
		NetworkID:    NetworkID,
		GenesisHash:  genesis.GenesisHash,
		RemoteHeight: uint64(len(remote.Blocks) - 1),
		RemoteTip:    remote.Blocks[len(remote.Blocks)-1].Hash,
		NextHeight:   uint64(len(staged)),
		Blocks:       staged,
	}
	checkpointPath := databasePath + ".sync-checkpoint"
	if err := SaveSyncCheckpoint(checkpointPath, checkpoint); err != nil {
		t.Fatalf("save partial durable checkpoint: %v", err)
	}

	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	p := &peer{
		conn:         serverConn,
		versionSeen:  true,
		remoteHeight: checkpoint.RemoteHeight,
		remoteTip:    checkpoint.RemoteTip,
	}

	type received struct {
		message Message
		err     error
	}
	messages := make(chan received, 2)
	go func() {
		defer serverConn.Close()
		scanner := bufio.NewScanner(clientConn)
		for count := 0; count < 2 && scanner.Scan(); count++ {
			var message Message
			if err := strictJSON(scanner.Bytes(), &message); err != nil {
				messages <- received{err: err}
				return
			}
			messages <- received{message: message}
		}
		if err := scanner.Err(); err != nil {
			messages <- received{err: err}
		}
	}()

	payload, err := json.Marshal(map[string]bool{"accepted": true})
	if err != nil {
		t.Fatal(err)
	}
	if !node.handleMessage(p, Message{Type: "verack", Payload: payload}) {
		t.Fatal("version acknowledgement did not initiate checkpoint recovery")
	}

	first := <-messages
	if first.err != nil {
		t.Fatalf("read getpeers message: %v", first.err)
	}
	if first.message.Type != "getpeers" {
		t.Fatalf("first outgoing message = %q, want getpeers", first.message.Type)
	}
	second := <-messages
	if second.err != nil {
		t.Fatalf("read getblocks message: %v", second.err)
	}
	if second.message.Type != "getblocks" {
		t.Fatalf("second outgoing message = %q, want getblocks", second.message.Type)
	}
	var request GetBlocksPayload
	if err := strictJSON(second.message.Payload, &request); err != nil {
		t.Fatalf("decode resumed getblocks request: %v", err)
	}
	if request.From != checkpoint.NextHeight {
		t.Fatalf("resumed sync requested height %d, want checkpoint next height %d", request.From, checkpoint.NextHeight)
	}

	p.mu.Lock()
	gotBlocks := len(p.syncBlocks)
	active := p.syncActive
	p.mu.Unlock()
	if !active || gotBlocks != len(staged) {
		t.Fatalf("restored sync state active=%t blocks=%d, want active with %d staged blocks", active, gotBlocks, len(staged))
	}
}

func TestHandshakeRejectsStaleCheckpointAndRestartsAtGenesis(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "node-v2.json")
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(databasePath, genesis); err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(genesis, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()

	remote := buildTestChain(t, 3, 0)
	stale := &SyncCheckpoint{
		Version:      SyncCheckpointVersion,
		NetworkID:    NetworkID,
		GenesisHash:  genesis.GenesisHash,
		RemoteHeight: uint64(len(remote.Blocks) - 1),
		RemoteTip:    "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		NextHeight:   2,
		Blocks:       append([]utxoblock.BlockV2(nil), remote.Blocks[:2]...),
	}
	checkpointPath := databasePath + ".sync-checkpoint"
	if err := SaveSyncCheckpoint(checkpointPath, stale); err != nil {
		t.Fatalf("save syntactically valid stale checkpoint: %v", err)
	}

	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	p := &peer{conn: serverConn, versionSeen: true, remoteHeight: stale.RemoteHeight, remoteTip: remote.Blocks[len(remote.Blocks)-1].Hash}
	messages := make(chan Message, 2)
	go func() {
		defer serverConn.Close()
		scanner := bufio.NewScanner(clientConn)
		for count := 0; count < 2 && scanner.Scan(); count++ {
			var message Message
			if strictJSON(scanner.Bytes(), &message) != nil {
				return
			}
			messages <- message
		}
	}()

	payload, err := json.Marshal(map[string]bool{"accepted": true})
	if err != nil {
		t.Fatal(err)
	}
	if !node.handleMessage(p, Message{Type: "verack", Payload: payload}) {
		t.Fatal("handshake did not restart sync after rejecting stale checkpoint")
	}
	<-messages // getpeers
	requestMessage := <-messages
	if requestMessage.Type != "getblocks" {
		t.Fatalf("second outgoing message = %q, want getblocks", requestMessage.Type)
	}
	var request GetBlocksPayload
	if err := strictJSON(requestMessage.Payload, &request); err != nil {
		t.Fatal(err)
	}
	if request.From != 1 {
		t.Fatalf("stale checkpoint resume began at height %d; want Genesis successor height 1", request.From)
	}
	if _, err := os.Stat(checkpointPath); !os.IsNotExist(err) {
		t.Fatalf("stale checkpoint was not deleted; stat error=%v", err)
	}
	p.mu.Lock()
	gotBlocks := len(p.syncBlocks)
	gotGenesisHash := ""
	if gotBlocks > 0 {
		gotGenesisHash = p.syncBlocks[0].Hash
	}
	p.mu.Unlock()
	if gotBlocks != 1 || gotGenesisHash != genesis.Blocks[0].Hash {
		t.Fatalf("stale checkpoint blocks leaked into new sync session: count=%d", gotBlocks)
	}
}

func TestHandshakeRejectsCorruptCheckpointAndRestartsAtGenesis(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "node-v2.json")
	genesis, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveV2(databasePath, genesis); err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(genesis, databasePath, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()

	checkpointPath := databasePath + ".sync-checkpoint"
	if err := os.WriteFile(checkpointPath, []byte("{truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	p := &peer{conn: serverConn, versionSeen: true, remoteHeight: 2, remoteTip: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	messages := make(chan Message, 2)
	go func() {
		defer serverConn.Close()
		scanner := bufio.NewScanner(clientConn)
		for count := 0; count < 2 && scanner.Scan(); count++ {
			var message Message
			if strictJSON(scanner.Bytes(), &message) != nil {
				return
			}
			messages <- message
		}
	}()
	payload, err := json.Marshal(map[string]bool{"accepted": true})
	if err != nil {
		t.Fatal(err)
	}
	if !node.handleMessage(p, Message{Type: "verack", Payload: payload}) {
		t.Fatal("handshake did not recover from corrupt checkpoint")
	}
	<-messages
	requestMessage := <-messages
	var request GetBlocksPayload
	if requestMessage.Type != "getblocks" || strictJSON(requestMessage.Payload, &request) != nil {
		t.Fatalf("unexpected recovery request: %#v", requestMessage)
	}
	if request.From != 1 {
		t.Fatalf("corrupt checkpoint resume began at height %d; want 1", request.From)
	}
	if _, err := os.Stat(checkpointPath); !os.IsNotExist(err) {
		t.Fatalf("corrupt checkpoint was not deleted; stat error=%v", err)
	}
}
