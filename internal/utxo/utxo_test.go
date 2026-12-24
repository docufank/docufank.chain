package utxo

import (
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func testKey(t *testing.T) crypto.KeyPair {
	t.Helper()

	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	return kp
}

func TestOutPointValidation(t *testing.T) {
	outpoint := OutPoint{
		TxID:  strings.Repeat("a", 64),
		Index: 0,
	}

	if err := outpoint.Validate(); err != nil {
		t.Fatal(err)
	}

	invalid := OutPoint{TxID: "invalid"}

	if err := invalid.Validate(); err == nil {
		t.Fatal("expected invalid outpoint error")
	}
}

func TestOutputValidation(t *testing.T) {
	kp := testKey(t)

	output := TxOutput{
		Value:   100,
		Address: wallet.AddressFromPublic(kp.Public),
	}

	if err := output.Validate(); err != nil {
		t.Fatal(err)
	}

	output.Value = 0

	if err := output.Validate(); err == nil {
		t.Fatal("expected invalid output value")
	}
}

func TestApplyTransaction(t *testing.T) {
	kp := testKey(t)

	address := wallet.AddressFromPublic(kp.Public)

	set := NewUTXOSet()

	previous := OutPoint{
		TxID:  strings.Repeat("a", 64),
		Index: 0,
	}

	if err := set.Add(previous, TxOutput{
		Value:   100,
		Address: address,
	}); err != nil {
		t.Fatal(err)
	}

	tx := Transaction{
		Version: 1,
		Inputs: []TxInput{
			{PreviousOutPoint: previous},
		},
		Outputs: []TxOutput{
			{
				Value:   70,
				Address: address,
			},
			{
				Value:   29,
				Address: address,
			},
		},
	}

	if err := tx.SignInput(0, kp.Private); err != nil {
		t.Fatal(err)
	}

	fee, err := set.ApplyTransaction(tx)
	if err != nil {
		t.Fatal(err)
	}

	if fee != 1 {
		t.Fatalf("expected fee 1, got %d", fee)
	}

	if set.Len() != 2 {
		t.Fatalf("expected 2 UTXOs, got %d", set.Len())
	}

	if _, exists := set.Get(previous); exists {
		t.Fatal("spent UTXO still exists")
	}
}

func TestDoubleSpendRejected(t *testing.T) {
	kp := testKey(t)

	address := wallet.AddressFromPublic(kp.Public)

	set := NewUTXOSet()

	previous := OutPoint{
		TxID:  strings.Repeat("b", 64),
		Index: 0,
	}

	if err := set.Add(previous, TxOutput{
		Value:   100,
		Address: address,
	}); err != nil {
		t.Fatal(err)
	}

	tx := Transaction{
		Version: 1,
		Inputs: []TxInput{
			{PreviousOutPoint: previous},
		},
		Outputs: []TxOutput{
			{
				Value:   90,
				Address: address,
			},
		},
	}

	if err := tx.SignInput(0, kp.Private); err != nil {
		t.Fatal(err)
	}

	if _, err := set.ApplyTransaction(tx); err != nil {
		t.Fatal(err)
	}

	if _, err := set.ApplyTransaction(tx); err == nil {
		t.Fatal("expected double-spend rejection")
	}
}

func TestOutputsCannotExceedInputs(t *testing.T) {
	kp := testKey(t)

	address := wallet.AddressFromPublic(kp.Public)

	set := NewUTXOSet()

	previous := OutPoint{
		TxID:  strings.Repeat("c", 64),
		Index: 0,
	}

	if err := set.Add(previous, TxOutput{
		Value:   100,
		Address: address,
	}); err != nil {
		t.Fatal(err)
	}

	tx := Transaction{
		Version: 1,
		Inputs: []TxInput{
			{PreviousOutPoint: previous},
		},
		Outputs: []TxOutput{
			{
				Value:   101,
				Address: address,
			},
		},
	}

	if err := tx.SignInput(0, kp.Private); err != nil {
		t.Fatal(err)
	}

	if _, err := set.ApplyTransaction(tx); err == nil {
		t.Fatal("expected outputs exceed inputs error")
	}

	if set.Len() != 1 {
		t.Fatal("UTXO set changed after failed transaction")
	}
}

func TestCoinbase(t *testing.T) {
	kp := testKey(t)

	address := wallet.AddressFromPublic(kp.Public)

	set := NewUTXOSet()

	tx := Transaction{
		Version:  1,
		Coinbase: true,
		Outputs: []TxOutput{
			{
				Value:   50,
				Address: address,
			},
		},
	}

	if err := set.ApplyCoinbase(tx, 50); err != nil {
		t.Fatal(err)
	}

	if set.Len() != 1 {
		t.Fatal("expected one coinbase UTXO")
	}

	tooMuch := Transaction{
		Version:  1,
		Coinbase: true,
		Outputs: []TxOutput{
			{
				Value:   51,
				Address: address,
			},
		},
	}

	if err := set.ApplyCoinbase(tooMuch, 50); err == nil {
		t.Fatal("expected excessive coinbase rejection")
	}
}

func TestSignatureCannotAuthorizeModifiedOutput(t *testing.T) {
	kp := testKey(t)

	address := wallet.AddressFromPublic(kp.Public)

	set := NewUTXOSet()

	previous := OutPoint{
		TxID:  strings.Repeat("d", 64),
		Index: 0,
	}

	if err := set.Add(previous, TxOutput{
		Value:   100,
		Address: address,
	}); err != nil {
		t.Fatal(err)
	}

	tx := Transaction{
		Version: 1,
		Inputs: []TxInput{
			{PreviousOutPoint: previous},
		},
		Outputs: []TxOutput{
			{
				Value:   90,
				Address: address,
			},
		},
	}

	if err := tx.SignInput(0, kp.Private); err != nil {
		t.Fatal(err)
	}

	tx.Outputs[0].Value = 80

	if _, err := set.ApplyTransaction(tx); err == nil {
		t.Fatal("modified transaction should fail signature verification")
	}

	if set.Len() != 1 {
		t.Fatal("UTXO set changed after invalid signature")
	}
}
