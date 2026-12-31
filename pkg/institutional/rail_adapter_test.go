package institutional

import (
	"context"
	"errors"
	"testing"
	"time"
)

type railGatewayFixture struct {
	env       RailEnvironment
	sandbox   bool
	submit    RailSubmission
	query     RailSubmission
	submitErr error
	queryErr  error
	submits   int
	queries   int
}

func (g *railGatewayFixture) Environment() RailEnvironment { return g.env }
func (g *railGatewayFixture) SandboxOnly() bool            { return g.sandbox }
func (g *railGatewayFixture) Submit(context.Context, PaymentRequest, AttestationEvidence) (RailSubmission, error) {
	g.submits++
	return g.submit, g.submitErr
}
func (g *railGatewayFixture) QueryStatus(context.Context, StatusQuery) (RailSubmission, error) {
	g.queries++
	return g.query, g.queryErr
}

func TestRailAdapterRequiresSandboxEnvironment(t *testing.T) {
	_, err := NewBIFASTSandboxAdapter(&railGatewayFixture{env: EnvironmentTest, sandbox: true}, testVerifier{}, time.Second)
	if !errors.Is(err, ErrSandboxRequired) {
		t.Fatalf("expected sandbox environment rejection, got %v", err)
	}
	_, err = NewBIRTGSSandboxAdapter(&railGatewayFixture{env: EnvironmentSandbox}, testVerifier{}, time.Second)
	if !errors.Is(err, ErrSandboxRequired) {
		t.Fatalf("expected sandbox marker rejection, got %v", err)
	}
}

func TestRailAdapterRejectsCrossRailRequest(t *testing.T) {
	gateway := &railGatewayFixture{env: EnvironmentSandbox, sandbox: true}
	adapter, err := NewBIFASTSandboxAdapter(gateway, testVerifier{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	request := validRequest(time.Now().UTC())
	request.Rail = RailBIRTGS
	_, err = adapter.Submit(context.Background(), request, AttestationEvidence{})
	if !errors.Is(err, ErrRailMismatch) || gateway.submits != 0 {
		t.Fatalf("cross-rail request was not blocked: err=%v calls=%d", err, gateway.submits)
	}
}

func TestRailAdapterDoesNotRetryUnknownSubmission(t *testing.T) {
	now := time.Now().UTC()
	request := validRequest(now)
	digest, err := request.Digest()
	if err != nil {
		t.Fatal(err)
	}
	gateway := &railGatewayFixture{
		env: EnvironmentSandbox, sandbox: true,
		submitErr: errors.New("connection lost after write"),
	}
	adapter, err := NewBIFASTSandboxAdapter(gateway, testVerifier{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	result, err := adapter.Submit(context.Background(), request, validEvidence(t, request))
	if err == nil || result.Status != StatusUnknown || gateway.submits != 1 {
		t.Fatalf("expected one uncertain submission: result=%+v err=%v calls=%d", result, err, gateway.submits)
	}
	gateway.query = RailSubmission{Rail: RailBIFAST, Reference: "sandbox-ref-1", Status: StatusAccepted, DigestHex: fmtHex(digest[:])}
	status, err := adapter.QueryStatus(context.Background(), StatusQuery{
		ParticipantID: request.ParticipantID, IdempotencyKey: request.IdempotencyKey,
		DigestHex: fmtHex(digest[:]),
	})
	if err != nil || status.Status != StatusAccepted || gateway.queries != 1 {
		t.Fatalf("status inquiry failed: result=%+v err=%v", status, err)
	}
	if gateway.submits != 1 {
		t.Fatal("status inquiry unexpectedly resubmitted payment")
	}
}

func TestRailAdapterRejectsMismatchedStatusDigest(t *testing.T) {
	gateway := &railGatewayFixture{
		env: EnvironmentSandbox, sandbox: true,
		query: RailSubmission{Rail: RailBIFAST, Reference: "ref", Status: StatusSettled, DigestHex: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
	}
	adapter, err := NewBIFASTSandboxAdapter(gateway, testVerifier{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.QueryStatus(context.Background(), StatusQuery{
		ParticipantID: "participant-a", IdempotencyKey: "payment-0001",
		DigestHex: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	})
	if err == nil {
		t.Fatal("expected digest mismatch rejection")
	}
}

func TestInternationalAdapterIsOnlyGenericSandboxContract(t *testing.T) {
	gateway := &railGatewayFixture{env: EnvironmentSandbox, sandbox: true}
	adapter, err := NewInternationalSandboxAdapter(gateway, testVerifier{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.Rail() != RailOther || adapter.Environment() != EnvironmentSandbox {
		t.Fatalf("unexpected adapter profile: rail=%s env=%s", adapter.Rail(), adapter.Environment())
	}
}
