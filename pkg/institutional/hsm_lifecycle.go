package institutional

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

type KeyAlgorithm string

const (
	KeyAlgorithmBIP340 KeyAlgorithm = "BIP340/secp256k1"
	KeyAlgorithmBLSPOP KeyAlgorithm = "BLS12-381/G2-POP-SHA256"
)

type KeyState string

const (
	KeyStatePending   KeyState = "pending"
	KeyStateActive    KeyState = "active"
	KeyStateSuspended KeyState = "suspended"
	KeyStateRetired   KeyState = "retired"
	KeyStateRevoked   KeyState = "revoked"
)

var (
	ErrKeyNotFound       = errors.New("institutional key not found")
	ErrKeyNotActive      = errors.New("institutional key is not active")
	ErrKeyStateConflict  = errors.New("institutional key state conflict")
	ErrKeyStoreConflict  = errors.New("institutional key store version conflict")
	ErrHSMUnavailable    = errors.New("institutional HSM unavailable")
	ErrHSMKeyMismatch    = errors.New("HSM key metadata does not match registered key")
	ErrHSMOperation      = errors.New("institutional HSM operation failed")
	ErrKeyValidation     = errors.New("institutional public key or signature validation failed")
	ErrOrphanedHSMKey    = errors.New("HSM key was generated but durable registration failed; manual reconciliation required")
	ErrKeyOperationInput = errors.New("invalid institutional key operation")
)

// HSMBackend deliberately has no private-key export or software-key fallback
// method. Implementations must keep private material inside an approved HSM.
// GenerateKey must be idempotent for a participant + operation ID and must
// reject reuse of that operation ID with different key parameters.
type HSMBackend interface {
	Health(context.Context) error
	GenerateKey(context.Context, HSMGenerateRequest) (HSMGeneratedKey, error)
	SetKeyEnabled(context.Context, string, KeyAlgorithm, bool) error
	PublicKey(context.Context, string, KeyAlgorithm) ([]byte, error)
	Sign(context.Context, string, KeyAlgorithm, []byte) ([]byte, error)
}

type HSMGenerateRequest struct {
	ParticipantID string
	KeyID         string
	Algorithm     KeyAlgorithm
	OperationID   string
	Enabled       bool
}

type HSMGeneratedKey struct {
	KeyID     string
	Algorithm KeyAlgorithm
	PublicKey []byte
}

type PublicKeyValidator interface {
	ValidatePublicKey(KeyAlgorithm, []byte) error
}

type SignatureVerifier interface {
	Verify(KeyAlgorithm, []byte, []byte, []byte) error
}

// InstitutionalKeyRecord contains public metadata only. It has no field for
// private keys, seeds, PINs, recovery codes, or HSM credentials.
type InstitutionalKeyRecord struct {
	KeyID         string
	ParticipantID string
	Algorithm     KeyAlgorithm
	PublicKey     []byte
	State         KeyState
	CreatedAt     time.Time
	ActivatedAt   time.Time
	UpdatedAt     time.Time
}

type KeyAuditEvent struct {
	At            time.Time
	OperationID   string
	ParticipantID string
	KeyID         string
	Algorithm     KeyAlgorithm
	From          KeyState
	To            KeyState
	DigestSHA256  string
	ApproverIDs   [2]string
}

// KeyLifecycleStore must load a consistent snapshot and atomically commit the
// new snapshot together with its tamper-evident audit event. WithActiveKey must
// hold a read lease/transaction that prevents a lifecycle transition from
// committing until the signing callback returns. A production adapter should
// implement these guarantees with serializable database transactions or an
// equivalent distributed lock/fencing mechanism.
type KeyLifecycleStore interface {
	Load(context.Context) (version uint64, records []InstitutionalKeyRecord, err error)
	Commit(context.Context, uint64, []InstitutionalKeyRecord, KeyAuditEvent) (newVersion uint64, err error)
	WithActiveKey(context.Context, string, string, KeyAlgorithm, func(InstitutionalKeyRecord) error) error
}

// KeyLifecycleAuditVerifier is implemented by durable stores with a signed
// audit chain. The manager verifies it before loading key metadata.
type KeyLifecycleAuditVerifier interface {
	VerifyAuditChain(context.Context) error
}

