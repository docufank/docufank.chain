package bankingbridge

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type KeyLifecycle string

const (
	KeyPending KeyLifecycle = "pending"
	KeyActive  KeyLifecycle = "active"
	KeyRetired KeyLifecycle = "retired"
	KeyRevoked KeyLifecycle = "revoked"
)

type InstitutionalApproval struct {
	ActorID    string
	ApprovalID string
	Signature  []byte
}

type ApprovalVerifier interface {
	VerifyKeyOperation(context.Context, string, string, string, []InstitutionalApproval) error
}

type InstitutionalKeyMetadata struct {
	KeyID         string
	ParticipantID string
	Scheme        string
	PublicKey     []byte
	State         KeyLifecycle
	ActivatedAt   time.Time
	RetiredAt     time.Time
	RevokedAt     time.Time
}

type InstitutionalKeyManager struct {
	HSM       HSM
	Registry  *KeyRegistry
	Approvals ApprovalVerifier

	mu   sync.RWMutex
	keys map[string]InstitutionalKeyMetadata
}

func NewInstitutionalKeyManager(hsm HSM, registry *KeyRegistry, approvals ApprovalVerifier) (*InstitutionalKeyManager, error) {
	if hsm == nil || registry == nil || approvals == nil {
		return nil, errors.New("HSM, key registry, and institutional approval verifier are required")
	}
	return &InstitutionalKeyManager{HSM: hsm, Registry: registry, Approvals: approvals, keys: make(map[string]InstitutionalKeyMetadata)}, nil
}

func validateApprovals(approvals []InstitutionalApproval) error {
	if len(approvals) < 2 {
		return errors.New("institutional key operations require at least two approvals")
	}
	actors := make(map[string]struct{}, len(approvals))
	ids := make(map[string]struct{}, len(approvals))
	for _, approval := range approvals {
		if approval.ActorID == "" || approval.ApprovalID == "" || len(approval.Signature) == 0 {
			return errors.New("each institutional approval must contain actor, ID, and signature")
		}
		if _, exists := actors[approval.ActorID]; exists {
			return errors.New("dual control requires two distinct approvers")
		}
		if _, exists := ids[approval.ApprovalID]; exists {
			return errors.New("approval IDs must be unique")
		}
		actors[approval.ActorID] = struct{}{}
		ids[approval.ApprovalID] = struct{}{}
	}
	return nil
}

// Activate provisions a key that already exists inside the HSM. The method
// retrieves only public material. Private key bytes are never exported.
func (m *InstitutionalKeyManager) Activate(ctx context.Context, participantID, keyID, scheme string, approvals []InstitutionalApproval) (InstitutionalKeyMetadata, error) {
	if m == nil || participantID == "" || keyID == "" {
		return InstitutionalKeyMetadata{}, errors.New("key manager, participant ID, and key ID are required")
	}
	if scheme != SchemeBIP340 && scheme != SchemeBLSPOP {
		return InstitutionalKeyMetadata{}, fmt.Errorf("unsupported institutional signature scheme %q", scheme)
	}
	if err := validateApprovals(approvals); err != nil {
		return InstitutionalKeyMetadata{}, err
	}
	if err := m.Approvals.VerifyKeyOperation(ctx, participantID, keyID, "activate", approvals); err != nil {
		return InstitutionalKeyMetadata{}, fmt.Errorf("institutional approval verification: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.keys[keyID]; exists {
		return InstitutionalKeyMetadata{}, errors.New("institutional key ID already exists; use a new versioned key ID")
	}
	publicKey, err := m.HSM.PublicKey(ctx, keyID, scheme)
	if err != nil {
		return InstitutionalKeyMetadata{}, fmt.Errorf("read HSM public key: %w", err)
	}
	switch scheme {
	case SchemeBIP340:
		if err := m.Registry.RegisterSchnorr(keyID, publicKey); err != nil {
			return InstitutionalKeyMetadata{}, err
		}
	case SchemeBLSPOP:
		proof, err := m.HSM.Sign(ctx, keyID, SchemeBLSPOP+";"+BLSPopDST, publicKey)
		if err != nil {
			return InstitutionalKeyMetadata{}, fmt.Errorf("HSM BLS proof-of-possession: %w", err)
		}
		if err := m.Registry.RegisterBLS(keyID, publicKey, proof); err != nil {
			return InstitutionalKeyMetadata{}, err
		}
	}
	metadata := InstitutionalKeyMetadata{
		KeyID: keyID, ParticipantID: participantID, Scheme: scheme,
		PublicKey: append([]byte(nil), publicKey...), State: KeyActive, ActivatedAt: time.Now().UTC(),
	}
	m.keys[keyID] = metadata
	return metadata, nil
}

func (m *InstitutionalKeyManager) Retire(ctx context.Context, keyID string, approvals []InstitutionalApproval) error {
	return m.changeState(ctx, keyID, KeyRetired, approvals)
}

func (m *InstitutionalKeyManager) Revoke(ctx context.Context, keyID string, approvals []InstitutionalApproval) error {
	return m.changeState(ctx, keyID, KeyRevoked, approvals)
}

func (m *InstitutionalKeyManager) changeState(ctx context.Context, keyID string, next KeyLifecycle, approvals []InstitutionalApproval) error {
	if m == nil || keyID == "" {
		return errors.New("key manager and key ID are required")
	}
	if err := validateApprovals(approvals); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	metadata, ok := m.keys[keyID]
	if !ok || metadata.State != KeyActive {
		return errors.New("only an active institutional key can be retired or revoked")
	}
	action := string(next)
	if err := m.Approvals.VerifyKeyOperation(ctx, metadata.ParticipantID, keyID, action, approvals); err != nil {
		return fmt.Errorf("institutional approval verification: %w", err)
	}
	metadata.State = next
	now := time.Now().UTC()
	if next == KeyRetired {
		metadata.RetiredAt = now
	}
	if next == KeyRevoked {
		metadata.RevokedAt = now
	}
	// Retired and revoked keys must both stop authorizing new signatures.
	m.Registry.revoke(keyID)
	m.keys[keyID] = metadata
	return nil
}

func (m *InstitutionalKeyManager) Get(keyID string) (InstitutionalKeyMetadata, bool) {
	if m == nil {
		return InstitutionalKeyMetadata{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	metadata, ok := m.keys[keyID]
	metadata.PublicKey = append([]byte(nil), metadata.PublicKey...)
	return metadata, ok
}
