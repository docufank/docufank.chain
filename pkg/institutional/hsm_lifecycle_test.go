package institutional

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type lifecycleApprovalVerifier struct{ err error }

func (v lifecycleApprovalVerifier) VerifyApproval(context.Context, Approval) error { return v.err }

type lifecycleStore struct {
	mu      sync.Mutex
	version uint64
	records []InstitutionalKeyRecord
	events  []KeyAuditEvent
	fail    error
}

func (s *lifecycleStore) Load(ctx context.Context) (uint64, []InstitutionalKeyRecord, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version, cloneKeyRecords(s.records), nil
}

func (s *lifecycleStore) Commit(ctx context.Context, expected uint64, records []InstitutionalKeyRecord, event KeyAuditEvent) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.version, s.fail
	}
	if expected != s.version {
		return s.version, ErrKeyStoreConflict
	}
	s.records = cloneKeyRecords(records)
	s.events = append(s.events, event)
	s.version++
	return s.version, nil
}

func (s *lifecycleStore) WithActiveKey(ctx context.Context, participantID, keyID string, algorithm KeyAlgorithm, fn func(InstitutionalKeyRecord) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.KeyID == keyID && record.ParticipantID == participantID {
			if record.State != KeyStateActive || record.Algorithm != algorithm {
				return ErrKeyNotActive
			}
			return fn(cloneKeyRecord(record))
		}
	}
	return ErrKeyNotFound
}

type lifecycleHSM struct {
	publicKey []byte
	signature []byte
	healthErr error
	genErr    error
	signErr   error
	keyID     string
	algorithm KeyAlgorithm
	enabled   bool
}

func (h *lifecycleHSM) Health(context.Context) error { return h.healthErr }

func (h *lifecycleHSM) GenerateKey(_ context.Context, request HSMGenerateRequest) (HSMGeneratedKey, error) {
	if h.genErr != nil {
		return HSMGeneratedKey{}, h.genErr
	}
	h.keyID, h.algorithm = request.KeyID, request.Algorithm
	return HSMGeneratedKey{KeyID: request.KeyID, Algorithm: request.Algorithm, PublicKey: append([]byte(nil), h.publicKey...)}, nil
}

func (h *lifecycleHSM) SetKeyEnabled(_ context.Context, _ string, _ KeyAlgorithm, enabled bool) error {
	h.enabled = enabled
	return nil
}

func (h *lifecycleHSM) PublicKey(context.Context, string, KeyAlgorithm) ([]byte, error) {
	return append([]byte(nil), h.publicKey...), nil
}

func (h *lifecycleHSM) Sign(context.Context, string, KeyAlgorithm, []byte) ([]byte, error) {
	if h.signErr != nil {
		return nil, h.signErr
	}
	return append([]byte(nil), h.signature...), nil
}

type lifecycleKeyValidator struct{ err error }

func (v lifecycleKeyValidator) ValidatePublicKey(_ KeyAlgorithm, key []byte) error {
	if v.err != nil {
		return v.err
	}
	if len(key) != 32 {
		return errors.New("test public key must be 32 bytes")
	}
	return nil
}

type lifecycleSignatureVerifier struct{ err error }

func (v lifecycleSignatureVerifier) Verify(_ KeyAlgorithm, publicKey, digest, signature []byte) error {
	if v.err != nil {
		return v.err
	}
	if len(publicKey) != 32 || len(digest) != 32 || string(signature) != "valid-signature" {
		return errors.New("invalid test signature")
	}
	return nil
}

func lifecycleApprovals(participant, keyID, operation string, algorithm KeyAlgorithm, target KeyState, now time.Time) [2]Approval {
	digest := keyOperationDigest(participant, keyID, algorithm, target)
	base := Approval{
		ParticipantID: participant, OperationID: operation,
		DigestHex: fmtHex(digest[:]), ApproverID: "operator-a",
		ExpiresAt: now.Add(time.Minute), Signature: []byte{1},
	}
	second := base
	second.ApproverID = "operator-b"
	return [2]Approval{base, second}
}

