package block

import (
	"strings"
	"testing"
)

func TestNewChecked(t *testing.T) {
	b, err := NewChecked(1, "previous-hash", "document-hash", 2)
	if err != nil {
		t.Fatal(err)
	}

	if b.Index != 1 {
		t.Fatalf("index: got %d, want 1", b.Index)
	}

	if err := b.ValidateProofOfWork(); err != nil {
		t.Fatalf("invalid proof of work: %v", err)
	}
}

func TestNewCheckedRejectNegativeDifficulty(t *testing.T) {
	_, err := NewChecked(1, "previous", "document", -1)
	if err == nil {
		t.Fatal("expected negative difficulty error")
	}
}

func TestNewCheckedRejectExcessiveDifficulty(t *testing.T) {
	_, err := NewChecked(1, "previous", "document", MaxDifficulty+1)
	if err == nil {
		t.Fatal("expected excessive difficulty error")
	}
}

func TestNewCheckedRejectNegativeIndex(t *testing.T) {
	_, err := NewChecked(-1, "previous", "document", 1)
	if err == nil {
		t.Fatal("expected negative index error")
	}
}

func TestValidateProofOfWorkRejectTamperedHash(t *testing.T) {
	b, err := NewChecked(1, "previous", "document", 1)
	if err != nil {
		t.Fatal(err)
	}

	b.Hash = strings.Repeat("0", 64)

	if err := b.ValidateProofOfWork(); err == nil {
		t.Fatal("expected hash mismatch error")
	}
}

func TestCalculateHashDeterministic(t *testing.T) {
	b := Block{
		Index:      1,
		Timestamp:  123456789,
		PrevHash:   "previous",
		DocHash:    "document",
		Nonce:      10,
		Difficulty: 1,
	}

	first := b.CalculateHash()
	second := b.CalculateHash()

	if first != second {
		t.Fatal("hash calculation is not deterministic")
	}
}
