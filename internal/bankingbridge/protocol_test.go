package bankingbridge

import "testing"

func validInstruction() Instruction {
	return Instruction{
		Version:             1,
		Rail:                RailBIFAST,
		IdempotencyKey:      "payment-unique-001",
		ParticipantID:       "participant-sandbox",
		AmountMinor:         125000,
		Currency:            "IDR",
		DebtorToken:         "debtor-token",
		CreditorToken:       "creditor-token",
		OffchainPayloadHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpiresAtUnix:       1893456000,
	}
}

func TestInstructionDigestIsDomainAndRailBound(t *testing.T) {
	first := validInstruction()
	digest, err := first.Digest()
	if err != nil {
		t.Fatal(err)
	}

	changed := first
	changed.Rail = RailBIRTGS
	other, err := changed.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if digest == other {
		t.Fatal("different payment rails produced the same digest")
	}

	changed = first
	changed.AmountMinor++
	other, err = changed.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if digest == other {
		t.Fatal("different amounts produced the same digest")
	}
}

func TestBridgeConfigFailsClosed(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("default config: %v", err)
	}
	if err := (Config{Mode: ModeSandbox, AllowLiveSubmission: true}).Validate(); err == nil {
		t.Fatal("sandbox must reject live submissions")
	}
	if err := (Config{Mode: ModeProduction, AllowLiveSubmission: true}).Validate(); err == nil {
		t.Fatal("production must require participant approval and security controls")
	}
}

func TestPaymentStateMachine(t *testing.T) {
	if !ValidTransition(StateSubmitted, StateUnknown) {
		t.Fatal("submitted -> unknown must be allowed for timeout reconciliation")
	}
	if !ValidTransition(StateUnknown, StateSettled) {
		t.Fatal("unknown -> settled must be allowed after authoritative status query")
	}
	if ValidTransition(StatePrepared, StateSettled) {
		t.Fatal("prepared must not jump directly to settled")
	}
	if ValidTransition(StateSettled, StateSubmitted) {
		t.Fatal("settled state must be terminal")
	}
}

func TestProductionModeRemainsLockedUntilExternalCertification(t *testing.T) {
	config := Config{
		Mode: ModeProduction, ParticipantID: "approved-participant",
		ApprovalReference: "approval-reference", HSMRequired: true,
		DualControlRequired: true, MutualTLSRequired: true, AllowLiveSubmission: true,
	}
	if err := config.Validate(); err == nil {
		t.Fatal("production mode must remain locked until a certified live connector is implemented")
	}
}
