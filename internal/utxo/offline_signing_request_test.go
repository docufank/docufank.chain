package utxo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func validOfflineRequest(t *testing.T, now time.Time) OfflineSigningRequest {
	t.Helper()
	key, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	recipient, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	outpoint := OutPoint{TxID: strings.Repeat("a", 64), Index: 2}
	return OfflineSigningRequest{
		FormatVersion: OfflineSigningFormatVersion,
		NetworkID:     OfflineSigningNetworkID,
		CreatedAt:     now.Add(-time.Minute).UTC(),
		ChainHeight:   42,
		ChainTip:      strings.Repeat("b", 64),
		Transaction: Transaction{
			Version: 1,
			Inputs:  []TxInput{{PreviousOutPoint: outpoint}},
			Outputs: []TxOutput{{
				Value:   90,
				Address: wallet.AddressFromPublic(recipient.Public),
			}},
		},
		Previous: []PreviousOutputClaim{{
			OutPoint: outpoint,
			Value:    100,
			Address:  wallet.AddressFromPublic(key.Public),
		}},
	}
}

func TestOfflineSigningRequestRoundTrip(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeOfflineSigningRequest(encoded, now)
	if err != nil {
		t.Fatalf("decode valid request: %v", err)
	}
	first, err := request.Digest()
	if err != nil {
		t.Fatal(err)
	}
	second, err := decoded.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("request digest changed after round trip")
	}
}

func TestOfflineSigningRequestRejectsWrongNetwork(t *testing.T) {
	request := validOfflineRequest(t, time.Now().UTC())
	request.NetworkID = "docufank-other-network"
	if err := request.ValidateStructure(time.Now().UTC()); err == nil {
		t.Fatal("expected wrong network rejection")
	}
}

func TestOfflineSigningRequestRejectsMissingOrDuplicateClaims(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	request.Previous = nil
	if err := request.ValidateStructure(now); err == nil {
		t.Fatal("expected missing claim rejection")
	}

	request = validOfflineRequest(t, now)
	request.Previous = append(request.Previous, request.Previous[0])
	if err := request.ValidateStructure(now); err == nil {
		t.Fatal("expected duplicate claim rejection")
	}
}

func TestOfflineSigningRequestRejectsSignedInput(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	request.Transaction.Inputs[0].Signature = "already-signed"
	if err := request.ValidateStructure(now); err == nil {
		t.Fatal("expected signed input rejection")
	}
}

func TestOfflineSigningRequestRejectsExpiredAndFutureRequests(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	expired := now.Add(-time.Second)
	request.ExpiresAt = &expired
	if err := request.ValidateStructure(now); err == nil {
		t.Fatal("expected expired request rejection")
	}

	request = validOfflineRequest(t, now)
	request.CreatedAt = now.Add(10 * time.Minute)
	if err := request.ValidateStructure(now); err == nil {
		t.Fatal("expected future creation time rejection")
	}
}

func TestDecodeOfflineSigningRequestRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	withUnknown := strings.TrimSuffix(string(encoded), "}") + `,"unexpected":true}`
	if _, err := DecodeOfflineSigningRequest([]byte(withUnknown), now); err == nil {
		t.Fatal("expected unknown field rejection")
	}
	withTrailing := append(append([]byte{}, encoded...), []byte(` {}`)...)
	if _, err := DecodeOfflineSigningRequest(withTrailing, now); err == nil {
		t.Fatal("expected trailing JSON rejection")
	}
}

func TestDecodeOfflineSigningRequestRejectsOversizedPayload(t *testing.T) {
	if _, err := DecodeOfflineSigningRequest(make([]byte, MaxOfflineSigningRequest+1), time.Now()); err == nil {
		t.Fatal("expected oversized request rejection")
	}
}

func TestOfflineSigningRequestRejectsDuplicateInputs(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	request.Transaction.Inputs = append(request.Transaction.Inputs, request.Transaction.Inputs[0])
	request.Previous = append(request.Previous, request.Previous[0])
	if err := request.ValidateStructure(now); err == nil {
		t.Fatal("expected duplicate input rejection")
	}
}


func TestDecodeOfflineSigningRequestRejectsDuplicateJSONMembers(t *testing.T) {
	now := time.Now().UTC()
	request := validOfflineRequest(t, now)
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}

	// Duplicate a top-level field with a conflicting value. The standard
	// encoding/json decoder accepts this unless the request parser rejects it.
	withDuplicate := strings.TrimSuffix(string(encoded), "}") +
		`, "network_id": "attacker-network"}`
	if _, err := DecodeOfflineSigningRequest([]byte(withDuplicate), now); err == nil {
		t.Fatal("expected duplicate JSON member rejection")
	}
}