func newLifecycleManager(t *testing.T, store *lifecycleStore, hsm *lifecycleHSM) *KeyLifecycleManager {
	t.Helper()
	manager, err := NewKeyLifecycleManager(
		context.Background(), store, hsm, lifecycleApprovalVerifier{},
		lifecycleKeyValidator{}, lifecycleSignatureVerifier{},
	)
	if err != nil {
		t.Fatal(err)
	}
	manager.now = func() time.Time { return time.Unix(1_800_000_000, 0).UTC() }
	return manager
}

func TestHSMKeyLifecycleProvisionActivateSignAndRevoke(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := &lifecycleStore{}
	hsm := &lifecycleHSM{publicKey: make([]byte, 32), signature: []byte("valid-signature")}
	manager := newLifecycleManager(t, store, hsm)

	pending, err := manager.ProvisionKey(
		context.Background(), "bank-01", "signing-key-v1", "provision-01",
		KeyAlgorithmBIP340,
		lifecycleApprovals("bank-01", "signing-key-v1", "provision-01", KeyAlgorithmBIP340, KeyStatePending, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	if pending.State != KeyStatePending || len(pending.PublicKey) != 32 {
		t.Fatalf("unexpected provisioned key: %+v", pending)
	}

	active, err := manager.TransitionKey(
		context.Background(), "bank-01", pending.KeyID, "activate-01", KeyStateActive,
		lifecycleApprovals("bank-01", pending.KeyID, "activate-01", KeyAlgorithmBIP340, KeyStateActive, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	if active.State != KeyStateActive || active.ActivatedAt.IsZero() || !hsm.enabled {
		t.Fatalf("key did not activate in durable state and HSM: %+v enabled=%v", active, hsm.enabled)
	}
	signature, err := manager.Sign(context.Background(), "bank-01", pending.KeyID, KeyAlgorithmBIP340, make([]byte, 32))
	if err != nil || string(signature) != "valid-signature" {
		t.Fatalf("HSM signing failed: signature=%q err=%v", signature, err)
	}

	revoked, err := manager.TransitionKey(
		context.Background(), "bank-01", pending.KeyID, "revoke-01", KeyStateRevoked,
		lifecycleApprovals("bank-01", pending.KeyID, "revoke-01", KeyAlgorithmBIP340, KeyStateRevoked, now),
	)
	if err != nil || revoked.State != KeyStateRevoked || hsm.enabled {
		t.Fatalf("revoke failed: %+v enabled=%v err=%v", revoked, hsm.enabled, err)
	}
	if _, err := manager.Sign(context.Background(), "bank-01", pending.KeyID, KeyAlgorithmBIP340, make([]byte, 32)); !errors.Is(err, ErrKeyNotActive) {
		t.Fatalf("revoked key must not sign, got %v", err)
	}
	if len(store.events) != 3 {
		t.Fatalf("expected three atomic audit events, got %d", len(store.events))
	}
	for _, event := range store.events {
		if event.ApproverIDs[0] != "operator-a" || event.ApproverIDs[1] != "operator-b" || event.DigestSHA256 == "" {
			t.Fatalf("audit event is missing dual-approval evidence: %+v", event)
		}
	}
}

func TestHSMKeyLifecycleRequiresDualApprovalAndRejectsInvalidTransitions(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := &lifecycleStore{}
	hsm := &lifecycleHSM{publicKey: make([]byte, 32)}
	manager := newLifecycleManager(t, store, hsm)
	approvals := lifecycleApprovals("bank-01", "key-01", "provision-01", KeyAlgorithmBIP340, KeyStatePending, now)
	approvals[1].ApproverID = approvals[0].ApproverID
	if _, err := manager.ProvisionKey(context.Background(), "bank-01", "key-01", "provision-01", KeyAlgorithmBIP340, approvals); !errors.Is(err, ErrDualApprovalRequired) {
		t.Fatalf("expected dual-approval rejection, got %v", err)
	}
	if hsm.keyID != "" {
		t.Fatal("HSM must not be called before approvals pass")
	}

	pending, err := manager.ProvisionKey(
		context.Background(), "bank-01", "key-01", "provision-01", KeyAlgorithmBIP340,
		lifecycleApprovals("bank-01", "key-01", "provision-01", KeyAlgorithmBIP340, KeyStatePending, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.TransitionKey(
		context.Background(), "bank-01", pending.KeyID, "retire-pending", KeyStateRetired,
		lifecycleApprovals("bank-01", pending.KeyID, "retire-pending", KeyAlgorithmBIP340, KeyStateRetired, now),
	); !errors.Is(err, ErrKeyStateConflict) {
		t.Fatalf("pending key cannot retire directly, got %v", err)
	}
}

func TestHSMKeyLifecycleFailsClosedWithoutSoftwareFallback(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := &lifecycleStore{}
	hsm := &lifecycleHSM{publicKey: make([]byte, 32), signErr: errors.New("HSM disconnected")}
	manager := newLifecycleManager(t, store, hsm)
	_, err := manager.ProvisionKey(
		context.Background(), "bank-01", "key-01", "provision-01", KeyAlgorithmBIP340,
		lifecycleApprovals("bank-01", "key-01", "provision-01", KeyAlgorithmBIP340, KeyStatePending, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.TransitionKey(
		context.Background(), "bank-01", "key-01", "activate-01", KeyStateActive,
		lifecycleApprovals("bank-01", "key-01", "activate-01", KeyAlgorithmBIP340, KeyStateActive, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Sign(context.Background(), "bank-01", "key-01", KeyAlgorithmBIP340, make([]byte, 32)); !errors.Is(err, ErrHSMOperation) {
		t.Fatalf("expected HSM error with no fallback, got %v", err)
	}
}

func TestHSMKeyLifecycleDetectsPublicKeyMismatchAndOrphanedProvision(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	store := &lifecycleStore{}
	hsm := &lifecycleHSM{publicKey: make([]byte, 32), signature: []byte("valid-signature")}
	manager := newLifecycleManager(t, store, hsm)
	_, err := manager.ProvisionKey(
		context.Background(), "bank-01", "key-01", "provision-01", KeyAlgorithmBIP340,
		lifecycleApprovals("bank-01", "key-01", "provision-01", KeyAlgorithmBIP340, KeyStatePending, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.TransitionKey(
		context.Background(), "bank-01", "key-01", "activate-01", KeyStateActive,
		lifecycleApprovals("bank-01", "key-01", "activate-01", KeyAlgorithmBIP340, KeyStateActive, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	hsm.publicKey = append([]byte(nil), hsm.publicKey...)
	hsm.publicKey[0] = 1
	if _, err := manager.Sign(context.Background(), "bank-01", "key-01", KeyAlgorithmBIP340, make([]byte, 32)); !errors.Is(err, ErrHSMKeyMismatch) {
		t.Fatalf("expected HSM public-key mismatch, got %v", err)
	}

	store2 := &lifecycleStore{fail: errors.New("durable database unavailable")}
	manager2 := newLifecycleManager(t, store2, &lifecycleHSM{publicKey: make([]byte, 32)})
	if _, err := manager2.ProvisionKey(
		context.Background(), "bank-01", "key-02", "provision-02", KeyAlgorithmBIP340,
		lifecycleApprovals("bank-01", "key-02", "provision-02", KeyAlgorithmBIP340, KeyStatePending, now),
	); !errors.Is(err, ErrOrphanedHSMKey) {
		t.Fatalf("expected orphaned HSM key warning, got %v", err)
	}
}

type lifecycleAuditVerifierStore struct {
	*lifecycleStore
	auditErr error
}

func (s *lifecycleAuditVerifierStore) VerifyAuditChain(context.Context) error {
	return s.auditErr
}

func TestHSMKeyLifecycleVerifiesAuditChainBeforeLoadingKeys(t *testing.T) {
	want := errors.New("tampered SQL audit chain")
	store := &lifecycleAuditVerifierStore{lifecycleStore: &lifecycleStore{}, auditErr: want}
	hsm := &lifecycleHSM{publicKey: make([]byte, 32)}
	_, err := NewKeyLifecycleManager(
		context.Background(), store, hsm, lifecycleApprovalVerifier{},
		lifecycleKeyValidator{}, lifecycleSignatureVerifier{},
	)
	if !errors.Is(err, want) {
		t.Fatalf("expected audit verification failure before startup, got %v", err)
	}
}
