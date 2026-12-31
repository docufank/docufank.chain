package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type gatewayAuditSink struct{}

func (gatewayAuditSink) Append(context.Context, AuditEvent) error {
	return nil
}

type gatewayTestAdapter struct {
	rail      Rail
	submit    int
	query     int
	submitErr error
	submitOut RailSubmission
	queryOut  RailSubmission
}

func (a *gatewayTestAdapter) Rail() Rail {
	return a.rail
}

func (a *gatewayTestAdapter) Environment() RailEnvironment {
	return EnvironmentSandbox
}

func (a *gatewayTestAdapter) Submit(_ context.Context, request PaymentRequest, _ AttestationEvidence) (RailSubmission, error) {
	a.submit++
	if a.submitErr != nil {
		return RailSubmission{Rail: a.rail, Status: StatusUnknown}, a.submitErr
	}
	if a.submitOut.DigestHex == "" {
		digest, _ := request.Digest()
		a.submitOut = RailSubmission{
			Rail: a.rail, Reference: "sandbox-ref-1", Status: StatusAccepted,
			DigestHex: fmtDigest(digest),
		}
	}
	return a.submitOut, nil
}

func (a *gatewayTestAdapter) QueryStatus(_ context.Context, query StatusQuery) (RailSubmission, error) {
	a.query++
	if a.queryOut.DigestHex == "" {
		a.queryOut = RailSubmission{
			Rail: a.rail, Reference: "sandbox-ref-1", Status: StatusSettled,
			DigestHex: query.DigestHex,
		}
	}
	return a.queryOut, nil
}

func fmtDigest(digest [32]byte) string {
	return fmt.Sprintf("%x", digest[:])
}

func newGatewayFixture(t *testing.T, adapter *gatewayTestAdapter) (*InstitutionalGateway, ServiceIdentity, PaymentRequest) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewParticipantRegistry(map[string]ed25519.PublicKey{"registry-2026": public})
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Apply(signedRegistry(t, private, 1)); err != nil {
		t.Fatal(err)
	}

	authorizer, err := NewAuthorizer([]Grant{
		{ParticipantID: "bank-a", ServiceID: "payments", Rail: RailBIFAST, Action: ActionPaymentSubmit},
		{ParticipantID: "bank-a", ServiceID: "payments", Rail: RailBIFAST, Action: ActionPaymentStatusRead},
	}, gatewayAuditSink{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenDurableIdempotencyStore(filepath.Join(t.TempDir(), "idempotency.json"))
	if err != nil {
		t.Fatal(err)
	}
	resilience, err := NewResilienceManager(ResilienceConfig{
		FailureThreshold: 3, OpenDuration: time.Second, RequestsPerSecond: 100,
		Burst: 100, MaxConcurrent: 10, MaxScopes: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := NewInstitutionalGateway(registry, authorizer, store, resilience, map[Rail]RailAdapter{RailBIFAST: adapter})
	if err != nil {
		t.Fatal(err)
	}

	identity := ServiceIdentity{
		participantID: "bank-a", serviceID: "payments", trustDomain: "bank-a.example",
		certificateSHA256: strings.Repeat("a", 64), notAfter: time.Now().Add(time.Hour),
	}
	request := PaymentRequest{
		Version: SDKVersion, Rail: RailBIFAST, IdempotencyKey: "request-key-000001",
		ParticipantID: "bank-a", AmountMinor: 10000, Currency: "IDR",
		DebtorToken: "debtor-token", CreditorToken: "creditor-token",
		PayloadSHA256: strings.Repeat("b", 64), ExpiresAt: time.Now().Add(time.Minute),
	}
	return gateway, identity, request
}

func TestInstitutionalGatewaySubmitsOnceAndQueriesDuplicate(t *testing.T) {
	adapter := &gatewayTestAdapter{rail: RailBIFAST}
	gateway, identity, request := newGatewayFixture(t, adapter)

	first, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != StatusAccepted || adapter.submit != 1 {
		t.Fatalf("unexpected first result: %+v calls=%d", first, adapter.submit)
	}

	second, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != StatusSettled || adapter.submit != 1 || adapter.query != 1 {
		t.Fatalf("duplicate was resubmitted or not queried: %+v submit=%d query=%d", second, adapter.submit, adapter.query)
	}
}

func TestInstitutionalGatewayRejectsIdentityAndTenantMismatch(t *testing.T) {
	adapter := &gatewayTestAdapter{rail: RailBIFAST}
	gateway, identity, request := newGatewayFixture(t, adapter)

	identity.certificateSHA256 = strings.Repeat("c", 64)
	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); !errors.Is(err, ErrGatewayIdentityScope) {
		t.Fatalf("expected certificate fingerprint denial, got %v", err)
	}
	if adapter.submit != 0 {
		t.Fatal("unauthorized request reached rail adapter")
	}

	identity.certificateSHA256 = strings.Repeat("a", 64)
	identity.trustDomain = "attacker.example"
	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); !errors.Is(err, ErrGatewayIdentityScope) {
		t.Fatalf("expected trust-domain mismatch denial, got %v", err)
	}
	identity.trustDomain = "bank-a.example"
	identity.participantID = "bank-b"
	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); !errors.Is(err, ErrGatewayIdentityScope) {
		t.Fatalf("expected tenant identity denial, got %v", err)
	}
	if adapter.submit != 0 {
		t.Fatal("cross-tenant request reached rail adapter")
	}
}

func TestInstitutionalGatewayDoesNotBlindlyRetryUnknownPayment(t *testing.T) {
	adapter := &gatewayTestAdapter{rail: RailBIFAST, submitErr: errors.New("simulated timeout")}
	gateway, identity, request := newGatewayFixture(t, adapter)

	result, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{})
	if err == nil || result.Status != StatusUnknown || adapter.submit != 1 {
		t.Fatalf("expected one uncertain submission, result=%+v err=%v", result, err)
	}

	adapter.submitErr = nil
	resolved, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != StatusSettled || adapter.submit != 1 || adapter.query != 1 {
		t.Fatalf("unknown payment was blindly resubmitted: %+v submit=%d query=%d", resolved, adapter.submit, adapter.query)
	}
}

func TestInstitutionalGatewayRejectsIdempotencyDigestConflict(t *testing.T) {
	adapter := &gatewayTestAdapter{rail: RailBIFAST}
	gateway, identity, request := newGatewayFixture(t, adapter)
	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); err != nil {
		t.Fatal(err)
	}
	request.AmountMinor++
	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected idempotency digest conflict, got %v", err)
	}
	if adapter.submit != 1 {
		t.Fatal("conflicting payload reached rail adapter")
	}
}

func TestInstitutionalGatewayRequiresStatusReadGrantForDuplicate(t *testing.T) {
	adapter := &gatewayTestAdapter{rail: RailBIFAST}
	gateway, identity, request := newGatewayFixture(t, adapter)
	authorizer, err := NewAuthorizer([]Grant{
		{ParticipantID: "bank-a", ServiceID: "payments", Rail: RailBIFAST, Action: ActionPaymentSubmit},
	}, gatewayAuditSink{})
	if err != nil {
		t.Fatal(err)
	}
	gateway.authorizer = authorizer

	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); err != nil {
		t.Fatal(err)
	}
	if _, err := gateway.Submit(context.Background(), identity, request, AttestationEvidence{}); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("expected status-read authorization denial, got %v", err)
	}
	if adapter.submit != 1 || adapter.query != 0 {
		t.Fatalf("unauthorized status inquiry reached adapter: submit=%d query=%d", adapter.submit, adapter.query)
	}
}
