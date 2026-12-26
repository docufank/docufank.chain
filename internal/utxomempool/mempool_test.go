package utxomempool

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func createTestWallet(t *testing.T) crypto.KeyPair {
	t.Helper()

	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	return kp
}

func createFundingUTXO(
	t *testing.T,
	set *utxo.UTXOSet,
	kp crypto.KeyPair,
	value int64,
) utxo.OutPoint {
	t.Helper()

	funding := utxo.Transaction{
		Version: 1,
		Outputs: []utxo.TxOutput{
			{
				Value:   value,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	}

	txid, err := funding.ID()
	if err != nil {
		t.Fatal(err)
	}

	outpoint := utxo.OutPoint{
		TxID:  txid,
		Index: 0,
	}

	if err := set.Add(outpoint, funding.Outputs[0]); err != nil {
		t.Fatal(err)
	}

	return outpoint
}

func createSpendTransaction(
	t *testing.T,
	outpoint utxo.OutPoint,
	privateKey string,
	outputs []utxo.TxOutput,
) utxo.Transaction {
	t.Helper()

	transaction := utxo.Transaction{
		Version: 1,
		Inputs: []utxo.TxInput{
			{
				PreviousOutPoint: outpoint,
			},
		},
		Outputs: outputs,
	}

	if err := transaction.SignInput(0, privateKey); err != nil {
		t.Fatal(err)
	}

	return transaction
}

func TestAddValidTransaction(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)

	outpoint := createFundingUTXO(t, set, kp, 100)

	transaction := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   90,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	pool := New()

	if err := pool.Add(transaction, set); err != nil {
		t.Fatalf("valid transaction rejected: %v", err)
	}

	if pool.Len() != 1 {
		t.Fatalf("expected 1 transaction, got %d", pool.Len())
	}
}

func TestRejectDuplicateTransaction(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)

	outpoint := createFundingUTXO(t, set, kp, 100)

	transaction := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   90,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	pool := New()

	if err := pool.Add(transaction, set); err != nil {
		t.Fatal(err)
	}

	if err := pool.Add(transaction, set); err == nil {
		t.Fatal("duplicate transaction should be rejected")
	}
}

func TestRejectDoubleSpend(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)

	outpoint := createFundingUTXO(t, set, kp, 100)

	first := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   90,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	second := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   80,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	pool := New()

	if err := pool.Add(first, set); err != nil {
		t.Fatal(err)
	}

	if err := pool.Add(second, set); err == nil {
		t.Fatal("double spend should be rejected")
	}

	if pool.Len() != 1 {
		t.Fatalf("expected 1 transaction, got %d", pool.Len())
	}
}

func TestAcceptChildTransaction(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)

	outpoint := createFundingUTXO(t, set, kp, 100)

	parent := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   90,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	parentID, err := parent.ID()
	if err != nil {
		t.Fatal(err)
	}

	childOutpoint := utxo.OutPoint{
		TxID:  parentID,
		Index: 0,
	}

	child := createSpendTransaction(
		t,
		childOutpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   80,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	pool := New()

	if err := pool.Add(parent, set); err != nil {
		t.Fatal(err)
	}

	if err := pool.Add(child, set); err != nil {
		t.Fatalf("valid child transaction rejected: %v", err)
	}

	if pool.Len() != 2 {
		t.Fatalf("expected 2 transactions, got %d", pool.Len())
	}
}

func TestRemoveParentRemovesChildren(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)

	outpoint := createFundingUTXO(t, set, kp, 100)

	parent := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   90,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	parentID, err := parent.ID()
	if err != nil {
		t.Fatal(err)
	}

	child := createSpendTransaction(
		t,
		utxo.OutPoint{
			TxID:  parentID,
			Index: 0,
		},
		kp.Private,
		[]utxo.TxOutput{
			{
				Value:   80,
				Address: wallet.AddressFromPublic(kp.Public),
			},
		},
	)

	pool := New()

	if err := pool.Add(parent, set); err != nil {
		t.Fatal(err)
	}

	if err := pool.Add(child, set); err != nil {
		t.Fatal(err)
	}

	removed := pool.Remove(parentID)

	if removed != 2 {
		t.Fatalf("expected 2 removed transactions, got %d", removed)
	}

	if pool.Len() != 0 {
		t.Fatalf("expected empty mempool, got %d", pool.Len())
	}
}

func TestAddDeepCopiesTransaction(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)
	outpoint := createFundingUTXO(t, set, kp, 100)

	transaction := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{{
			Value:   90,
			Address: wallet.AddressFromPublic(kp.Public),
		}},
	)

	expected := cloneTransaction(transaction)
	pool := New()

	if err := pool.Add(transaction, set); err != nil {
		t.Fatal(err)
	}

	// Mutasi transaksi milik pemanggil setelah Add.
	transaction.Inputs[0].Signature = "tampered"
	transaction.Outputs[0].Value = 1

	stored := pool.Snapshot()
	if len(stored) != 1 {
		t.Fatalf("expected 1 transaction, got %d", len(stored))
	}

	if stored[0].Inputs[0].Signature != expected.Inputs[0].Signature {
		t.Fatal("mempool input was changed through caller transaction")
	}

	if stored[0].Outputs[0].Value != expected.Outputs[0].Value {
		t.Fatal("mempool output was changed through caller transaction")
	}
}

func TestSnapshotDeepCopiesTransaction(t *testing.T) {
	set := utxo.NewUTXOSet()
	kp := createTestWallet(t)
	outpoint := createFundingUTXO(t, set, kp, 100)

	transaction := createSpendTransaction(
		t,
		outpoint,
		kp.Private,
		[]utxo.TxOutput{{
			Value:   90,
			Address: wallet.AddressFromPublic(kp.Public),
		}},
	)

	pool := New()
	if err := pool.Add(transaction, set); err != nil {
		t.Fatal(err)
	}

	expected := pool.Snapshot()

	// Mutasi hasil Snapshot tidak boleh mengubah data internal.
	snapshot := pool.Snapshot()
	snapshot[0].Inputs[0].Signature = "tampered"
	snapshot[0].Outputs[0].Value = 1

	actual := pool.Snapshot()
	if actual[0].Inputs[0].Signature != expected[0].Inputs[0].Signature {
		t.Fatal("mempool input was changed through Snapshot")
	}

	if actual[0].Outputs[0].Value != expected[0].Outputs[0].Value {
		t.Fatal("mempool output was changed through Snapshot")
	}
}
