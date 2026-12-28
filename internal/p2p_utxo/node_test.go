package p2p_utxo

import (
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestStrictJSONRejectsUnknownFields(t *testing.T) {
	var payload struct {
		Accepted bool `json:"accepted"`
	}
	if err := strictJSON([]byte(`{"accepted":true,"unexpected":1}`), &payload); err == nil {
		t.Fatal("expected unknown field to be rejected")
	}
}

func TestStrictJSONRejectsTrailingValues(t *testing.T) {
	var payload struct {
		Accepted bool `json:"accepted"`
	}
	if err := strictJSON([]byte(`{"accepted":true} {}`), &payload); err == nil {
		t.Fatal("expected trailing JSON value to be rejected")
	}
}

func TestStrictJSONAcceptsValidPayload(t *testing.T) {
	var payload struct {
		Accepted bool `json:"accepted"`
	}
	if err := strictJSON([]byte(`{"accepted":true}`), &payload); err != nil {
		t.Fatalf("valid payload rejected: %v", err)
	}
	if !payload.Accepted {
		t.Fatal("accepted flag was not decoded")
	}
}

func TestVersionReportsGenesisTipHeight(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2() error = %v", err)
	}

	node, err := NewNode(db, filepath.Join(t.TempDir(), "chain-v2.json"), nil)
	if err != nil {
		t.Fatalf("NewNode() error = %v", err)
	}

	version, err := node.version()
	if err != nil {
		t.Fatalf("version() error = %v", err)
	}
	if version.Height != 0 {
		t.Fatalf("genesis tip height = %d, want 0", version.Height)
	}
	if version.Tip != db.Blocks[0].Hash {
		t.Fatalf("tip = %q, want genesis hash %q", version.Tip, db.Blocks[0].Hash)
	}
}

func TestNodeHeightReportsGenesisAsZero(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatalf("NewDatabaseV2() error = %v", err)
	}

	node, err := NewNode(db, filepath.Join(t.TempDir(), "chain-v2.json"), nil)
	if err != nil {
		t.Fatalf("NewNode() error = %v", err)
	}
	if got := node.Height(); got != 0 {
		t.Fatalf("Height() = %d, want 0", got)
	}
}

func TestValidateRemoteVersionAcceptsGenesisOnlyPeer(t *testing.T) {
	remote := VersionPayload{
		NetworkID:          NetworkID,
		ProtocolVersion:    ProtocolVersion,
		MinProtocolVersion: MinProtocolVersion,
		GenesisHash:        utxoblock.GenesisHashV2,
		Height:             0,
		Tip:                utxoblock.GenesisHashV2,
	}
	if err := validateRemoteVersion(remote); err != nil {
		t.Fatalf("genesis-only peer rejected: %v", err)
	}
}

func TestValidateRemoteVersionRejectsWrongGenesis(t *testing.T) {
	remote := VersionPayload{
		NetworkID:          NetworkID,
		ProtocolVersion:    ProtocolVersion,
		MinProtocolVersion: MinProtocolVersion,
		GenesisHash:        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Tip:                "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if err := validateRemoteVersion(remote); err == nil {
		t.Fatal("peer with wrong Genesis should be rejected")
	}
}

func TestValidatePeerAddress(t *testing.T) {
	valid := []string{"127.0.0.1:18334", "localhost:18334", "[::1]:18334"}
	for _, address := range valid {
		if err := validatePeerAddress(address); err != nil {
			t.Errorf("valid peer address %q rejected: %v", address, err)
		}
	}
	invalid := []string{"", "localhost", "127.0.0.1:0", "127.0.0.1:65536", ":18334"}
	for _, address := range invalid {
		if err := validatePeerAddress(address); err == nil {
			t.Errorf("invalid peer address %q accepted", address)
		}
	}
}
