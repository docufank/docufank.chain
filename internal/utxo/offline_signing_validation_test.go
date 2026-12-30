package utxo

import (
	"math"
	"testing"
	"time"
)

func trustedUTXOSet(t *testing.T, request OfflineSigningRequest) *UTXOSet {
	t.Helper()
	set := NewUTXOSet()
	for _, claim := range request.Previous {
		if err := set.Add(claim.OutPoint, TxOutput{Value: claim.Value, Address: claim.Address}); err != nil {
			t.Fatal(err)
		}
	}
	return set
}

func TestValidateOfflineSigningRequestAgainstUTXO(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	amounts, err := ValidateOfflineSigningRequestAgainstUTXO(request, trustedUTXOSet(t, request), now)
	if err != nil {
		t.Fatalf("validate trusted request: %v", err)
	}
	if amounts.InputTotal != 100 || amounts.OutputTotal != 90 || amounts.Fee != 10 {
		t.Fatalf("unexpected amounts: %+v", amounts)
	}
}

func TestValidateOfflineSigningRequestRejectsUntrustedClaims(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	set := trustedUTXOSet(t, request)

	request.Previous[0].Value++
	if _, err := ValidateOfflineSigningRequestAgainstUTXO(request, set, now); err == nil {
		t.Fatal("expected modified previous-output value rejection")
	}

	request = validOfflineRequest(t, now)
	request.Previous[0].Address = request.Transaction.Outputs[0].Address
	if _, err := ValidateOfflineSigningRequestAgainstUTXO(request, trustedUTXOSet(t, validOfflineRequest(t, now)), now); err == nil {
		t.Fatal("expected modified previous-output owner rejection")
	}
}

func TestValidateOfflineSigningRequestRejectsMissingUTXOAndNilView(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	if _, err := ValidateOfflineSigningRequestAgainstUTXO(request, nil, now); err == nil {
		t.Fatal("expected nil trusted UTXO view rejection")
	}
	if _, err := ValidateOfflineSigningRequestAgainstUTXO(request, NewUTXOSet(), now); err == nil {
		t.Fatal("expected missing UTXO rejection")
	}
}

func TestValidateOfflineSigningRequestRejectsOutputsAboveInputs(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	request.Transaction.Outputs[0].Value = 101
	if _, err := ValidateOfflineSigningRequestAgainstUTXO(request, trustedUTXOSet(t, request), now); err == nil {
		t.Fatal("expected outputs above inputs rejection")
	}
}

func TestValidateOfflineSigningRequestRejectsInputOverflow(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	first := request.Previous[0]
	second := first
	second.OutPoint.Index++
	second.Value = 1
	first.Value = math.MaxInt64
	request.Transaction.Inputs = append(request.Transaction.Inputs, TxInput{PreviousOutPoint: second.OutPoint})
	request.Previous = []PreviousOutputClaim{first, second}
	set := NewUTXOSet()
	if err := set.Add(first.OutPoint, TxOutput{Value: first.Value, Address: first.Address}); err != nil {
		t.Fatal(err)
	}
	if err := set.Add(second.OutPoint, TxOutput{Value: second.Value, Address: second.Address}); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateOfflineSigningRequestAgainstUTXO(request, set, now); err == nil {
		t.Fatal("expected input total overflow rejection")
	}
}
