package bankingbridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

type SandboxOutcome string

const (
	SandboxAccept  SandboxOutcome = "accept"
	SandboxReject  SandboxOutcome = "reject"
	SandboxTimeout SandboxOutcome = "timeout"
)

type sandboxPayment struct {
	Instruction Instruction
	Digest      string
	Reference   string
	State       State
	ReceiptID   string
}

type SettlementReceipt struct {
	Reference      string
	IdempotencyKey string
	AmountMinor    int64
	Currency       string
	ReceiptID      string
	Status         State
}

type ReconciliationReport struct {
	Matched          int
	MissingFromBank  []string
	UnexpectedAtBank []string
	Mismatched       []string
}

type SandboxAdapter struct {
	mu        sync.Mutex
	rail      Rail
	config    Config
	schnorr   SchnorrVerifier
	bls       BLSVerifierAPI
	next      SandboxOutcome
	sequence  uint64
	storePath string
	byKey     map[string]sandboxPayment
	byRef     map[string]sandboxPayment
}

func NewSandboxAdapter(rail Rail, config Config, schnorr SchnorrVerifier, bls BLSVerifierAPI) (*SandboxAdapter, error) {
	if rail != RailBIFAST && rail != RailBIRTGS {
		return nil, errors.New("unsupported sandbox payment rail")
	}
	if config.Mode != ModeSandbox || config.AllowLiveSubmission {
		return nil, errors.New("sandbox adapter requires sandbox mode and live submission disabled")
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.ParticipantID == "" || schnorr == nil || bls == nil {
		return nil, errors.New("sandbox participant ID and both signature verifiers are required")
	}
	return &SandboxAdapter{
		rail: rail, config: config, schnorr: schnorr, bls: bls,
		byKey: make(map[string]sandboxPayment), byRef: make(map[string]sandboxPayment),
		next: SandboxAccept,
	}, nil
}

// SetNextOutcome is a deterministic test hook. It only changes this in-memory
// simulator and never affects a network connection.
func (s *SandboxAdapter) SetNextOutcome(outcome SandboxOutcome) error {
	if outcome != SandboxAccept && outcome != SandboxReject && outcome != SandboxTimeout {
		return errors.New("invalid sandbox outcome")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next = outcome
	return nil
}

func (s *SandboxAdapter) Submit(ctx context.Context, instruction Instruction, attestation DualAttestation) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if instruction.Rail != s.rail || instruction.ParticipantID != s.config.ParticipantID {
		return "", errors.New("payment rail or participant does not match sandbox adapter")
	}
	if err := instruction.Validate(); err != nil {
		return "", err
	}
	if instruction.ExpiresAtUnix <= time.Now().Unix() {
		return "", errors.New("payment instruction has expired")
	}
	if err := VerifyDualAttestation(instruction, attestation, s.schnorr, s.bls); err != nil {
		return "", err
	}
	digest, err := instruction.Digest()
	if err != nil {
		return "", err
	}
	digestHex := hex.EncodeToString(digest[:])

	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.byKey[instruction.IdempotencyKey]; ok {
		if existing.Digest != digestHex {
			return "", errors.New("idempotency key was reused with different payment content")
		}
		return existing.Reference, nil
	}
	previousSequence := s.sequence
	previousOutcome := s.next
	s.sequence++
	referenceHash := sha256.Sum256([]byte(fmt.Sprintf("DOCUFANK-SANDBOX/%s/%d/%s", s.rail, s.sequence, digestHex)))
	reference := "SBX-" + hex.EncodeToString(referenceHash[:12])
	payment := sandboxPayment{Instruction: instruction, Digest: digestHex, Reference: reference, State: StateSubmitted}
	switch s.next {
	case SandboxAccept:
		payment.State = StateAccepted
	case SandboxReject:
		payment.State = StateRejected
	case SandboxTimeout:
		payment.State = StateUnknown
	}
	s.next = SandboxAccept
	s.byKey[instruction.IdempotencyKey] = payment
	s.byRef[reference] = payment
	if err := s.persistLocked(); err != nil {
		delete(s.byKey, instruction.IdempotencyKey)
		delete(s.byRef, reference)
		s.sequence = previousSequence
		s.next = previousOutcome
		return "", err
	}
	return reference, nil
}

func (s *SandboxAdapter) QueryStatus(ctx context.Context, reference string) (State, error) {
	if err := ctx.Err(); err != nil {
		return StateUnknown, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	payment, ok := s.byRef[reference]
	if !ok {
		return StateUnknown, errors.New("sandbox payment reference not found")
	}
	return payment.State, nil
}

func (s *SandboxAdapter) ResolveUnknown(reference string, authoritativeState State) error {
	if authoritativeState != StateAccepted && authoritativeState != StateRejected {
		return errors.New("unknown outcome can only be reconciled to accepted or rejected")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	payment, ok := s.byRef[reference]
	if !ok || payment.State != StateUnknown {
		return errors.New("payment is not in unknown state")
	}
	previous := payment
	payment.State = authoritativeState
	s.byRef[reference] = payment
	s.byKey[payment.Instruction.IdempotencyKey] = payment
	if err := s.persistLocked(); err != nil {
		s.byRef[reference] = previous
		s.byKey[payment.Instruction.IdempotencyKey] = previous
		return err
	}
	return nil
}

func (s *SandboxAdapter) MarkSettled(reference, receiptID string) error {
	if receiptID == "" {
		return errors.New("sandbox settlement receipt ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	payment, ok := s.byRef[reference]
	if !ok || payment.State != StateAccepted {
		return errors.New("only accepted sandbox payments can be settled")
	}
	previous := payment
	payment.State = StateSettled
	payment.ReceiptID = receiptID
	s.byRef[reference] = payment
	s.byKey[payment.Instruction.IdempotencyKey] = payment
	if err := s.persistLocked(); err != nil {
		s.byRef[reference] = previous
		s.byKey[payment.Instruction.IdempotencyKey] = previous
		return err
	}
	return nil
}

func (s *SandboxAdapter) Reconcile(receipts []SettlementReceipt) ReconciliationReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	report := ReconciliationReport{}
	seen := make(map[string]SettlementReceipt, len(receipts))
	for _, receipt := range receipts {
		if receipt.Reference == "" {
			report.UnexpectedAtBank = append(report.UnexpectedAtBank, "missing-reference")
			continue
		}
		if _, duplicate := seen[receipt.Reference]; duplicate {
			report.Mismatched = append(report.Mismatched, receipt.Reference+":duplicate-receipt")
			continue
		}
		seen[receipt.Reference] = receipt
	}
	for reference, payment := range s.byRef {
		if payment.State != StateSettled {
			continue
		}
		receipt, ok := seen[reference]
		if !ok {
			report.MissingFromBank = append(report.MissingFromBank, reference)
			continue
		}
		if receipt.Status != StateSettled || receipt.IdempotencyKey != payment.Instruction.IdempotencyKey ||
			receipt.AmountMinor != payment.Instruction.AmountMinor || receipt.Currency != payment.Instruction.Currency ||
			receipt.ReceiptID != payment.ReceiptID {
			report.Mismatched = append(report.Mismatched, reference)
			continue
		}
		report.Matched++
		delete(seen, reference)
	}
	for reference := range seen {
		if payment, known := s.byRef[reference]; !known {
			report.UnexpectedAtBank = append(report.UnexpectedAtBank, reference)
		} else if payment.State != StateSettled {
			report.Mismatched = append(report.Mismatched, reference+":receipt-for-nonsettled-payment")
		}
	}
	return report
}
