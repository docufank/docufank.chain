package main

import (
	"testing"
	"time"

	"github.com/docufank/docufank.chain/internal/storage"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func TestBuildOfflineSigningRequestUsesVerifiedGenesisUTXO(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	recipientWallet := wallet.New()
	recipient, err := recipientWallet.NewAccount("recipient")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	request, amounts, err := buildOfflineSigningRequest(db, founderV2Address, recipient.Address, 1000, 100, now)
	if err != nil {
		t.Fatalf("build offline request: %v", err)
	}
	if err := request.ValidateStructure(now); err != nil {
		t.Fatalf("validate built request: %v", err)
	}
	if request.ChainHeight != 0 || request.ChainTip != db.Blocks[0].Hash {
		t.Fatal("request checkpoint does not match the database tip")
	}
	if len(request.Transaction.Inputs) != 1 || len(request.Transaction.Outputs) != 2 {
		t.Fatalf("unexpected transaction shape: inputs=%d outputs=%d", len(request.Transaction.Inputs), len(request.Transaction.Outputs))
	}
	if amounts.InputTotal != db.UTXOs[0].Output.Value || amounts.Fee != 100 || amounts.OutputTotal != amounts.InputTotal-100 {
		t.Fatalf("unexpected amount calculation: %+v", amounts)
	}
	if request.Transaction.Outputs[0].Address != recipient.Address || request.Transaction.Outputs[0].Value != 1000 {
		t.Fatal("recipient output does not match the requested payment")
	}
	if request.Transaction.Outputs[1].Address != founderV2Address {
		t.Fatal("change output is not returned to the source address")
	}
}

func TestBuildOfflineSigningRequestRejectsInvalidAndInsufficientInputs(t *testing.T) {
	db, err := storage.NewDatabaseV2()
	if err != nil {
		t.Fatal(err)
	}
	recipientWallet := wallet.New()
	recipient, err := recipientWallet.NewAccount("recipient")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, _, err := buildOfflineSigningRequest(db, founderV2Address, recipient.Address, 1, -1, now); err == nil {
		t.Fatal("expected negative fee rejection")
	}
	if _, _, err := buildOfflineSigningRequest(db, "invalid", recipient.Address, 1, 0, now); err == nil {
		t.Fatal("expected invalid sender rejection")
	}
	if _, _, err := buildOfflineSigningRequest(db, founderV2Address, recipient.Address, db.UTXOs[0].Output.Value, 1, now); err == nil {
		t.Fatal("expected insufficient funds rejection")
	}
}
