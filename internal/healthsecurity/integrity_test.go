package healthsecurity

import (
	"crypto/sha256"
	"testing"
	"time"
)

func TestIntegrityCommitmentVerifiesAndDetectsChange(t *testing.T) {
	input := IntegrityInput{TenantRef: "hospital-a", ResourceRef: "record-pseudo", ResourceClass: "medical_record", Version: 1, ContentDigest: func() []byte { s := sha256.Sum256([]byte("synthetic record digest")); return s[:] }(), RecordedAt: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)}
	commitment, err := CreateIntegrityCommitment(input)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := VerifyIntegrityCommitment(input, commitment)
	if err != nil || !ok {
		t.Fatalf("expected valid commitment, ok=%v err=%v", ok, err)
	}
	input.Version++
	ok, err = VerifyIntegrityCommitment(input, commitment)
	if err != nil || ok {
		t.Fatalf("changed version must not verify, ok=%v err=%v", ok, err)
	}
}
