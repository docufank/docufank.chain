package healthsecurity

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

var ErrInvalidCommitmentInput = errors.New("healthsecurity: invalid integrity commitment input")

type IntegrityInput struct {
	TenantRef     string
	ResourceRef   string
	ResourceClass string
	Version       uint64
	ContentDigest []byte
	RecordedAt    time.Time
}

// CreateIntegrityCommitment creates a domain-separated SHA-256 commitment
// over pseudonymous metadata and a precomputed content digest. It never
// accepts raw patient records or clinical payload bytes.
func CreateIntegrityCommitment(input IntegrityInput) (string, error) {
	if !validOpaqueRef(input.TenantRef) || !validOpaqueRef(input.ResourceRef) ||
		input.ResourceClass == "" || len(input.ResourceClass) > 64 ||
		input.Version == 0 || len(input.ContentDigest) != sha256.Size || input.RecordedAt.IsZero() {
		return "", ErrInvalidCommitmentInput
	}
	h := sha256.New()
	writeCommitmentField(h, []byte("docufank-health-integrity-commitment-v1"))
	writeCommitmentField(h, []byte(input.TenantRef))
	writeCommitmentField(h, []byte(input.ResourceRef))
	writeCommitmentField(h, []byte(input.ResourceClass))
	writeCommitmentField(h, []byte(fmt.Sprintf("%d", input.Version)))
	writeCommitmentField(h, input.ContentDigest)
	writeCommitmentField(h, []byte(input.RecordedAt.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyIntegrityCommitment compares a recomputed commitment in constant time.
func VerifyIntegrityCommitment(input IntegrityInput, expectedHex string) (bool, error) {
	expected, err := hex.DecodeString(expectedHex)
	if err != nil || len(expected) != sha256.Size {
		return false, ErrInvalidCommitmentInput
	}
	actualHex, err := CreateIntegrityCommitment(input)
	if err != nil {
		return false, err
	}
	actual, _ := hex.DecodeString(actualHex)
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

type byteWriter interface { Write([]byte) (int, error) }

func writeCommitmentField(w byteWriter, value []byte) {
	var size [4]byte
	size[0] = byte(len(value) >> 24)
	size[1] = byte(len(value) >> 16)
	size[2] = byte(len(value) >> 8)
	size[3] = byte(len(value))
	_, _ = w.Write(size[:])
	_, _ = w.Write(value)
}
