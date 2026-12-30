package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestSearchNonceUsesDOCUV2ConsensusHash(t *testing.T) {
	template := utxoblock.BlockV2{
		Version: 2, Height: 1, Timestamp: 1,
		PreviousHash: strings.Repeat("0", 64),
		MerkleRoot:   strings.Repeat("0", 64),
		Difficulty:   0,
	}
	var hashes atomic.Uint64
	got, err := searchNonce(context.Background(), template, 4, &hashes)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hash != got.CalculateHash() {
		t.Fatalf("miner hash %s does not match DOCU V2 consensus hash %s", got.Hash, got.CalculateHash())
	}
	if got.Nonce < template.Nonce {
		t.Fatalf("nonce moved backwards: got %d", got.Nonce)
	}
	if hashes.Load() == 0 {
		t.Fatal("expected at least one hash attempt")
	}
}

func TestNewAPIClientRejectsRemotePlainHTTP(t *testing.T) {
	_, err := newAPIClient("http://192.0.2.10:18335", strings.Repeat("x", 32))
	if err == nil {
		t.Fatal("expected remote plaintext HTTP to be rejected")
	}
}

func TestNewAPIClientAllowsLoopbackHTTP(t *testing.T) {
	if _, err := newAPIClient("http://127.0.0.1:18335", strings.Repeat("x", 32)); err != nil {
		t.Fatalf("loopback HTTP should be allowed for local development: %v", err)
	}
}
