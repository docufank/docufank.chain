package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

type sqlLifecycleTestSigner struct {
	public  ed25519.PublicKey
	private ed25519.PrivateKey
}

func (s sqlLifecycleTestSigner) PublicKey() ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), s.public...)
}

func (s sqlLifecycleTestSigner) SignAudit(_ context.Context, message []byte) ([]byte, error) {
	return ed25519.Sign(s.private, message), nil
}

type sqlLifecycleTestValidator struct{}

func (sqlLifecycleTestValidator) ValidatePublicKey(_ KeyAlgorithm, key []byte) error {
	if len(key) == 0 {
		return ErrKeyValidation
	}
	return nil
}

func TestSQLKeyLifecycleStoreRequiresHSMAuditSignerAndValidator(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := sqlLifecycleTestSigner{public: public, private: private}
	if _, err := NewSQLKeyLifecycleStore(nil, sqlLifecycleTestValidator{}, signer); !errors.Is(err, ErrKeyLifecycleStoreUnavailable) {
		t.Fatalf("expected missing database rejection, got %v", err)
	}
	if _, err := NewSQLKeyLifecycleStore(nil, nil, signer); !errors.Is(err, ErrKeyLifecycleStoreUnavailable) {
		t.Fatalf("expected missing validator rejection, got %v", err)
	}
	if _, err := NewSQLKeyLifecycleStore(nil, sqlLifecycleTestValidator{}, nil); !errors.Is(err, ErrKeyLifecycleStoreUnavailable) {
		t.Fatalf("expected missing audit signer rejection, got %v", err)
	}
}

func TestSQLKeyLifecycleAuditEventValidation(t *testing.T) {
	digest := keyOperationDigest("bank-01", "key-01", KeyAlgorithmBIP340, KeyStatePending)
	event := KeyAuditEvent{
		At: time.Unix(1_800_000_000, 0).UTC(), OperationID: "provision-01",
		ParticipantID: "bank-01", KeyID: "key-01", Algorithm: KeyAlgorithmBIP340,
		To: KeyStatePending, DigestSHA256: fmtHex(digest[:]),
		ApproverIDs: [2]string{"operator-a", "operator-b"},
	}
	if err := validateKeyAuditEvent(event); err != nil {
		t.Fatalf("valid dual-approved key event rejected: %v", err)
	}
	event.ApproverIDs[1] = event.ApproverIDs[0]
	if !errors.Is(validateKeyAuditEvent(event), ErrDualApprovalRequired) {
		t.Fatal("audit event with duplicate approver IDs must be rejected")
	}
	event.ApproverIDs = [2]string{"operator-a", "operator-b"}
	event.DigestSHA256 = "not-a-digest"
	if !errors.Is(validateKeyAuditEvent(event), ErrKeyOperationInput) {
		t.Fatal("audit event with malformed digest must be rejected")
	}
}
