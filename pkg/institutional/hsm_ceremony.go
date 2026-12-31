package institutional

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

type HSMCeremonyKind string

const (
	HSMCeremonyProvision HSMCeremonyKind = "provision"
	HSMCeremonyActivate  HSMCeremonyKind = "activate"
	HSMCeremonyRotate    HSMCeremonyKind = "rotate"
	HSMCeremonyRevoke    HSMCeremonyKind = "revoke"
	HSMCeremonyRecover   HSMCeremonyKind = "recover"
)

type HSMCeremonyState string

const (
	HSMCeremonyDraft     HSMCeremonyState = "draft"
	HSMCeremonyApproved  HSMCeremonyState = "approved"
	HSMCeremonyExecuting HSMCeremonyState = "executing"
	HSMCeremonyCompleted HSMCeremonyState = "completed"
	HSMCeremonyAborted   HSMCeremonyState = "aborted"
	HSMCeremonyExpired   HSMCeremonyState = "expired"
)

var (
	ErrHSMCeremonyInvalid = errors.New("invalid HSM key ceremony")
	ErrHSMCeremonyState   = errors.New("HSM key ceremony state conflict")
	ErrHSMCeremonyReplay  = errors.New("HSM key ceremony approval replay")
	ErrHSMCeremonyPolicy  = errors.New("HSM key ceremony approval policy not satisfied")
)

// HSMCeremonyApproval contains no key material. The verifier must authenticate
// the approver and role and verify a signature over the ceremony ID, digest,
// policy version, role and approval timestamp.
type HSMCeremonyApproval struct {
	ApproverID string
	Role       string
	DigestHex  string
	ApprovedAt time.Time
	Signature  []byte
}

type HSMKeyCeremony struct {
	ID              string
	ParticipantID   string
	Kind            HSMCeremonyKind
	KeyID           string
	PreviousKeyID   string
	Algorithm       KeyAlgorithm
	InitiatorID     string
	IncidentID      string
	ReasonCode      string
	DigestHex       string
	PolicyVersion   uint64
	RequiredRoles   []string
	CreatedAt       time.Time
	ExpiresAt       time.Time
	State           HSMCeremonyState
	Approvals       []HSMCeremonyApproval
}

type HSMCeremonyAuditEvent struct {
	At            time.Time
	CeremonyID    string
	ParticipantID string
	Kind          HSMCeremonyKind
	DigestHex     string
	ActorID       string
	Action        string
	ReasonCode    string
}

type HSMCeremonyApprovalVerifier interface {
	VerifyCeremonyApproval(context.Context, HSMKeyCeremony, HSMCeremonyApproval) error
}

type HSMCeremonyAuditSink interface {
	AppendCeremonyEvent(context.Context, HSMCeremonyAuditEvent) error
}

// HSMCeremonyStore implementations must make AddApproval and SetState atomic
// across all service instances, with uniqueness on ceremony+approver and
// ceremony+role. The included memory store is a test/reference implementation.
type HSMCeremonyStore interface {
	Create(context.Context, HSMKeyCeremony) error
	Load(context.Context, string) (HSMKeyCeremony, error)
	AddApproval(context.Context, string, HSMCeremonyApproval, time.Time) (HSMKeyCeremony, error)
	SetState(context.Context, string, HSMCeremonyState, HSMCeremonyState) error
}

type HSMCeremonyExecutor interface {
	ExecuteCeremony(context.Context, HSMKeyCeremony) error
}

type HSMCeremonyCoordinator struct {
	store    HSMCeremonyStore
	verifier HSMCeremonyApprovalVerifier
	audit    HSMCeremonyAuditSink
	executor HSMCeremonyExecutor
	now      func() time.Time
}

