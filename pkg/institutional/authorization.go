package institutional

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

type Action string

const (
	ActionPaymentSubmit      Action = "payment.submit"
	ActionPaymentStatusRead  Action = "payment.status.read"
	ActionReconciliationRead Action = "reconciliation.read"
	ActionKeyRotate          Action = "keys.rotate"
	ActionParticipantAdmin   Action = "participant.admin"
)

var (
	ErrAccessDenied         = errors.New("institutional operation is not authorized")
	ErrAuditUnavailable     = errors.New("institutional audit sink unavailable")
	ErrInvalidPolicy        = errors.New("invalid institutional authorization policy")
	ErrDualApprovalRequired = errors.New("two distinct valid approvals are required")
)

type Grant struct {
	ParticipantID string
	ServiceID     string
	Rail          Rail
	Action        Action
}

type AuditEvent struct {
	At                time.Time
	ParticipantID     string
	ServiceID         string
	CertificateSHA256 string
	Rail              Rail
	Action            Action
	RequestID         string
	Allowed           bool
	ReasonCode        string
}

// AuditSink implementations must durably append tamper-evident events before
// returning nil. The SDK does not ship an in-memory production audit sink.
type AuditSink interface {
	Append(context.Context, AuditEvent) error
}

type Authorizer struct {
	grants []Grant
	audit  AuditSink
	now    func() time.Time
}

func NewAuthorizer(grants []Grant, audit AuditSink) (*Authorizer, error) {
	if audit == nil || len(grants) == 0 {
		return nil, ErrInvalidPolicy
	}
	copied := append([]Grant(nil), grants...)
	seen := make(map[Grant]struct{}, len(copied))
	for _, grant := range copied {
		if !validToken(grant.ParticipantID, 64) || !validToken(grant.ServiceID, 64) ||
			(grant.Rail != RailBIFAST && grant.Rail != RailBIRTGS && grant.Rail != RailOther) ||
			!validAction(grant.Action) {
			return nil, ErrInvalidPolicy
		}
		if _, ok := seen[grant]; ok {
			return nil, ErrInvalidPolicy
		}
		seen[grant] = struct{}{}
	}
	return &Authorizer{grants: copied, audit: audit, now: time.Now}, nil
}

func validAction(action Action) bool {
	switch action {
	case ActionPaymentSubmit, ActionPaymentStatusRead, ActionReconciliationRead, ActionKeyRotate, ActionParticipantAdmin:
		return true
	default:
		return false
	}
}

// Authorize uses exact participant, service, rail, and action matches. There
// are no wildcard grants. Audit failure is a hard denial (fail-closed).
func (a *Authorizer) Authorize(ctx context.Context, identity ServiceIdentity, rail Rail, action Action, requestID string) error {
	return a.authorize(ctx, identity, rail, action, requestID, false)
}

// AuthorizeWithApprovals is mandatory for key rotation and participant
// administration. The two approvals must be valid, distinct, and bound to the
// authenticated participant and exact operation digest.
func (a *Authorizer) AuthorizeWithApprovals(
	ctx context.Context,
	identity ServiceIdentity,
	rail Rail,
	action Action,
	requestID string,
	operationID string,
	digestHex string,
	approvals [2]Approval,
	verifier ApprovalVerifier,
) error {
	if a == nil || a.audit == nil || ctx == nil || (action != ActionKeyRotate && action != ActionParticipantAdmin) {
		return ErrDualApprovalRequired
	}
	if err := VerifyDualApproval(ctx, approvals, identity.participantID, operationID, digestHex, a.now(), verifier); err != nil {
		if auditErr := a.recordAndDeny(ctx, identity, rail, action, requestID, "dual_approval_failed"); !errors.Is(auditErr, ErrAccessDenied) {
			return auditErr
		}
		return ErrDualApprovalRequired
	}
	return a.authorize(ctx, identity, rail, action, requestID, true)
}

