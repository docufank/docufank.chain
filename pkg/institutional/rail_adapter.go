package institutional

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

var (
	ErrRailMismatch       = errors.New("payment request does not match rail adapter")
	ErrSandboxRequired    = errors.New("rail adapter requires an explicitly sandbox-only gateway")
	ErrInvalidStatusQuery = errors.New("invalid payment status query")
)

type RailEnvironment string

const (
	EnvironmentSandbox RailEnvironment = "sandbox"
	EnvironmentTest    RailEnvironment = "test"
)

type RailSubmission struct {
	Rail      Rail
	Reference string
	Status    Status
	DigestHex string
}

type StatusQuery struct {
	ParticipantID  string
	IdempotencyKey string
	DigestHex      string
}

// RailGateway is implemented by an isolated simulator or an officially
// provisioned participant sandbox connector. Production transports are not
// accepted by this SDK phase.
type RailGateway interface {
	Environment() RailEnvironment
	SandboxOnly() bool
	Submit(context.Context, PaymentRequest, AttestationEvidence) (RailSubmission, error)
	QueryStatus(context.Context, StatusQuery) (RailSubmission, error)
}

type RailAdapter interface {
	Rail() Rail
	Environment() RailEnvironment
	Submit(context.Context, PaymentRequest, AttestationEvidence) (RailSubmission, error)
	QueryStatus(context.Context, StatusQuery) (RailSubmission, error)
}

// SandboxRailAdapter performs one submission attempt only. It intentionally
// has no automatic retry loop: timeout/connection loss may mean the rail
// accepted the payment. Call QueryStatus with the same key and digest first.
type SandboxRailAdapter struct {
	rail     Rail
	gateway  RailGateway
	verifier Verifier
	timeout  time.Duration
}

func NewSandboxRailAdapter(rail Rail, gateway RailGateway, verifier Verifier, timeout time.Duration) (*SandboxRailAdapter, error) {
	if rail != RailBIFAST && rail != RailBIRTGS && rail != RailOther {
		return nil, fmt.Errorf("unsupported payment rail %q", rail)
	}
	if gateway == nil || verifier == nil || !gateway.SandboxOnly() || gateway.Environment() != EnvironmentSandbox {
		return nil, ErrSandboxRequired
	}
	if timeout <= 0 || timeout > 2*time.Minute {
		return nil, errors.New("rail adapter timeout must be between 1ns and 2m")
	}
	return &SandboxRailAdapter{rail: rail, gateway: gateway, verifier: verifier, timeout: timeout}, nil
}

func NewBIFASTSandboxAdapter(gateway RailGateway, verifier Verifier, timeout time.Duration) (RailAdapter, error) {
	return NewSandboxRailAdapter(RailBIFAST, gateway, verifier, timeout)
}

func NewBIRTGSSandboxAdapter(gateway RailGateway, verifier Verifier, timeout time.Duration) (RailAdapter, error) {
	return NewSandboxRailAdapter(RailBIRTGS, gateway, verifier, timeout)
}

// NewInternationalSandboxAdapter is a generic contract for an institution's
// approved international-network test environment. It does not imply SWIFT,
// SEPA, Fedwire, or any other live network connectivity or certification.
func NewInternationalSandboxAdapter(gateway RailGateway, verifier Verifier, timeout time.Duration) (RailAdapter, error) {
	return NewSandboxRailAdapter(RailOther, gateway, verifier, timeout)
}

func (a *SandboxRailAdapter) Rail() Rail {
	if a == nil {
		return ""
	}
	return a.rail
}

func (a *SandboxRailAdapter) Environment() RailEnvironment {
	if a == nil || a.gateway == nil {
		return ""
	}
	return a.gateway.Environment()
}

func (a *SandboxRailAdapter) Submit(ctx context.Context, request PaymentRequest, evidence AttestationEvidence) (RailSubmission, error) {
	if a == nil || a.gateway == nil || a.verifier == nil || ctx == nil {
		return RailSubmission{}, errors.New("rail adapter is not initialized")
	}
	if request.Rail != a.rail {
		return RailSubmission{}, ErrRailMismatch
	}
	if err := request.Validate(time.Now()); err != nil {
		return RailSubmission{}, err
	}
	digest, err := request.Digest()
	if err != nil {
		return RailSubmission{}, err
	}
	if err := evidence.Validate(digest); err != nil {
		return RailSubmission{}, err
	}
	if err := a.verifier.Verify(ctx, request, digest, evidence); err != nil {
		return RailSubmission{}, fmt.Errorf("%w: %v", ErrVerificationFailed, err)
	}
	if err := ctx.Err(); err != nil {
		return RailSubmission{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	result, err := a.gateway.Submit(callCtx, request, evidence)
	if err != nil {
		return RailSubmission{Rail: a.rail, Status: StatusUnknown}, err
	}
	if err := validateRailSubmission(a.rail, request, result); err != nil {
		return RailSubmission{}, err
	}
	return result, nil
}

func (a *SandboxRailAdapter) QueryStatus(ctx context.Context, query StatusQuery) (RailSubmission, error) {
	if a == nil || a.gateway == nil || ctx == nil {
		return RailSubmission{}, errors.New("rail adapter is not initialized")
	}
	if !validToken(query.ParticipantID, 64) || !validToken(query.IdempotencyKey, 35) ||
		len(query.DigestHex) != 64 {
		return RailSubmission{}, ErrInvalidStatusQuery
	}
	if _, err := hex.DecodeString(query.DigestHex); err != nil {
		return RailSubmission{}, ErrInvalidStatusQuery
	}
	if err := ctx.Err(); err != nil {
		return RailSubmission{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	result, err := a.gateway.QueryStatus(callCtx, query)
	if err != nil {
		return RailSubmission{Rail: a.rail, Status: StatusUnknown}, err
	}
	if result.Rail != a.rail || result.DigestHex != query.DigestHex ||
		result.Reference == "" || !validPaymentStatus(result.Status) {
		return RailSubmission{}, errors.New("rail gateway returned status not bound to the requested payment")
	}
	return result, nil
}

func validateRailSubmission(rail Rail, request PaymentRequest, result RailSubmission) error {
	if result.Rail != rail || result.DigestHex == "" {
		return errors.New("rail gateway returned incomplete submission evidence")
	}
	digest, err := request.Digest()
	if err != nil {
		return err
	}
	if result.DigestHex != fmt.Sprintf("%x", digest[:]) || result.Reference == "" ||
		!validPaymentStatus(result.Status) {
		return errors.New("rail gateway returned mismatched or invalid submission evidence")
	}
	return nil
}

func validPaymentStatus(status Status) bool {
	return status == StatusAccepted || status == StatusRejected ||
		status == StatusUnknown || status == StatusSettled
}
