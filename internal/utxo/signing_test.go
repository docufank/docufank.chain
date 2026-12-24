package utxo

import (
	"testing"

	walletcrypto "github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func TestMultiInputSignaturesRemainValid(t *testing.T) {
	firstWallet, err := walletcrypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	secondWallet, err := walletcrypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	recipient, err := walletcrypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	set := NewUTXOSet()

	firstFunding := Transaction{
		Version: 1,
		Outputs: []TxOutput{
			{
				Value:   100,
				Address: wallet.AddressFromPublic(firstWallet.Public),
			},
		},
	}

	secondFunding := Transaction{
		Version: 1,
		Outputs: []TxOutput{
			{
				Value:   100,
				Address: wallet.AddressFromPublic(secondWallet.Public),
			},
		},
	}

	firstID, err := firstFunding.ID()
	if err != nil {
		t.Fatal(err)
	}

	secondID, err := secondFunding.ID()
	if err != nil {
		t.Fatal(err)
	}

	firstOutPoint := OutPoint{
		TxID:  firstID,
		Index: 0,
	}

	secondOutPoint := OutPoint{
		TxID:  secondID,
		Index: 0,
	}

	if err := set.Add(firstOutPoint, firstFunding.Outputs[0]); err != nil {
		t.Fatal(err)
	}

	if err := set.Add(secondOutPoint, secondFunding.Outputs[0]); err != nil {
		t.Fatal(err)
	}

	transaction := Transaction{
		Version: 1,
		Inputs: []TxInput{
			{PreviousOutPoint: firstOutPoint},
			{PreviousOutPoint: secondOutPoint},
		},
		Outputs: []TxOutput{
			{
				Value:   190,
				Address: wallet.AddressFromPublic(recipient.Public),
			},
		},
	}

	// Tandatangani input pertama.
	if err := transaction.SignInput(0, firstWallet.Private); err != nil {
		t.Fatal(err)
	}

	firstSignature := transaction.Inputs[0].Signature

	// Tandatangani input kedua.
	if err := transaction.SignInput(1, secondWallet.Private); err != nil {
		t.Fatal(err)
	}

	// Signature pertama tidak boleh berubah.
	if transaction.Inputs[0].Signature != firstSignature {
		t.Fatal("signing second input changed first signature")
	}

	// Kedua signature harus tetap valid.
	fee, err := ValidateTransaction(set, transaction)
	if err != nil {
		t.Fatalf("multi-input transaction rejected: %v", err)
	}

	if fee != 10 {
		t.Fatalf("expected fee 10, got %d", fee)
	}
}