type KeyLifecycleManager struct {
	mu        sync.Mutex
	store     KeyLifecycleStore
	hsm       HSMBackend
	approvals ApprovalVerifier
	keys      PublicKeyValidator
	signature SignatureVerifier
	now       func() time.Time
}

func NewKeyLifecycleManager(
	ctx context.Context,
	store KeyLifecycleStore,
	hsm HSMBackend,
	approvals ApprovalVerifier,
	keys PublicKeyValidator,
	signature SignatureVerifier,
) (*KeyLifecycleManager, error) {
	if ctx == nil || store == nil || hsm == nil || approvals == nil || keys == nil || signature == nil {
		return nil, errors.New("key lifecycle requires context, durable store, HSM, approval verifier, and crypto validators")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := hsm.Health(ctx); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHSMUnavailable, err)
	}
	if verifier, ok := store.(KeyLifecycleAuditVerifier); ok {
		if err := verifier.VerifyAuditChain(ctx); err != nil {
			return nil, fmt.Errorf("verify institutional key audit chain: %w", err)
		}
	}
	_, records, err := store.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load institutional key state: %w", err)
	}
	if err := validateKeySnapshot(records, keys); err != nil {
		return nil, err
	}
	return &KeyLifecycleManager{
		store: store, hsm: hsm, approvals: approvals, keys: keys,
		signature: signature, now: time.Now,
	}, nil
}

func validateKeySnapshot(records []InstitutionalKeyRecord, validator PublicKeyValidator) error {
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		if !validToken(record.KeyID, 128) || !validToken(record.ParticipantID, 64) ||
			!validKeyAlgorithm(record.Algorithm) || !validKeyState(record.State) ||
			len(record.PublicKey) == 0 {
			return fmt.Errorf("%w: malformed durable key record", ErrKeyValidation)
		}
		if _, ok := seen[record.KeyID]; ok {
			return fmt.Errorf("%w: duplicate key ID", ErrKeyValidation)
		}
		seen[record.KeyID] = struct{}{}
		if err := validator.ValidatePublicKey(record.Algorithm, record.PublicKey); err != nil {
			return fmt.Errorf("%w: %v", ErrKeyValidation, err)
		}
	}
	return nil
}

func validKeyAlgorithm(algorithm KeyAlgorithm) bool {
	return algorithm == KeyAlgorithmBIP340 || algorithm == KeyAlgorithmBLSPOP
}

func validKeyState(state KeyState) bool {
	switch state {
	case KeyStatePending, KeyStateActive, KeyStateSuspended, KeyStateRetired, KeyStateRevoked:
		return true
	default:
		return false
	}
}

func keyOperationDigest(participantID, keyID string, algorithm KeyAlgorithm, target KeyState) [32]byte {
	buf := []byte("DOCUFANK/INSTITUTIONAL-KEY-LIFECYCLE/V1\x00")
	for _, value := range []string{participantID, keyID, string(algorithm), string(target)} {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(value)))
		buf = append(buf, size[:]...)
		buf = append(buf, value...)
	}
	return sha256.Sum256(buf)
}

func (m *KeyLifecycleManager) verifyApprovals(
	ctx context.Context, participantID, keyID, operationID string,
	algorithm KeyAlgorithm, target KeyState, approvals [2]Approval,
) ([32]byte, error) {
	if !validToken(participantID, 64) || !validToken(keyID, 128) ||
		!validToken(operationID, 128) || !validKeyAlgorithm(algorithm) || !validKeyState(target) {
		return [32]byte{}, ErrKeyOperationInput
	}
	digest := keyOperationDigest(participantID, keyID, algorithm, target)
	if err := VerifyDualApproval(ctx, approvals, participantID, operationID, hex.EncodeToString(digest[:]), m.now(), m.approvals); err != nil {
		return [32]byte{}, fmt.Errorf("%w: %v", ErrDualApprovalRequired, err)
	}
	return digest, nil
}