func NewHSMCeremonyCoordinator(store HSMCeremonyStore, verifier HSMCeremonyApprovalVerifier, audit HSMCeremonyAuditSink, executor HSMCeremonyExecutor) (*HSMCeremonyCoordinator, error) {
	if store == nil || verifier == nil || audit == nil || executor == nil {
		return nil, ErrHSMCeremonyInvalid
	}
	return &HSMCeremonyCoordinator{store: store, verifier: verifier, audit: audit, executor: executor, now: time.Now}, nil
}

func validCeremonyKind(kind HSMCeremonyKind) bool {
	switch kind {
	case HSMCeremonyProvision, HSMCeremonyActivate, HSMCeremonyRotate, HSMCeremonyRevoke, HSMCeremonyRecover:
		return true
	default:
		return false
	}
}

func ceremonyDigest(c HSMKeyCeremony) string {
	buf := []byte("DOCUFANK/HSM-KEY-CEREMONY/V1\x00")
	values := []string{c.ID, c.ParticipantID, string(c.Kind), c.KeyID, c.PreviousKeyID,
		string(c.Algorithm), c.InitiatorID, c.IncidentID, c.ReasonCode}
	for _, value := range values {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(value)))
		buf = append(buf, size[:]...)
		buf = append(buf, value...)
	}
	var policy [8]byte
	binary.BigEndian.PutUint64(policy[:], c.PolicyVersion)
	buf = append(buf, policy[:]...)
	var created, expires [8]byte
	binary.BigEndian.PutUint64(created[:], uint64(c.CreatedAt.UnixNano()))
	binary.BigEndian.PutUint64(expires[:], uint64(c.ExpiresAt.UnixNano()))
	buf = append(buf, created[:]...)
	buf = append(buf, expires[:]...)
	for _, role := range c.RequiredRoles {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(role)))
		buf = append(buf, size[:]...)
		buf = append(buf, role...)
	}
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:])
}

func cloneHSMCeremony(c HSMKeyCeremony) HSMKeyCeremony {
	c.RequiredRoles = append([]string(nil), c.RequiredRoles...)
	c.Approvals = append([]HSMCeremonyApproval(nil), c.Approvals...)
	for i := range c.Approvals {
		c.Approvals[i].Signature = append([]byte(nil), c.Approvals[i].Signature...)
	}
	return c
}

