package institutional

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

type receiptKeys struct {
	participant string
	keyID       string
	publicKey   ed25519.PublicKey
}

func (r receiptKeys) ResolveReceiptKey(participantID, keyID string, _ time.Time) (ed25519.PublicKey, bool) {
	if participantID != r.participant || keyID != r.keyID {
		return nil, false
	}
	return r.publicKey, true
}

func signedTestReceipt(t *testing.T, private ed25519.PrivateKey, digest string) SettlementReceipt {
	t.Helper()
	receipt := SettlementReceipt{
		ParticipantID: "participant-a", Rail: RailBIFAST,
		IdempotencyKey: "payment-0001", DigestHex: digest,
		Reference: "rail-ref-001", ReceiptID: "receipt-001",
		AmountMinor: 125000, Currency: "IDR",
		SettledAt: time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC),
		KeyID:     "settlement-key-01",
	}
	sum := receiptDigest(receipt)
	receipt.Signature = ed25519.Sign(private, sum[:])
	return receipt
}

func TestSettlementReceiptVerificationAndReconciliation(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewSettlementReceiptVerifier(receiptKeys{
		participant: "participant-a", keyID: "settlement-key-01", publicKey: public,
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := hex.EncodeToString(make([]byte, 32))
	receipt := signedTestReceipt(t, private, digest)
	if err := verifier.Verify(receipt); err != nil {
		t.Fatal(err)
	}
	record := IdempotencyRecord{
		ParticipantID: "participant-a", IdempotencyKey: "payment-0001",
		DigestHex: digest, Rail: RailBIFAST, Reference: "rail-ref-001",
		Status: StatusSettled,
	}
	report, err := ReconcileSettlementReceipts([]IdempotencyRecord{record}, []SettlementReceipt{receipt}, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Matched) != 1 || len(report.Missing) != 0 || len(report.Unexpected) != 0 || len(report.Mismatched) != 0 {
		t.Fatalf("unexpected reconciliation report: %+v", report)
	}
}

func TestSettlementReceiptRejectsUntrustedOrTamperedReceipt(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewSettlementReceiptVerifier(receiptKeys{
		participant: "participant-a", keyID: "settlement-key-01", publicKey: public,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt := signedTestReceipt(t, private, hex.EncodeToString(make([]byte, 32)))
	receipt.AmountMinor++
	if !errors.Is(verifier.Verify(receipt), ErrReceiptSignature) {
		t.Fatal("expected tampered receipt signature rejection")
	}
	receipt = signedTestReceipt(t, private, hex.EncodeToString(make([]byte, 32)))
	receipt.KeyID = "untrusted-key"
	if !errors.Is(verifier.Verify(receipt), ErrReceiptUntrusted) {
		t.Fatal("expected untrusted receipt key rejection")
	}
}

func TestReconciliationSeparatesMissingUnexpectedAndMismatch(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewSettlementReceiptVerifier(receiptKeys{
		participant: "participant-a", keyID: "settlement-key-01", publicKey: public,
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := hex.EncodeToString(make([]byte, 32))
	receipt := signedTestReceipt(t, private, digest)
	local := []IdempotencyRecord{
		{ParticipantID: "participant-a", IdempotencyKey: "payment-0001", DigestHex: digest, Rail: RailBIFAST},
		{ParticipantID: "participant-a", IdempotencyKey: "payment-0002", DigestHex: digest, Rail: RailBIRTGS},
		{ParticipantID: "participant-a", IdempotencyKey: "payment-0003", DigestHex: digest, Rail: RailBIFAST},
	}
	unexpected := receipt
	unexpected.IdempotencyKey = "payment-9999"
	sum := receiptDigest(unexpected)
	unexpected.Signature = ed25519.Sign(private, sum[:])
	mismatch := receipt
	mismatch.IdempotencyKey = "payment-0002"
	mismatch.Rail = RailBIFAST
	sum = receiptDigest(mismatch)
	mismatch.Signature = ed25519.Sign(private, sum[:])
	report, err := ReconcileSettlementReceipts(local, []SettlementReceipt{receipt, unexpected, mismatch}, verifier)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Matched) != 1 || len(report.Missing) != 1 || len(report.Unexpected) != 1 || len(report.Mismatched) != 1 {
		t.Fatalf("unexpected report classification: %+v", report)
	}
}

func TestReconciliationRejectsDuplicateReceipt(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewSettlementReceiptVerifier(receiptKeys{
		participant: "participant-a", keyID: "settlement-key-01", publicKey: public,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt := signedTestReceipt(t, private, hex.EncodeToString(make([]byte, 32)))
	if _, err := ReconcileSettlementReceipts(nil, []SettlementReceipt{receipt, receipt}, verifier); err == nil {
		t.Fatal("expected duplicate receipt rejection")
	}
}
