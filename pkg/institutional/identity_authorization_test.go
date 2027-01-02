package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"math/big"
	"net/url"
	"testing"
	"time"
)

type revocationStub struct {
	revoked bool
	err     error
}

func (r revocationStub) CheckCertificate(context.Context, *x509.Certificate) (bool, error) {
	return r.revoked, r.err
}

type auditStub struct {
	events []AuditEvent
	err    error
}

func (a *auditStub) Append(_ context.Context, event AuditEvent) error {
	if a.err != nil {
		return a.err
	}
	a.events = append(a.events, event)
	return nil
}

type approvalStub struct{ err error }

func (a approvalStub) VerifyApproval(context.Context, Approval) error {
	return a.err
}

func makeClientTLSState(t *testing.T, now time.Time, uri string) tls.ConnectionState {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	parsedURI, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(7),
		Subject:               pkix.Name{CommonName: "test-institution-service"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:                  []*url.URL{parsedURI},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, publicKey, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.ConnectionState{
		HandshakeComplete: true,
		PeerCertificates:  []*x509.Certificate{cert},
		VerifiedChains:    [][]*x509.Certificate{{cert}},
	}
}

func TestAuthenticateTLSClientRequiresVerifiedCertificateAndRevocationCheck(t *testing.T) {
	now := time.Now().UTC()
	state := makeClientTLSState(t, now, "spiffe://bank.example/participants/bank-01/services/payments")
	profile := TLSIdentityProfile{
		TrustDomain: "bank.example",
		Revocation:  revocationStub{},
		Now:         func() time.Time { return now },
	}
	identity, err := AuthenticateTLSClient(context.Background(), state, profile)
	if err != nil {
		t.Fatal(err)
	}
	if identity.participantID != "bank-01" || identity.serviceID != "payments" || len(identity.certificateSHA256) != 64 {
		t.Fatalf("unexpected identity: %+v", identity)
	}
}

func TestAuthenticateTLSClientFailsClosed(t *testing.T) {
	now := time.Now().UTC()
	state := makeClientTLSState(t, now, "spiffe://bank.example/participants/bank-01/services/payments")
	missingChecker := TLSIdentityProfile{
		TrustDomain: "bank.example",
		Now:         func() time.Time { return now },
	}
	if _, err := AuthenticateTLSClient(context.Background(), state, missingChecker); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected missing revocation checker denial, got %v", err)
	}
	revokedProfile := TLSIdentityProfile{
		TrustDomain: "bank.example",
		Revocation:  revocationStub{revoked: true},
		Now:         func() time.Time { return now },
	}
	if _, err := AuthenticateTLSClient(context.Background(), state, revokedProfile); !errors.Is(err, ErrCertificateRevoked) {
		t.Fatalf("expected revocation denial, got %v", err)
	}
	unavailableProfile := TLSIdentityProfile{
		TrustDomain: "bank.example",
		Revocation:  revocationStub{err: errors.New("status source offline")},
		Now:         func() time.Time { return now },
	}
	if _, err := AuthenticateTLSClient(context.Background(), state, unavailableProfile); !errors.Is(err, ErrCertificateStatusUnavailable) {
		t.Fatalf("expected unknown status fail-closed, got %v", err)
	}
	state.VerifiedChains = nil
	if _, err := AuthenticateTLSClient(context.Background(), state, TLSIdentityProfile{
		TrustDomain: "bank.example",
		Revocation:  revocationStub{},
		Now:         func() time.Time { return now },
	}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected unverified chain denial, got %v", err)
	}
}

func TestAuthenticateTLSClientRejectsWrongTrustDomainAndURI(t *testing.T) {
	now := time.Now().UTC()
	state := makeClientTLSState(t, now, "spiffe://attacker.example/participants/bank-01/services/payments")
	profile := TLSIdentityProfile{
		TrustDomain: "bank.example",
		Revocation:  revocationStub{},
		Now:         func() time.Time { return now },
	}
	if _, err := AuthenticateTLSClient(context.Background(), state, profile); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected trust domain rejection, got %v", err)
	}
}

func TestAuthorizerUsesExactLeastPrivilegeGrant(t *testing.T) {
	audit := &auditStub{}
	auth, err := NewAuthorizer([]Grant{{
		ParticipantID: "bank-01",
		ServiceID:     "payments",
		Rail:          RailBIFAST,
		Action:        ActionPaymentSubmit,
	}}, audit)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := sha256.Sum256([]byte("certificate"))
	identity := ServiceIdentity{
		participantID:     "bank-01",
		serviceID:         "payments",
		certificateSHA256: hex.EncodeToString(fingerprint[:]),
		notAfter:          time.Now().Add(time.Hour),
	}
	if err := auth.Authorize(context.Background(), identity, RailBIFAST, ActionPaymentSubmit, "request-01"); err != nil {
		t.Fatal(err)
	}
	if err := auth.Authorize(context.Background(), identity, RailBIRTGS, ActionPaymentSubmit, "request-02"); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("expected rail scope denial, got %v", err)
	}
	if len(audit.events) != 2 || !audit.events[0].Allowed || audit.events[1].Allowed {
		t.Fatalf("expected allow and deny audit events, got %+v", audit.events)
	}
}

