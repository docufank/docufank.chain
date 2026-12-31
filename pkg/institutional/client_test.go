package institutional

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testVerifier struct{ err error }

func (v testVerifier) Verify(context.Context, PaymentRequest, [32]byte, AttestationEvidence) error {
	return v.err
}

type testTransport struct {
	calls  int
	result Result
	err    error
}

func (t *testTransport) SandboxOnly() bool { return true }

func (t *testTransport) SubmitSandbox(context.Context, PaymentRequest, AttestationEvidence) (Result, error) {
	t.calls++
	return t.result, t.err
}

type nonSandboxTransport struct{}

func (nonSandboxTransport) SandboxOnly() bool { return false }

func (nonSandboxTransport) SubmitSandbox(context.Context, PaymentRequest, AttestationEvidence) (Result, error) {
	return Result{}, nil
}

func validRequest(now time.Time) PaymentRequest {
	return PaymentRequest{
		Version: SDKVersion, Rail: RailBIFAST, IdempotencyKey: "payment-0001",
		ParticipantID: "participant-a", AmountMinor: 125000, Currency: "IDR",
		DebtorToken: "debtor-token", CreditorToken: "creditor-token",
		PayloadSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpiresAt:     now.Add(time.Minute),
	}
}

func validEvidence(t *testing.T, request PaymentRequest) AttestationEvidence {
	t.Helper()
	digest, err := request.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return AttestationEvidence{
		DigestHex:    fmtHex(digest[:]),
		SchnorrKeyID: "institution-schnorr-01", SchnorrSig: make([]byte, 64),
		BLSKeyID:     "institution-bls-01", BLSSig: make([]byte, 96),
	}
}

func fmtHex(value []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(value)*2)
	for i, b := range value {
		out[i*2] = digits[b>>4]
		out[i*2+1] = digits[b&15]
	}
	return string(out)
}

func TestNewProductionClientIsLocked(t *testing.T) {
	if _, err := NewProductionClient(); !errors.Is(err, ErrProductionUnavailable) {
		t.Fatalf("expected production lock, got %v", err)
	}
}

func TestSubmitRequiresVerifierAndSandboxTransport(t *testing.T) {
	if _, err := NewSandboxClient(nil, &testTransport{}); err == nil {
		t.Fatal("expected nil verifier rejection")
	}
	if _, err := NewSandboxClient(testVerifier{}, nil); err == nil {
		t.Fatal("expected nil transport rejection")
	}
	if _, err := NewSandboxClient(testVerifier{}, nonSandboxTransport{}); err == nil {
		t.Fatal("expected non-sandbox transport rejection")
	}
}

func TestSubmitVerifiesBeforeTransport(t *testing.T) {
	now := time.Now().UTC()
	request := validRequest(now)
	transport := &testTransport{result: Result{Reference: "sandbox-123", Status: StatusAccepted}}
	client, err := NewSandboxClient(testVerifier{}, transport)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return now }
	result, err := client.Submit(context.Background(), request, validEvidence(t, request))
	if err != nil {
		t.Fatal(err)
	}
	if result.Reference != "sandbox-123" || transport.calls != 1 {
		t.Fatalf("unexpected result or call count: %+v calls=%d", result, transport.calls)
	}
}

func TestSubmitFailsClosedOnVerifierError(t *testing.T) {
	now := time.Now().UTC()
	request := validRequest(now)
	transport := &testTransport{result: Result{Reference: "should-not-run", Status: StatusAccepted}}
	client, err := NewSandboxClient(testVerifier{err: errors.New("signature invalid")}, transport)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return now }
	_, err = client.Submit(context.Background(), request, validEvidence(t, request))
	if !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("expected verification failure, got %v", err)
	}
	if transport.calls != 0 {
		t.Fatal("transport called after failed verification")
	}
}

func TestSubmitRejectsExpiredRequestBeforeTransport(t *testing.T) {
	now := time.Now().UTC()
	request := validRequest(now)
	request.ExpiresAt = now.Add(-time.Second)
	transport := &testTransport{}
	client, err := NewSandboxClient(testVerifier{}, transport)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return now }
	_, err = client.Submit(context.Background(), request, AttestationEvidence{})
	if err == nil {
		t.Fatal("expected expired request rejection")
	}
	if transport.calls != 0 {
		t.Fatal("transport called for expired request")
	}
}

func TestSubmitRejectsMismatchedDigest(t *testing.T) {
	now := time.Now().UTC()
	request := validRequest(now)
	evidence := validEvidence(t, request)
	evidence.DigestHex = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	transport := &testTransport{}
	client, err := NewSandboxClient(testVerifier{}, transport)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return now }
	_, err = client.Submit(context.Background(), request, evidence)
	if !errors.Is(err, ErrInvalidEvidence) {
		t.Fatalf("expected invalid evidence, got %v", err)
	}
	if transport.calls != 0 {
		t.Fatal("transport called for mismatched digest")
	}
}

func TestDigestBindsEveryPaymentField(t *testing.T) {
	now := time.Now().UTC()
	first := validRequest(now)
	d1, err := first.Digest()
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.AmountMinor++
	d2, err := second.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Fatal("digest did not bind amount")
	}
}

func TestTransportResultMustBeValid(t *testing.T) {
	now := time.Now().UTC()
	request := validRequest(now)
	transport := &testTransport{result: Result{Reference: "", Status: StatusAccepted}}
	client, err := NewSandboxClient(testVerifier{}, transport)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return now }
	_, err = client.Submit(context.Background(), request, validEvidence(t, request))
	if err == nil {
		t.Fatal("expected invalid transport result rejection")
	}
}