// ProvisionKey asks the HSM to generate a new key and stores only its public
// metadata as Pending. Activation is a separate dual-approved operation.
// If durable commit fails after HSM generation, the HSM key is intentionally
// not deleted; reconcile the orphan through the institution's key ceremony.
func (m *KeyLifecycleManager) ProvisionKey(
	ctx context.Context,
	participantID, keyID, operationID string,
	algorithm KeyAlgorithm,
	approvals [2]Approval,
) (InstitutionalKeyRecord, error) {
	if m == nil || ctx == nil {
		return InstitutionalKeyRecord{}, ErrKeyOperationInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	digest, err := m.verifyApprovals(ctx, participantID, keyID, operationID, algorithm, KeyStatePending, approvals)
	if err != nil {
		return InstitutionalKeyRecord{}, err
	}
	version, records, err := m.store.Load(ctx)
	if err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("load key state: %w", err)
	}
	if err := validateKeySnapshot(records, m.keys); err != nil {
		return InstitutionalKeyRecord{}, err
	}
	for _, record := range records {
		if record.KeyID == keyID {
			return InstitutionalKeyRecord{}, ErrKeyStateConflict
		}
	}
	if err := m.hsm.Health(ctx); err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("%w: %v", ErrHSMUnavailable, err)
	}
	generated, err := m.hsm.GenerateKey(ctx, HSMGenerateRequest{
		ParticipantID: participantID, KeyID: keyID, Algorithm: algorithm, OperationID: operationID, Enabled: false,
	})
	if err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("%w: generate key: %v", ErrHSMOperation, err)
	}
	if generated.KeyID != keyID || generated.Algorithm != algorithm ||
		m.keys.ValidatePublicKey(algorithm, generated.PublicKey) != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("%w: %w", ErrOrphanedHSMKey, ErrHSMKeyMismatch)
	}
	if err := m.hsm.SetKeyEnabled(ctx, keyID, algorithm, false); err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("%w: %w: enforce disabled pending key: %v", ErrOrphanedHSMKey, ErrHSMOperation, err)
	}
	now := m.now().UTC()
	record := InstitutionalKeyRecord{
		KeyID: keyID, ParticipantID: participantID, Algorithm: algorithm,
		PublicKey: append([]byte(nil), generated.PublicKey...), State: KeyStatePending,
		CreatedAt: now, UpdatedAt: now,
	}
	next := append(cloneKeyRecords(records), record)
	event := KeyAuditEvent{
		At: now, OperationID: operationID, ParticipantID: participantID,
		KeyID: keyID, Algorithm: algorithm, To: KeyStatePending,
		DigestSHA256: hex.EncodeToString(digest[:]),
		ApproverIDs:  [2]string{approvals[0].ApproverID, approvals[1].ApproverID},
	}
	if _, err := m.store.Commit(ctx, version, next, event); err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("%w: %v", ErrOrphanedHSMKey, err)
	}
	return cloneKeyRecord(record), nil
}