func (c *HSMCeremonyCoordinator) Create(ctx context.Context, ceremony HSMKeyCeremony) (HSMKeyCeremony, error) {
	if c == nil || ctx == nil || !validToken(ceremony.ID, 128) ||
		!validToken(ceremony.ParticipantID, 64) || !validToken(ceremony.KeyID, 128) ||
		!validToken(ceremony.InitiatorID, 64) || !validCeremonyKind(ceremony.Kind) ||
		!validKeyAlgorithm(ceremony.Algorithm) || ceremony.PolicyVersion == 0 ||
		len(ceremony.RequiredRoles) < 2 || len(ceremony.RequiredRoles) > 5 ||
		len(ceremony.ReasonCode) == 0 || len(ceremony.ReasonCode) > 128 {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	if ceremony.Kind == HSMCeremonyRotate && !validToken(ceremony.PreviousKeyID, 128) {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	if ceremony.Kind == HSMCeremonyRecover && !validToken(ceremony.IncidentID, 128) {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	roles := make(map[string]struct{}, len(ceremony.RequiredRoles))
	for _, role := range ceremony.RequiredRoles {
		if !validToken(role, 64) {
			return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
		}
		if _, exists := roles[role]; exists {
			return HSMKeyCeremony{}, ErrHSMCeremonyPolicy
		}
		roles[role] = struct{}{}
	}
	now := c.now().UTC()
	if !ceremony.ExpiresAt.After(now) || ceremony.ExpiresAt.After(now.Add(24*time.Hour)) {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	ceremony.CreatedAt = now
	ceremony.State = HSMCeremonyDraft
	ceremony.Approvals = nil
	ceremony.DigestHex = ceremonyDigest(ceremony)
	if err := c.audit.AppendCeremonyEvent(ctx, HSMCeremonyAuditEvent{
		At: now, CeremonyID: ceremony.ID, ParticipantID: ceremony.ParticipantID,
		Kind: ceremony.Kind, DigestHex: ceremony.DigestHex,
		ActorID: ceremony.InitiatorID, Action: "created", ReasonCode: ceremony.ReasonCode,
	}); err != nil {
		return HSMKeyCeremony{}, fmt.Errorf("%w: audit unavailable", ErrAuditUnavailable)
	}
	if err := c.store.Create(ctx, cloneHSMCeremony(ceremony)); err != nil {
		return HSMKeyCeremony{}, err
	}
	return cloneHSMCeremony(ceremony), nil
}

func (c *HSMCeremonyCoordinator) Approve(ctx context.Context, ceremonyID string, approval HSMCeremonyApproval) (HSMKeyCeremony, error) {
	if c == nil || ctx == nil || !validToken(ceremonyID, 128) ||
		!validToken(approval.ApproverID, 64) || !validToken(approval.Role, 64) ||
		len(approval.Signature) == 0 || len(approval.Signature) > 4096 {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	ceremony, err := c.store.Load(ctx, ceremonyID)
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	now := c.now().UTC()
	if ceremony.State != HSMCeremonyDraft || !ceremony.ExpiresAt.After(now) {
		return HSMKeyCeremony{}, ErrHSMCeremonyState
	}
	if approval.ApproverID == ceremony.InitiatorID || approval.DigestHex != ceremony.DigestHex ||
		!approval.ApprovedAt.After(ceremony.CreatedAt.Add(-time.Second)) ||
		approval.ApprovedAt.After(now.Add(time.Minute)) {
		return HSMKeyCeremony{}, ErrHSMCeremonyPolicy
	}
	allowedRole := false
	for _, role := range ceremony.RequiredRoles {
		if role == approval.Role {
			allowedRole = true
			break
		}
	}
	if !allowedRole {
		return HSMKeyCeremony{}, ErrHSMCeremonyPolicy
	}
	if err := c.verifier.VerifyCeremonyApproval(ctx, ceremony, approval); err != nil {
		return HSMKeyCeremony{}, ErrHSMCeremonyPolicy
	}
	if err := c.audit.AppendCeremonyEvent(ctx, HSMCeremonyAuditEvent{
		At: now, CeremonyID: ceremony.ID, ParticipantID: ceremony.ParticipantID,
		Kind: ceremony.Kind, DigestHex: ceremony.DigestHex,
		ActorID: approval.ApproverID, Action: "approval_accepted", ReasonCode: approval.Role,
	}); err != nil {
		return HSMKeyCeremony{}, fmt.Errorf("%w: approval not stored", ErrAuditUnavailable)
	}
	updated, err := c.store.AddApproval(ctx, ceremonyID, approval, now)
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	if len(updated.Approvals) == len(updated.RequiredRoles) {
		if err := c.store.SetState(ctx, ceremonyID, HSMCeremonyDraft, HSMCeremonyApproved); err != nil {
			return HSMKeyCeremony{}, err
		}
		updated.State = HSMCeremonyApproved
	}
	return cloneHSMCeremony(updated), nil
}

func (c *HSMCeremonyCoordinator) Execute(ctx context.Context, ceremonyID string) error {
	if c == nil || ctx == nil || !validToken(ceremonyID, 128) {
		return ErrHSMCeremonyInvalid
	}
	ceremony, err := c.store.Load(ctx, ceremonyID)
	if err != nil {
		return err
	}
	now := c.now().UTC()
	if ceremony.State != HSMCeremonyApproved || !ceremony.ExpiresAt.After(now) ||
		len(ceremony.Approvals) != len(ceremony.RequiredRoles) {
		return ErrHSMCeremonyState
	}
	if err := c.audit.AppendCeremonyEvent(ctx, HSMCeremonyAuditEvent{
		At: now, CeremonyID: ceremony.ID, ParticipantID: ceremony.ParticipantID,
		Kind: ceremony.Kind, DigestHex: ceremony.DigestHex,
		Action: "execution_started", ReasonCode: "approved_threshold_met",
	}); err != nil {
		return fmt.Errorf("%w: execution blocked", ErrAuditUnavailable)
	}
	if err := c.store.SetState(ctx, ceremonyID, HSMCeremonyApproved, HSMCeremonyExecuting); err != nil {
		return err
	}
	if err := c.executor.ExecuteCeremony(ctx, cloneHSMCeremony(ceremony)); err != nil {
		// Executing is deliberately not reset to Approved: an uncertain HSM
		// outcome requires operator reconciliation, never blind replay.
		return fmt.Errorf("HSM ceremony outcome requires reconciliation: %w", err)
	}
	if err := c.audit.AppendCeremonyEvent(ctx, HSMCeremonyAuditEvent{
		At: c.now().UTC(), CeremonyID: ceremony.ID, ParticipantID: ceremony.ParticipantID,
		Kind: ceremony.Kind, DigestHex: ceremony.DigestHex, Action: "execution_completed",
	}); err != nil {
		return fmt.Errorf("%w: HSM action completed; completion audit requires reconciliation", ErrAuditUnavailable)
	}
	return c.store.SetState(ctx, ceremonyID, HSMCeremonyExecuting, HSMCeremonyCompleted)
}

// MemoryHSMCeremonyStore is a single-process reference implementation for tests.
// Production deployments must use a transactional shared store.
type MemoryHSMCeremonyStore struct {
	mu        sync.Mutex
	ceremonies map[string]HSMKeyCeremony
}

func NewMemoryHSMCeremonyStore() *MemoryHSMCeremonyStore {
	return &MemoryHSMCeremonyStore{ceremonies: make(map[string]HSMKeyCeremony)}
}

func (s *MemoryHSMCeremonyStore) Create(ctx context.Context, ceremony HSMKeyCeremony) error {
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.ceremonies[ceremony.ID]; exists { return ErrHSMCeremonyReplay }
	s.ceremonies[ceremony.ID] = cloneHSMCeremony(ceremony)
	return nil
}

func (s *MemoryHSMCeremonyStore) Load(ctx context.Context, id string) (HSMKeyCeremony, error) {
	if err := ctx.Err(); err != nil { return HSMKeyCeremony{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	ceremony, ok := s.ceremonies[id]
	if !ok { return HSMKeyCeremony{}, ErrKeyNotFound }
	return cloneHSMCeremony(ceremony), nil
}

func (s *MemoryHSMCeremonyStore) AddApproval(ctx context.Context, id string, approval HSMCeremonyApproval, now time.Time) (HSMKeyCeremony, error) {
	if err := ctx.Err(); err != nil { return HSMKeyCeremony{}, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	ceremony, ok := s.ceremonies[id]
	if !ok { return HSMKeyCeremony{}, ErrKeyNotFound }
	if ceremony.State != HSMCeremonyDraft || !ceremony.ExpiresAt.After(now) { return HSMKeyCeremony{}, ErrHSMCeremonyState }
	for _, existing := range ceremony.Approvals {
		if existing.ApproverID == approval.ApproverID || existing.Role == approval.Role {
			return HSMKeyCeremony{}, ErrHSMCeremonyReplay
		}
	}
	ceremony.Approvals = append(ceremony.Approvals, approval)
	s.ceremonies[id] = cloneHSMCeremony(ceremony)
	return cloneHSMCeremony(ceremony), nil
}

func (s *MemoryHSMCeremonyStore) SetState(ctx context.Context, id string, expected, next HSMCeremonyState) error {
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	ceremony, ok := s.ceremonies[id]
	if !ok { return ErrKeyNotFound }
	if ceremony.State != expected { return ErrHSMCeremonyState }
	ceremony.State = next
	s.ceremonies[id] = cloneHSMCeremony(ceremony)
	return nil
}
