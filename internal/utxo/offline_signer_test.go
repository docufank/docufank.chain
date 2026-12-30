package utxo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func offlineSignerFixture(t *testing.T) (OfflineSigningRequest, *UTXOSet, *wallet.Wallet, time.Time) {
	t.Helper()
	now := time.Now().UTC()
	owner, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	recipient, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	change, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	outpoint := OutPoint{TxID: strings.Repeat("c", 64), Index: 3}
	ownerAddress := wallet.AddressFromPublic(owner.Public)
	request := OfflineSigningRequest{
		FormatVersion: OfflineSigningFormatVersion,
		NetworkID:     OfflineSigningNetworkID,
		CreatedAt:     now.Add(-time.Minute),
		ChainHeight:   8,
		ChainTip:      strings.Repeat("d", 64),
		Transaction: Transaction{
			Version: 1,
			Inputs:  []TxInput{{PreviousOutPoint: outpoint}},
			Outputs: []TxOutput{
				{Value: 70, Address: wallet.AddressFromPublic(recipient.Public)},
				{Value: 20, Address: wallet.AddressFromPublic(change.Public)},
			},
		},
		Previous: []PreviousOutputClaim{{
			OutPoint: outpoint,
			Value:    100,
			Address:  ownerAddress,
		}},
	}
	set := NewUTXOSet()
	if err := set.Add(outpoint, TxOutput{Value: 100, Address: ownerAddress}); err != nil {
		t.Fatal(err)
	}
	w := &wallet.Wallet{Accounts: []wallet.Account{{
		Label: "founder-test", Address: ownerAddress, Public: owner.Public, Private: owner.Private,
	}}}
	return request, set, w, now
}

func TestOfflineSignerSignsAndImporterVerifies(t *testing.T) {
	request, set, w, now := offlineSignerFixture(t)
	originalDigest, err := request.Digest()
	if err != nil {
		t.Fatal(err)
	}
	signed, amounts, err := SignOfflineSigningRequest(request, set, w, now)
	if err != nil {
		t.Fatalf("sign offline request: %v", err)
	}
	if amounts.InputTotal != 100 || amounts.OutputTotal != 90 || amounts.Fee != 10 {
		t.Fatalf("unexpected amounts: %+v", amounts)
	}
	if signed.Transaction.Inputs[0].Signature == "" || signed.Transaction.Inputs[0].PublicKey == "" {
		t.Fatal("signer did not populate input proof")
	}
	afterSigningDigest, err := request.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if afterSigningDigest != originalDigest || request.Transaction.Inputs[0].Signature != "" {
		t.Fatal("signer mutated the caller's unsigned request")
	}
	encoded, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeOfflineSignedTransaction(encoded, request, set, now)
	if err != nil {
		t.Fatalf("verify signed response: %v", err)
	}
	if decoded.RequestDigest != signed.RequestDigest {
		t.Fatal("request digest changed")
	}
	if decoded.Transaction.Inputs[0].PublicKey != signed.Transaction.Inputs[0].PublicKey ||
		decoded.Transaction.Inputs[0].Signature != signed.Transaction.Inputs[0].Signature {
		t.Fatal("import validation did not preserve the signed input proof")
	}
	if signed.Transaction.Inputs[0].PublicKey == "" || signed.Transaction.Inputs[0].Signature == "" {
		t.Fatal("import validation mutated the original signed transaction")
	}
	if set.Len() != 1 {
		t.Fatal("verification unexpectedly mutated trusted UTXO state")
	}
}

func TestOfflineSignerRejectsFutureDatedRequest(t *testing.T) {
	request, set, w, now := offlineSignerFixture(t)
	request.CreatedAt = now.Add(time.Minute)
	if _, _, err := SignOfflineSigningRequest(request, set, w, now); err == nil {
		t.Fatal("expected future-dated request rejection")
	}
}

func TestOfflineSignerRejectsWalletWithoutInputOwnership(t *testing.T) {
	request, set, _, now := offlineSignerFixture(t)
	other, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	w := &wallet.Wallet{Accounts: []wallet.Account{{
		Address: wallet.AddressFromPublic(other.Public), Public: other.Public, Private: other.Private,
	}}}
	if _, _, err := SignOfflineSigningRequest(request, set, w, now); err == nil {
		t.Fatal("expected non-owned input rejection")
	}
}

func TestOfflineSignedImporterRejectsChangedOutputsAndDigest(t *testing.T) {
	request, set, w, now := offlineSignerFixture(t)
	signed, _, err := SignOfflineSigningRequest(request, set, w, now)
	if err != nil {
		t.Fatal(err)
	}

	changed := signed
	changed.Transaction.Outputs = append([]TxOutput(nil), signed.Transaction.Outputs...)
	changed.Transaction.Outputs[0].Value--
	encoded, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeOfflineSignedTransaction(encoded, request, set, now); err == nil {
		t.Fatal("expected modified output rejection")
	}

	signed.RequestDigest = strings.Repeat("0", 64)
	encoded, err = json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeOfflineSignedTransaction(encoded, request, set, now); err == nil {
		t.Fatal("expected wrong request digest rejection")
	}

	retargeted := request
	retargeted.CreatedAt = now.Add(-30 * time.Second)
	newDigest, err := retargeted.Digest()
	if err != nil {
		t.Fatal(err)
	}
	signed.RequestDigest = newDigest
	encoded, err = json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeOfflineSignedTransaction(encoded, retargeted, set, now); err == nil {
		t.Fatal("expected request retargeting to fail approval attestation")
	}
}

func TestOfflineSignedImporterRejectsSpentInput(t *testing.T) {
	request, set, w, now := offlineSignerFixture(t)
	signed, _, err := SignOfflineSigningRequest(request, set, w, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := set.Spend(request.Transaction.Inputs[0].PreviousOutPoint); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeOfflineSignedTransaction(encoded, request, set, now); err == nil {
		t.Fatal("expected spent input rejection")
	}
}

func TestOfflineSignedImporterRejectsUnknownAndDuplicateJSONFields(t *testing.T) {
	request, set, w, now := offlineSignerFixture(t)
	signed, _, err := SignOfflineSigningRequest(request, set, w, now)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	withUnknown := strings.TrimSuffix(string(encoded), "}") + `, "unexpected": true}`
	if _, err := DecodeOfflineSignedTransaction([]byte(withUnknown), request, set, now); err == nil {
		t.Fatal("expected unknown field rejection")
	}
	withDuplicate := strings.TrimSuffix(string(encoded), "}") + `, "network_id": "attacker-network"}`
	if _, err := DecodeOfflineSignedTransaction([]byte(withDuplicate), request, set, now); err == nil {
		t.Fatal("expected duplicate field rejection")
	}
}