func (a *Authorizer) authorize(ctx context.Context, identity ServiceIdentity, rail Rail, action Action, requestID string, dualApproved bool) error {
	if a == nil || a.audit == nil || ctx == nil {
		return ErrAccessDenied
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if (action == ActionKeyRotate || action == ActionParticipantAdmin) && !dualApproved {
		return a.recordAndDeny(ctx, identity, rail, action, requestID, "dual_approval_required")
	}
	now := a.now()
	if !validToken(identity.participantID, 64) || !validToken(identity.serviceID, 64) ||
		!validFingerprint(identity.certificateSHA256) || !identity.notAfter.After(now) || !validToken(requestID, 128) ||
		(rail != RailBIFAST && rail != RailBIRTGS && rail != RailOther) || !validAction(action) {
		return a.recordAndDeny(ctx, identity, rail, action, requestID, "invalid_identity_or_scope")
	}
	allowed := false
	for _, grant := range a.grants {
		if grant.ParticipantID == identity.participantID && grant.ServiceID == identity.serviceID &&
			grant.Rail == rail && grant.Action == action {
			allowed = true
			break
		}
	}
	if !allowed {
		return a.recordAndDeny(ctx, identity, rail, action, requestID, "no_matching_grant")
	}
	event := safeAuditEvent(now, identity, rail, action, requestID, true, "exact_grant")
	if err := a.audit.Append(ctx, event); err != nil {
		return fmt.Errorf("%w: %v", ErrAuditUnavailable, err)
	}
	return nil
}

func validFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func safeAuditEvent(at time.Time, identity ServiceIdentity, rail Rail, action Action, requestID string, allowed bool, reason string) AuditEvent {
	event := AuditEvent{At: at.UTC(), Allowed: allowed, ReasonCode: reason}
	if validToken(identity.participantID, 64) {
		event.ParticipantID = identity.participantID
	}
	if validToken(identity.serviceID, 64) {
		event.ServiceID = identity.serviceID
	}
	if len(identity.certificateSHA256) == 64 {
		if _, err := hex.DecodeString(identity.certificateSHA256); err == nil {
			event.CertificateSHA256 = identity.certificateSHA256
		}
	}
	if rail == RailBIFAST || rail == RailBIRTGS || rail == RailOther {
		event.Rail = rail
	}
	if validAction(action) {
		event.Action = action
	}
	if validToken(requestID, 128) {
		event.RequestID = requestID
	}
	return event
}

func (a *Authorizer) recordAndDeny(ctx context.Context, identity ServiceIdentity, rail Rail, action Action, requestID, reason string) error {
	event := safeAuditEvent(a.now(), identity, rail, action, requestID, false, reason)
	if err := a.audit.Append(ctx, event); err != nil {
		return fmt.Errorf("%w: %v", ErrAuditUnavailable, err)
	}
	return ErrAccessDenied
}

type Approval struct {
	ParticipantID string
	OperationID   string
	DigestHex     string
	ApproverID    string
	ExpiresAt     time.Time
	Signature     []byte
}

type ApprovalVerifier interface {
	VerifyApproval(context.Context, Approval) error
}

// VerifyDualApproval requires two distinct approver identities bound to the
// same participant, operation, digest and expiry window. Signature and role
// checks are delegated to an institution-owned approval verifier.
func VerifyDualApproval(ctx context.Context, approvals [2]Approval, participantID, operationID, digestHex string, now time.Time, verifier ApprovalVerifier) error {
	if ctx == nil || verifier == nil || !validToken(participantID, 64) ||
		!validToken(operationID, 128) || len(digestHex) != 64 || len(approvals[0].Signature) > 4096 || len(approvals[1].Signature) > 4096 {
		return ErrDualApprovalRequired
	}
	if _, err := hex.DecodeString(digestHex); err != nil {
		return ErrDualApprovalRequired
	}
	first, second := approvals[0], approvals[1]
	if first.ApproverID == second.ApproverID || !validToken(first.ApproverID, 64) ||
		!validToken(second.ApproverID, 64) {
		return ErrDualApprovalRequired
	}
	for _, approval := range approvals {
		if err := ctx.Err(); err != nil {
			return err
		}
		if approval.ParticipantID != participantID || approval.OperationID != operationID ||
			approval.DigestHex != digestHex || !approval.ExpiresAt.After(now) ||
			len(approval.Signature) == 0 {
			return ErrDualApprovalRequired
		}
		if err := verifier.VerifyApproval(ctx, approval); err != nil {
			return fmt.Errorf("%w: approval verification failed", ErrDualApprovalRequired)
		}
	}
	return nil
}
