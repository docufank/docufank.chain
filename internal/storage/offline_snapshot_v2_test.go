package storage

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func genesisOnlySnapshot(t *testing.T) (*DatabaseV2, []byte, SnapshotAnchorV2) {
	t.Helper()
	db, err := BuildDatabaseV2FromBlocks(
		mustGenesisBlockList(t),
		ConsensusDifficultyRuleV2,
	)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	encoded, err := EncodeOfflineSnapshotV2(db, now)
	if err != nil {
		t.Fatal(err)
	}
	tip := db.Blocks[len(db.Blocks)-1]
	anchor := SnapshotAnchorV2{
		NetworkID: OfflineSnapshotV2NetworkID,
		Height:    tip.Height,
		BlockHash: tip.Hash,
	}
	return db, encoded, anchor
}

func mustGenesisBlockList(t *testing.T) []utxoblock.BlockV2 {
	t.Helper()
	genesis, err := utxoblock.GenesisBlockV2()
	if err != nil {
		t.Fatal(err)
	}
	return []utxoblock.BlockV2{*genesis}
}

func TestVerifyOfflineSnapshotV2Genesis(t *testing.T) {
	_, encoded, anchor := genesisOnlySnapshot(t)
	verified, err := VerifyOfflineSnapshotV2(
		encoded, anchor, ConsensusDifficultyRuleV2, time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("verify valid offline snapshot: %v", err)
	}
	if len(verified.Blocks) != 1 || verified.Blocks[0].Hash != utxoblock.GenesisHashV2 {
		t.Fatal("verified snapshot does not contain expected Genesis")
	}
}

func TestVerifyOfflineSnapshotV2RequiresIndependentAnchor(t *testing.T) {
	_, encoded, anchor := genesisOnlySnapshot(t)
	anchor.BlockHash = strings.Repeat("a", 64)
	if _, err := VerifyOfflineSnapshotV2(encoded, anchor, ConsensusDifficultyRuleV2, time.Now()); err == nil {
		t.Fatal("expected anchor mismatch rejection")
	}
	anchor.NetworkID = "attacker-network"
	if _, err := VerifyOfflineSnapshotV2(encoded, anchor, ConsensusDifficultyRuleV2, time.Now()); err == nil {
		t.Fatal("expected anchor network rejection")
	}
}

func TestVerifyOfflineSnapshotV2RejectsTamperedCachedUTXO(t *testing.T) {
	db, _, anchor := genesisOnlySnapshot(t)
	db.UTXOs[0].Output.Value++
	encoded, err := EncodeOfflineSnapshotV2(db, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyOfflineSnapshotV2(encoded, anchor, ConsensusDifficultyRuleV2, time.Now()); err == nil {
		t.Fatal("expected tampered cached UTXO rejection")
	}
}

func TestVerifyOfflineSnapshotV2RejectsTamperedTipAndHistory(t *testing.T) {
	db, _, anchor := genesisOnlySnapshot(t)
	db.Blocks[0].Timestamp++
	encoded, err := EncodeOfflineSnapshotV2(db, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyOfflineSnapshotV2(encoded, anchor, ConsensusDifficultyRuleV2, time.Now()); err == nil {
		t.Fatal("expected tampered Genesis rejection")
	}
}

func TestVerifyOfflineSnapshotV2RejectsMalformedEnvelopes(t *testing.T) {
	_, encoded, anchor := genesisOnlySnapshot(t)
	now := time.Now().UTC()
	if _, err := VerifyOfflineSnapshotV2(nil, anchor, ConsensusDifficultyRuleV2, now); err == nil {
		t.Fatal("expected empty payload rejection")
	}
	if _, err := VerifyOfflineSnapshotV2(encoded, anchor, nil, now); err == nil {
		t.Fatal("expected missing difficulty rule rejection")
	}
	if _, err := VerifyOfflineSnapshotV2(append(encoded, []byte("{}")...), anchor, ConsensusDifficultyRuleV2, now); err == nil {
		t.Fatal("expected trailing JSON rejection")
	}
	var envelope map[string]any
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		t.Fatal(err)
	}
	withUnknown := strings.TrimSuffix(string(encoded), "}") + `, "unknown": true}`
	if _, err := VerifyOfflineSnapshotV2([]byte(withUnknown), anchor, ConsensusDifficultyRuleV2, now); err == nil {
		t.Fatal("expected unknown field rejection")
	}
}

func TestVerifyOfflineSnapshotV2RejectsDuplicateJSONMembers(t *testing.T) {
	_, encoded, anchor := genesisOnlySnapshot(t)
	withDuplicate := strings.TrimSuffix(string(encoded), "}") +
		`, "network_id": "attacker-network"}`
	if _, err := VerifyOfflineSnapshotV2([]byte(withDuplicate), anchor, ConsensusDifficultyRuleV2, time.Now()); err == nil {
		t.Fatal("expected duplicate JSON member rejection")
	}
}
