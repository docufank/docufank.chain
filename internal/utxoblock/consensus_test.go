package utxoblock

import (
	"strings"
	"testing"

	"github.com/docufank/docufank.chain/internal/crypto"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/wallet"
)

func newConsensusTest(t *testing.T) (
	*ConsensusState,
	crypto.KeyPair,
	utxo.OutPoint,
) {
	t.Helper()

	key, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	address := wallet.AddressFromPublic(key.Public)

	set := utxo.NewUTXOSet()

	previous := utxo.OutPoint{
		TxID:  strings.Repeat("a", 64),
		Index: 0,
	}

	if err := set.Add(previous, utxo.TxOutput{
		Value:   100,
		Address: address,
	}); err != nil {
		t.Fatal(err)
	}

	state, err := NewConsensusState(set, 0)
	if err != nil {
		t.Fatal(err)
	}

	return state, key, previous
}

func makeConsensusBlock(
	t *testing.T,
	previousHash string,
	transactions []utxo.Transaction,
) *BlockV2 {
	t.Helper()

	b, err := NewBlockV2(
		1,
		previousHash,
		transactions,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := b.Mine(); err != nil {
		t.Fatal(err)
	}

	return b
}

func makeCoinbase(
	address string,
	value int64,
) utxo.Transaction {
	return utxo.Transaction{
		Version:  1,
		Coinbase: true,
		Outputs: []utxo.TxOutput{
			{
				Value:   value,
				Address: address,
			},
		},
	}
}

func makeRegularTransaction(
	t *testing.T,
	key crypto.KeyPair,
	previous utxo.OutPoint,
) utxo.Transaction {
	t.Helper()

	address := wallet.AddressFromPublic(key.Public)

	tx := utxo.Transaction{
		Version: 1,
		Inputs: []utxo.TxInput{
			{
				PreviousOutPoint: previous,
			},
		},
		Outputs: []utxo.TxOutput{
			{
				Value:   90,
				Address: address,
			},
		},
	}

	if err := tx.SignInput(0, key.Private); err != nil {
		t.Fatal(err)
	}

	return tx
}

func TestValidateBlockV2Success(t *testing.T) {
	state, key, previous := newConsensusTest(t)

	address := wallet.AddressFromPublic(key.Public)

	regular := makeRegularTransaction(t, key, previous)

	// Fee transaksi = 100 - 90 = 10.
	// Coinbase = subsidy + fee.
	const subsidy int64 = 3_333_333_333

	coinbase := makeCoinbase(address, subsidy+10)

	b := makeConsensusBlock(
		t,
		strings.Repeat("0", 64),
		[]utxo.Transaction{
			coinbase,
			regular,
		},
	)

	err := ValidateBlockV2(
		b,
		state,
		1,
		strings.Repeat("0", 64),
		0,
	)
	if err != nil {
		t.Fatalf("valid block rejected: %v", err)
	}

	if state.TotalMiningIssued != subsidy {
		t.Fatalf(
			"unexpected mining issuance: got %d, want %d",
			state.TotalMiningIssued,
			subsidy,
		)
	}

	if state.TotalIssued != 700_000_000_000_000+subsidy {
		t.Fatalf("unexpected total issuance: %d", state.TotalIssued)
	}

	if _, exists := state.UTXO.Get(previous); exists {
		t.Fatal("previous UTXO was not spent")
	}
}

func TestValidateBlockV2RejectsExcessiveCoinbase(t *testing.T) {
	state, key, previous := newConsensusTest(t)

	address := wallet.AddressFromPublic(key.Public)

	regular := makeRegularTransaction(t, key, previous)

	coinbase := makeCoinbase(address, 3_333_333_344)

	b := makeConsensusBlock(
		t,
		strings.Repeat("0", 64),
		[]utxo.Transaction{
			coinbase,
			regular,
		},
	)

	before := state.UTXO.Snapshot()

	err := ValidateBlockV2(
		b,
		state,
		1,
		strings.Repeat("0", 64),
		0,
	)
	if err == nil {
		t.Fatal("expected excessive coinbase rejection")
	}

	if len(state.UTXO.Snapshot()) != len(before) {
		t.Fatal("UTXO changed after invalid block")
	}

	if state.TotalMiningIssued != 0 {
		t.Fatal("mining issuance changed after invalid block")
	}

	if state.TotalIssued != 700_000_000_000_000 {
		t.Fatal("total issuance changed after invalid block")
	}
}

func TestValidateBlockV2RejectsMultipleCoinbase(t *testing.T) {
	state, key, _ := newConsensusTest(t)

	address := wallet.AddressFromPublic(key.Public)

	first := makeCoinbase(address, 1)
	second := makeCoinbase(address, 1)

	b := makeConsensusBlock(
		t,
		strings.Repeat("0", 64),
		[]utxo.Transaction{
			first,
			second,
		},
	)

	err := ValidateBlockV2(
		b,
		state,
		1,
		strings.Repeat("0", 64),
		0,
	)
	if err == nil {
		t.Fatal("expected multiple coinbase rejection")
	}
}

func TestValidateBlockV2RejectsInvalidTransaction(t *testing.T) {
	state, key, previous := newConsensusTest(t)

	address := wallet.AddressFromPublic(key.Public)

	regular := makeRegularTransaction(t, key, previous)

	// Ubah output setelah signature dibuat.
	regular.Outputs[0].Value = 80

	coinbase := makeCoinbase(address, 3_333_333_333)

	b := makeConsensusBlock(
		t,
		strings.Repeat("0", 64),
		[]utxo.Transaction{
			coinbase,
			regular,
		},
	)

	before := state.UTXO.Snapshot()

	err := ValidateBlockV2(
		b,
		state,
		1,
		strings.Repeat("0", 64),
		0,
	)
	if err == nil {
		t.Fatal("expected invalid transaction rejection")
	}

	if len(state.UTXO.Snapshot()) != len(before) {
		t.Fatal("UTXO changed after invalid transaction")
	}

	if _, exists := state.UTXO.Get(previous); !exists {
		t.Fatal("original UTXO was lost")
	}
}

func TestValidateBlockV2RejectsWrongHeight(t *testing.T) {
	state, key, _ := newConsensusTest(t)

	address := wallet.AddressFromPublic(key.Public)

	b := makeConsensusBlock(
		t,
		strings.Repeat("0", 64),
		[]utxo.Transaction{
			makeCoinbase(address, 3_333_333_333),
		},
	)

	err := ValidateBlockV2(
		b,
		state,
		2,
		strings.Repeat("0", 64),
		0,
	)
	if err == nil {
		t.Fatal("expected wrong block height rejection")
	}
}
