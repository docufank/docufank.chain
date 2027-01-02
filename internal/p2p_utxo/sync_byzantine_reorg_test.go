package p2p_utxo

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func newRecoveryTestNode(t *testing.T, db *storage.DatabaseV2) (*Node, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "recovery-node.json")
	if err := storage.SaveV2(path, db); err != nil {
		t.Fatal(err)
	}
	node, err := NewNode(db, path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = node.Close() })
	return node, path
}

func TestRecoveryRejectsConsensusInvalidPeerChain(t *testing.T) {
	local := buildTestChain(t, 1, 0)
	node, path := newRecoveryTestNode(t, local)

	malicious := buildTestChain(t, 1, 100)
	// The header and PoW will be valid, but the coinbase exceeds the
	// consensus subsidy. A peer cannot make invalid issuance acceptable
	// merely by supplying a correctly mined header.
	malicious.Blocks[1].Transactions[0].Outputs[0].Value++
	if err := malicious.Blocks[1].Mine(); err != nil {
		t.Fatalf("remine malicious block: %v", err)
	}
	peer := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), malicious.Blocks...),
		remoteHeight: 1,
		remoteTip:    malicious.Blocks[1].Hash,
	}
	if node.completeSync(peer) {
		t.Fatal("consensus-invalid peer chain was accepted")
	}
	if got, want := node.Height(), uint64(1); got != want {
		t.Fatalf("active height changed to %d, want %d", got, want)
	}
	persisted, _, err := storage.LoadV2Verified(path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("active database became invalid: %v", err)
	}
	if persisted.Blocks[1].Hash != local.Blocks[1].Hash {
		t.Fatal("invalid peer chain replaced the active chain")
	}
}

func TestRecoveryKeepsActiveForkWhenCumulativeWorkIsEqual(t *testing.T) {
	local := buildTestChain(t, 1, 0)
	peerChain := buildTestChain(t, 1, 100)
	if local.Blocks[1].Hash == peerChain.Blocks[1].Hash {
		t.Fatal("test setup did not create distinct equal-work forks")
	}
	node, path := newRecoveryTestNode(t, local)

	candidate := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), peerChain.Blocks...),
		remoteHeight: 1,
		remoteTip:    peerChain.Blocks[1].Hash,
	}
	if !node.completeSync(candidate) {
		t.Fatal("valid equal-work sync should finish without activating the candidate")
	}
	if got := node.db.Blocks[1].Hash; got != local.Blocks[1].Hash {
		t.Fatalf("equal-work fork replaced active block: got %s want %s", got, local.Blocks[1].Hash)
	}
	persisted, _, err := storage.LoadV2Verified(path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("active database failed replay after equal-work sync: %v", err)
	}
	if persisted.Blocks[1].Hash != local.Blocks[1].Hash {
		t.Fatal("equal-work candidate was persisted")
	}
}

func TestRecoveryReorganizationRestoresExactUTXOState(t *testing.T) {
	local := buildTestChain(t, 1, 100)
	peerChain := buildTestChain(t, 3, 0)
	node, path := newRecoveryTestNode(t, local)

	candidate := &peer{
		syncActive:   true,
		syncBlocks:   append([]utxoblock.BlockV2(nil), peerChain.Blocks...),
		remoteHeight: uint64(len(peerChain.Blocks) - 1),
		remoteTip:    peerChain.Blocks[len(peerChain.Blocks)-1].Hash,
	}
	if !node.completeSync(candidate) {
		t.Fatal("higher-work valid peer chain was not activated")
	}

	persisted, state, err := storage.LoadV2Verified(path, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("reorganized database failed full consensus replay: %v", err)
	}
	if persisted.Blocks[len(persisted.Blocks)-1].Hash != peerChain.Blocks[len(peerChain.Blocks)-1].Hash {
		t.Fatal("node did not activate the higher-work peer tip")
	}
	expected, err := storage.BuildDatabaseV2FromBlocks(peerChain.Blocks, storage.ConsensusDifficultyRuleV2)
	if err != nil {
		t.Fatalf("rebuild expected peer state: %v", err)
	}
	if !reflect.DeepEqual(persisted.UTXOs, expected.UTXOs) {
		t.Fatal("persisted UTXO snapshot differs from fully replayed winning chain")
	}
	expectedState, err := expected.RestoreConsensusState()
	if err != nil {
		t.Fatalf("restore expected consensus state: %v", err)
	}
	if !reflect.DeepEqual(state.UTXO.Snapshot(), expectedState.UTXO.Snapshot()) {
		t.Fatal("active in-memory UTXO state differs from winning chain replay")
	}
}
