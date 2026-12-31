//go:build cgo

package bankingbridge

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	blst "github.com/supranational/blst/bindings/go"
)

type sandboxSchnorrSigner struct {
	keyID string
	key   *btcec.PrivateKey
}

func (s sandboxSchnorrSigner) SignSchnorr(_ context.Context, digest [32]byte) (Signature, error) {
	sig, err := schnorr.Sign(s.key, digest[:])
	if err != nil {
		return Signature{}, err
	}
	return Signature{Scheme: SchemeBIP340, KeyID: s.keyID, Bytes: sig.Serialize()}, nil
}

type sandboxBLSSigner struct {
	keyID string
	key   *blst.SecretKey
}

func (s sandboxBLSSigner) SignBLS(_ context.Context, digest [32]byte) (Signature, error) {
	sig := new(blst.P2Affine).Sign(s.key, digest[:], []byte(BLSSignatureDST))
	return Signature{Scheme: SchemeBLSPOP, KeyID: s.keyID, Bytes: sig.Compress()}, nil
}

func newSandboxSigners(t *testing.T) (*KeyRegistry, sandboxSchnorrSigner, sandboxBLSSigner, BIP340Verifier, BLSVerifier) {
	t.Helper()
	registry := NewKeyRegistry()
	secret := make([]byte, 32)
	secret[31] = 3
	schnorrKey, _ := btcec.PrivKeyFromBytes(secret)
	schnorrID := "sandbox-schnorr"
	if err := registry.RegisterSchnorr(schnorrID, schnorr.SerializePubKey(schnorrKey.PubKey())); err != nil {
		t.Fatal(err)
	}
	ikm := make([]byte, 32)
	for i := range ikm {
		ikm[i] = 0x55
	}
	blsKey := blst.KeyGen(ikm)
	blsID := "sandbox-bls"
	blsPK := new(blst.P1Affine).From(blsKey).Compress()
	pop := new(blst.P2Affine).Sign(blsKey, blsPK, []byte(BLSPopDST)).Compress()
	if err := registry.RegisterBLS(blsID, blsPK, pop); err != nil {
		t.Fatal(err)
	}
	return registry,
		sandboxSchnorrSigner{keyID: schnorrID, key: schnorrKey},
		sandboxBLSSigner{keyID: blsID, key: blsKey},
		BIP340Verifier{Keys: registry}, BLSVerifier{Keys: registry}
}

func signedSandboxPayment(t *testing.T, rail Rail, key string, schnorrSigner SchnorrSigner, blsSigner BLSSigner) (Instruction, DualAttestation) {
	t.Helper()
	instruction := validInstruction()
	instruction.Rail = rail
	instruction.IdempotencyKey = key
	instruction.ExpiresAtUnix = time.Now().Add(time.Hour).Unix()
	attestation, err := CreateDualAttestation(context.Background(), instruction, schnorrSigner, blsSigner)
	if err != nil {
		t.Fatal(err)
	}
	return instruction, attestation
}