func TestAuthorizerFailsClosedWhenAuditUnavailable(t *testing.T) {
	audit := &auditStub{err: errors.New("audit storage down")}
	auth, err := NewAuthorizer([]Grant{{
		ParticipantID: "bank-01",
		ServiceID:     "payments",
		Rail:          RailBIFAST,
		Action:        ActionPaymentSubmit,
	}}, audit)
	if err != nil {
		t.Fatal(err)
	}
	identity := ServiceIdentity{
		participantID:     "bank-01",
		serviceID:         "payments",
		certificateSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		notAfter:          time.Now().Add(time.Hour),
	}
	if err := auth.Authorize(context.Background(), identity, RailBIFAST, ActionPaymentSubmit, "request-01"); !errors.Is(err, ErrAuditUnavailable) {
		t.Fatalf("expected audit fail-closed error, got %v", err)
	}
}

func TestNewAuthorizerRejectsWildcardAndDuplicateGrants(t *testing.T) {
	audit := &auditStub{}
	wildcard := Grant{
		ParticipantID: "*",
		ServiceID:     "payments",
		Rail:          RailBIFAST,
		Action:        ActionPaymentSubmit,
	}
	if _, err := NewAuthorizer([]Grant{wildcard}, audit); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected wildcard rejection, got %v", err)
	}
	grant := Grant{
		ParticipantID: "bank-01",
		ServiceID:     "payments",
		Rail:          RailBIFAST,
		Action:        ActionPaymentSubmit,
	}
	if _, err := NewAuthorizer([]Grant{grant, grant}, audit); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected duplicate grant rejection, got %v", err)
	}
}

func TestVerifyDualApprovalRequiresTwoDistinctApprovers(t *testing.T) {
	now := time.Now().UTC()
	approval := Approval{
		ParticipantID: "bank-01",
		OperationID:   "rotate-key-01",
		DigestHex:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ApproverID:    "operator-a",
		ExpiresAt:     now.Add(time.Minute),
		Signature:     []byte{1},
	}
	approvals := [2]Approval{approval, approval}
	if err := VerifyDualApproval(context.Background(), approvals, "bank-01", "rotate-key-01", approval.DigestHex, now, approvalStub{}); !errors.Is(err, ErrDualApprovalRequired) {
		t.Fatalf("expected same-approver rejection, got %v", err)
	}
	approvals[1].ApproverID = "operator-b"
	if err := VerifyDualApproval(context.Background(), approvals, "bank-01", "rotate-key-01", approval.DigestHex, now, approvalStub{}); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDualApproval(context.Background(), approvals, "bank-02", "rotate-key-01", approval.DigestHex, now, approvalStub{}); !errors.Is(err, ErrDualApprovalRequired) {
		t.Fatalf("expected participant mismatch rejection, got %v", err)
	}
}

func TestPrivilegedActionsRequireDualApproval(t *testing.T) {
	audit := &auditStub{}
	auth, err := NewAuthorizer([]Grant{{
		ParticipantID: "bank-01",
		ServiceID:     "payments",
		Rail:          RailBIFAST,
		Action:        ActionKeyRotate,
	}}, audit)
	if err != nil {
		t.Fatal(err)
	}
	identity := ServiceIdentity{
		participantID:     "bank-01",
		serviceID:         "payments",
		certificateSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		notAfter:          time.Now().Add(time.Hour),
	}
	if err := auth.Authorize(context.Background(), identity, RailBIFAST, ActionKeyRotate, "request-01"); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("expected direct privileged action denial, got %v", err)
	}
	now := time.Now().UTC()
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	first := Approval{
		ParticipantID: "bank-01",
		OperationID:   "rotate-01",
		DigestHex:     digest,
		ApproverID:    "operator-a",
		ExpiresAt:     now.Add(time.Minute),
		Signature:     []byte{1},
	}
	second := first
	second.ApproverID = "operator-b"
	if err := auth.AuthorizeWithApprovals(
		context.Background(), identity, RailBIFAST, ActionKeyRotate, "request-02",
		"rotate-01", digest, [2]Approval{first, second}, approvalStub{},
	); err != nil {
		t.Fatalf("expected dual-approved action, got %v", err)
	}
	if len(audit.events) != 2 || audit.events[0].Allowed || !audit.events[1].Allowed {
		t.Fatalf("expected denied then approved audit events, got %+v", audit.events)
	}
}