// TransitionKey applies a dual-approved lifecycle transition. Revocation is
// terminal; retirement can only move to revocation, never back to active.
func (m *KeyLifecycleManager) TransitionKey(
	ctx context.Context,
	participantID, keyID, operationID string,
	target KeyState,
	approvals [2]Approval,
) (InstitutionalKeyRecord, error) {
	if m == nil || ctx == nil {
		return InstitutionalKeyRecord{}, ErrKeyOperationInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	version, records, err := m.store.Load(ctx)
	if err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("load key state: %w", err)
	}
	if err := validateKeySnapshot(records, m.keys); err != nil {
		return InstitutionalKeyRecord{}, err
	}
	index := -1
	for i := range records {
		if records[i].KeyID == keyID && records[i].ParticipantID == participantID {
			index = i
			break
		}
	}
	if index < 0 {
		return InstitutionalKeyRecord{}, ErrKeyNotFound
	}
	current := records[index]
	if !validTransition(current.State, target) {
		return InstitutionalKeyRecord{}, ErrKeyStateConflict
	}
	digest, err := m.verifyApprovals(ctx, participantID, keyID, operationID, current.Algorithm, target, approvals)
	if err != nil {
		return InstitutionalKeyRecord{}, err
	}
	if err := ctx.Err(); err != nil {
		return InstitutionalKeyRecord{}, err
	}
	now := m.now().UTC()
	records[index].State = target
	records[index].UpdatedAt = now
	if target == KeyStateActive && current.State == KeyStatePending {
		records[index].ActivatedAt = now
	}
	event := KeyAuditEvent{
		At: now, OperationID: operationID, ParticipantID: participantID,
		KeyID: keyID, Algorithm: current.Algorithm, From: current.State, To: target,
		DigestSHA256: hex.EncodeToString(digest[:]),
		ApproverIDs:  [2]string{approvals[0].ApproverID, approvals[1].ApproverID},
	}
	if target != KeyStateActive {
		if err := m.hsm.SetKeyEnabled(ctx, keyID, current.Algorithm, false); err != nil {
			return InstitutionalKeyRecord{}, fmt.Errorf("%w: disable key before lifecycle transition: %v", ErrHSMOperation, err)
		}
	}
	if _, err := m.store.Commit(ctx, version, records, event); err != nil {
		return InstitutionalKeyRecord{}, fmt.Errorf("commit key lifecycle transition: %w", err)
	}
	if target == KeyStateActive {
		if err := m.hsm.SetKeyEnabled(ctx, keyID, current.Algorithm, true); err != nil {
			return InstitutionalKeyRecord{}, fmt.Errorf("%w: key state committed active but HSM enable failed; manual reconciliation required: %v", ErrHSMOperation, err)
		}
	}
	return cloneKeyRecord(records[index]), nil
}

func validTransition(from, to KeyState) bool {
	switch from {
	case KeyStatePending:
		return to == KeyStateActive || to == KeyStateRevoked
	case KeyStateActive:
		return to == KeyStateSuspended || to == KeyStateRetired || to == KeyStateRevoked
	case KeyStateSuspended:
		return to == KeyStateActive || to == KeyStateRetired || to == KeyStateRevoked
	case KeyStateRetired:
		return to == KeyStateRevoked
	default:
		return false
	}
}

// Sign checks the durable active state, confirms the HSM public key still
// matches registration, and verifies the HSM response. It never falls back
// to software signing.
func (m *KeyLifecycleManager) Sign(ctx context.Context, participantID, keyID string, algorithm KeyAlgorithm, digest []byte) ([]byte, error) {
	if m == nil || ctx == nil || !validToken(participantID, 64) ||
		!validToken(keyID, 128) || !validKeyAlgorithm(algorithm) || len(digest) == 0 || len(digest) > 4096 {
		return nil, ErrKeyOperationInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []byte
	err := m.store.WithActiveKey(ctx, participantID, keyID, algorithm, func(record InstitutionalKeyRecord) error {
		if record.State != KeyStateActive || record.Algorithm != algorithm {
			return ErrKeyNotActive
		}
		if err := m.hsm.Health(ctx); err != nil {
			return fmt.Errorf("%w: %v", ErrHSMUnavailable, err)
		}
		publicKey, err := m.hsm.PublicKey(ctx, keyID, algorithm)
		if err != nil {
			return fmt.Errorf("%w: read public key: %v", ErrHSMOperation, err)
		}
		if !bytes.Equal(publicKey, record.PublicKey) {
			return ErrHSMKeyMismatch
		}
		signature, err := m.hsm.Sign(ctx, keyID, algorithm, append([]byte(nil), digest...))
		if err != nil {
			return fmt.Errorf("%w: sign: %v", ErrHSMOperation, err)
		}
		if err := m.signature.Verify(algorithm, publicKey, digest, signature); err != nil {
			return fmt.Errorf("%w: HSM signature did not verify", ErrKeyValidation)
		}
		result = append([]byte(nil), signature...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func cloneKeyRecords(records []InstitutionalKeyRecord) []InstitutionalKeyRecord {
	out := make([]InstitutionalKeyRecord, len(records))
	for i := range records {
		out[i] = cloneKeyRecord(records[i])
	}
	return out
}

func cloneKeyRecord(record InstitutionalKeyRecord) InstitutionalKeyRecord {
	record.PublicKey = append([]byte(nil), record.PublicKey...)
	return record
}