func TestBIFASTSandboxIdempotencyAndSettlementReconciliation(t *testing.T) {
	registry, schnorrSigner, blsSigner, schnorrVerifier, blsVerifier := newSandboxSigners(t)
	_ = registry
	adapter, err := NewSandboxAdapter(RailBIFAST, Config{Mode: ModeSandbox, ParticipantID: "participant-sandbox"}, schnorrVerifier, blsVerifier)
	if err != nil {
		t.Fatal(err)
	}
	instruction, attestation := signedSandboxPayment(t, RailBIFAST, "bifast-001", schnorrSigner, blsSigner)
	reference, err := adapter.Submit(context.Background(), instruction, attestation)
	if err != nil {
		t.Fatal(err)
	}
	retryReference, err := adapter.Submit(context.Background(), instruction, attestation)
	if err != nil || retryReference != reference {
		t.Fatalf("idempotent retry mismatch: %q %v", retryReference, err)
	}
	changed := instruction
	changed.AmountMinor++
	changedAttestation, err := CreateDualAttestation(context.Background(), changed, schnorrSigner, blsSigner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Submit(context.Background(), changed, changedAttestation); err == nil {
		t.Fatal("idempotency key reuse with altered amount was accepted")
	}
	state, err := adapter.QueryStatus(context.Background(), reference)
	if err != nil || state != StateAccepted {
		t.Fatalf("unexpected sandbox status %q: %v", state, err)
	}
	if err := adapter.MarkSettled(reference, "BANK-SBX-RECEIPT-001"); err != nil {
		t.Fatal(err)
	}
	report := adapter.Reconcile([]SettlementReceipt{{
		Reference: reference, IdempotencyKey: instruction.IdempotencyKey,
		AmountMinor: instruction.AmountMinor, Currency: instruction.Currency,
		ReceiptID: "BANK-SBX-RECEIPT-001", Status: StateSettled,
	}})
	if report.Matched != 1 || len(report.MissingFromBank) != 0 || len(report.UnexpectedAtBank) != 0 || len(report.Mismatched) != 0 {
		t.Fatalf("unexpected reconciliation report: %+v", report)
	}
}

func TestBIRTGSSandboxUnknownOutcomeMustBeReconciled(t *testing.T) {
	_, schnorrSigner, blsSigner, schnorrVerifier, blsVerifier := newSandboxSigners(t)
	adapter, err := NewSandboxAdapter(RailBIRTGS, Config{Mode: ModeSandbox, ParticipantID: "participant-sandbox"}, schnorrVerifier, blsVerifier)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.SetNextOutcome(SandboxTimeout); err != nil {
		t.Fatal(err)
	}
	instruction, attestation := signedSandboxPayment(t, RailBIRTGS, "rtgs-001", schnorrSigner, blsSigner)
	reference, err := adapter.Submit(context.Background(), instruction, attestation)
	if err != nil {
		t.Fatal(err)
	}
	state, err := adapter.QueryStatus(context.Background(), reference)
	if err != nil || state != StateUnknown {
		t.Fatalf("timeout must be represented as unknown, got %q: %v", state, err)
	}
	if err := adapter.ResolveUnknown(reference, StateAccepted); err != nil {
		t.Fatal(err)
	}
	if err := adapter.MarkSettled(reference, "RTGS-SBX-RECEIPT-001"); err != nil {
		t.Fatal(err)
	}
	report := adapter.Reconcile(nil)
	if len(report.MissingFromBank) != 1 || report.MissingFromBank[0] != reference {
		t.Fatalf("missing bank-side receipt was not detected: %+v", report)
	}
}

type sandboxPartyResolver struct{}

func (sandboxPartyResolver) ResolvePaymentParty(_ context.Context, token string) (PaymentParty, error) {
	switch token {
	case "debtor-token":
		return PaymentParty{Name: "Sandbox Debtor", AccountID: "SYNTHETIC-DEBTOR-001", AgentBICFI: "SBXIIDJ1XXX"}, nil
	case "creditor-token":
		return PaymentParty{Name: "Sandbox Creditor", AccountID: "SYNTHETIC-CREDITOR-001", AgentBICFI: "SBXIIDJ1XXX"}, nil
	default:
		return PaymentParty{}, ErrPartyNotFound
	}
}

func TestPacs008MappingUsesParticipantProfileAndOffchainPartyResolver(t *testing.T) {
	instruction := validInstruction()
	instruction.IdempotencyKey = "ISO20022-SBX-001"
	xmlBytes, err := BuildPacs00800108(context.Background(), instruction, ISO20022Profile{
		MessageDefinitionID: Pacs00800108, SettlementMethod: "CLRG", SettlementDate: "2026-12-31", ChargeBearer: "SLEV",
	}, sandboxPartyResolver{}, time.Date(2026, 12, 31, 1, 2, 3, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var parsed isoDocument
	if err := xml.Unmarshal(xmlBytes, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.XMLNS != "urn:iso:std:iso:20022:tech:xsd:pacs.008.001.08" {
		t.Fatalf("unexpected ISO 20022 namespace %q", parsed.XMLNS)
	}
	if len(parsed.Message.CreditTransfers) != 1 {
		t.Fatalf("expected one credit transfer, got %d", len(parsed.Message.CreditTransfers))
	}
	tx := parsed.Message.CreditTransfers[0]
	if tx.InterbankSettlementAmount.Value != "125000" || tx.InterbankSettlementAmount.Currency != "IDR" {
		t.Fatalf("IDR integer amount was not mapped correctly: %+v", tx.InterbankSettlementAmount)
	}
	if tx.Debtor.Name != "Sandbox Debtor" || tx.Creditor.Name != "Sandbox Creditor" {
		t.Fatal("off-chain party details were not mapped")
	}
}

func TestSandboxConcurrentRetriesShareOneReference(t *testing.T) {
	_, schnorrSigner, blsSigner, schnorrVerifier, blsVerifier := newSandboxSigners(t)
	adapter, err := NewSandboxAdapter(RailBIFAST, Config{Mode: ModeSandbox, ParticipantID: "participant-sandbox"}, schnorrVerifier, blsVerifier)
	if err != nil {
		t.Fatal(err)
	}
	instruction, attestation := signedSandboxPayment(t, RailBIFAST, "bifast-concurrent-001", schnorrSigner, blsSigner)
	const workers = 32
	references := make(chan string, workers)
	errorsFound := make(chan error, workers)
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			reference, submitErr := adapter.Submit(context.Background(), instruction, attestation)
			if submitErr != nil {
				errorsFound <- submitErr
				return
			}
			references <- reference
		}()
	}
	group.Wait()
	close(references)
	close(errorsFound)
	for submitErr := range errorsFound {
		t.Fatal(submitErr)
	}
	var first string
	count := 0
	for reference := range references {
		if first == "" {
			first = reference
		}
		if reference != first {
			t.Fatalf("concurrent idempotent submissions produced different references: %q != %q", reference, first)
		}
		count++
	}
	if count != workers {
		t.Fatalf("got %d successful retries, want %d", count, workers)
	}
}

func TestPersistentSandboxRecoversPaymentAcrossProcessRestart(t *testing.T) {
	_, schnorrSigner, blsSigner, schnorrVerifier, blsVerifier := newSandboxSigners(t)
	path := filepath.Join(t.TempDir(), "sandbox-state", "bifast.json")
	config := Config{Mode: ModeSandbox, ParticipantID: "participant-sandbox"}

	first, err := NewPersistentSandboxAdapter(RailBIFAST, config, schnorrVerifier, blsVerifier, path)
	if err != nil {
		t.Fatal(err)
	}
	instruction, attestation := signedSandboxPayment(t, RailBIFAST, "bifast-restart-001", schnorrSigner, blsSigner)
	reference, err := first.Submit(context.Background(), instruction, attestation)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("sandbox state permissions = %o, want 600", info.Mode().Perm())
	}

	// A new adapter instance models process restart and state recovery.
	second, err := NewPersistentSandboxAdapter(RailBIFAST, config, schnorrVerifier, blsVerifier, path)
	if err != nil {
		t.Fatal(err)
	}
	state, err := second.QueryStatus(context.Background(), reference)
	if err != nil || state != StateAccepted {
		t.Fatalf("recovered payment state = %q, want accepted: %v", state, err)
	}
	if err := second.MarkSettled(reference, "BANK-SBX-RESTART-RECEIPT"); err != nil {
		t.Fatal(err)
	}

	third, err := NewPersistentSandboxAdapter(RailBIFAST, config, schnorrVerifier, blsVerifier, path)
	if err != nil {
		t.Fatal(err)
	}
	state, err = third.QueryStatus(context.Background(), reference)
	if err != nil || state != StateSettled {
		t.Fatalf("recovered settlement state = %q, want settled: %v", state, err)
	}
	report := third.Reconcile([]SettlementReceipt{{
		Reference: reference, IdempotencyKey: instruction.IdempotencyKey,
		AmountMinor: instruction.AmountMinor, Currency: instruction.Currency,
		ReceiptID: "BANK-SBX-RESTART-RECEIPT", Status: StateSettled,
	}})
	if report.Matched != 1 || len(report.Mismatched) != 0 || len(report.MissingFromBank) != 0 {
		t.Fatalf("recovered settlement did not reconcile: %+v", report)
	}
}

func TestPersistentSandboxRejectsCorruptedSnapshot(t *testing.T) {
	_, _, _, schnorrVerifier, blsVerifier := newSandboxSigners(t)
	path := filepath.Join(t.TempDir(), "corrupt.json")
	if err := os.WriteFile(path, []byte("not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := NewPersistentSandboxAdapter(RailBIFAST,
		Config{Mode: ModeSandbox, ParticipantID: "participant-sandbox"},
		schnorrVerifier, blsVerifier, path)
	if err == nil {
		t.Fatal("corrupted sandbox snapshot was accepted")
	}
}
