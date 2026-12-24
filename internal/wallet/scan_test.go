package wallet

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/chain"
	"github.com/docufank/docufank.chain/internal/crypto"
)

func TestScanGenesisBalance(t *testing.T) {
	w := New()

	account, err := w.NewAccount("primary")
	if err != nil {
		t.Fatal(err)
	}

	c := chain.NewWithAlloc(map[string]int64{
		account.Address: 500,
	})

	result, err := w.Scan(c)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	if len(result.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(result.Accounts))
	}

	if result.Accounts[0].Balance != 500 {
		t.Fatalf(
			"expected balance 500, got %d",
			result.Accounts[0].Balance,
		)
	}

	if result.TotalBalance != 500 {
		t.Fatalf(
			"expected total balance 500, got %d",
			result.TotalBalance,
		)
	}

	if result.BlockHeight != 0 {
		t.Fatalf("expected block height 0, got %d", result.BlockHeight)
	}
}

func TestScanRejectsInvalidChain(t *testing.T) {
	w := New()

	if _, err := w.NewAccount("primary"); err != nil {
		t.Fatal(err)
	}

	c := chain.New()
	c.Blocks[0].Hash = "invalid"

	if _, err := w.Scan(c); err == nil {
		t.Fatal("expected invalid chain error")
	}
}

func TestScanRejectsMismatchedPrivateKey(t *testing.T) {
	w := New()

	account, err := w.NewAccount("primary")
	if err != nil {
		t.Fatal(err)
	}

	other, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	account.Private = other.Private
	w.Accounts = []Account{account}

	c := chain.New()

	if _, err := w.Scan(c); err == nil {
		t.Fatal("expected private key mismatch error")
	}
}
