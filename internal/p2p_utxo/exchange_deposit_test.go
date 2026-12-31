package p2p_utxo

import (
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestExchangeDepositTrackerPendingConfirmAndReorg(t *testing.T) {
	tracker, err := NewExchangeDepositTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	deposit := ExchangeDeposit{
		ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:0",
		TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		OutputIndex: 0, Address: utxoblock.GenesisWalletAddress, AccountRef: "acct-opaque-01",
		ValueDUF: 125000000, BlockHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", BlockHeight: 10, Confirmations: 1,
	}
	pending, err := tracker.Reconcile([]ExchangeDeposit{deposit})
	if err != nil || len(pending) != 1 || pending[0].State != ExchangeDepositPending {
		t.Fatalf("pending observation: events=%+v err=%v", pending, err)
	}
	deposit.Confirmations = 3
	confirmed, err := tracker.Reconcile([]ExchangeDeposit{deposit})
	if err != nil || len(confirmed) != 1 || confirmed[0].State != ExchangeDepositConfirmed {
		t.Fatalf("confirmation transition: events=%+v err=%v", confirmed, err)
	}
	reorged, err := tracker.Reconcile(nil)
	if err != nil || len(reorged) != 1 || reorged[0].State != ExchangeDepositReorged {
		t.Fatalf("reorg transition: events=%+v err=%v", reorged, err)
	}
	again, err := tracker.Reconcile(nil)
	if err != nil || len(again) != 0 {
		t.Fatalf("repeated reorg must not emit duplicate transition: events=%+v err=%v", again, err)
	}
}

func TestExchangeDepositTrackerReinclusionOnDifferentFork(t *testing.T) {
	tracker, err := NewExchangeDepositTracker(2)
	if err != nil {
		t.Fatal(err)
	}
	deposit := ExchangeDeposit{
		ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb:1",
		TxID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		OutputIndex: 1, Address: utxoblock.GenesisWalletAddress, AccountRef: "acct-opaque-02",
		ValueDUF: 500, BlockHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", BlockHeight: 5, Confirmations: 2,
	}
	if events, err := tracker.Reconcile([]ExchangeDeposit{deposit}); err != nil || len(events) != 1 || events[0].State != ExchangeDepositConfirmed {
		t.Fatalf("initial confirmation: %+v %v", events, err)
	}
	deposit.BlockHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	deposit.Confirmations = 1
	events, err := tracker.Reconcile([]ExchangeDeposit{deposit})
	if err != nil || len(events) != 2 || events[0].State != ExchangeDepositReorged || events[1].State != ExchangeDepositPending {
		t.Fatalf("fork reinclusion should reverse old and emit pending new observation: %+v %v", events, err)
	}
}

func TestExchangeDepositTrackerRejectsInvalidThresholdAndObservation(t *testing.T) {
	if _, err := NewExchangeDepositTracker(0); err == nil {
		t.Fatal("zero confirmation threshold must fail")
	}
	tracker, err := NewExchangeDepositTracker(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tracker.Reconcile([]ExchangeDeposit{{ID: "bad"}}); err == nil {
		t.Fatal("invalid observation must fail")
	}
}

func TestExchangeIndexerExtractsMonitoredNonCoinbaseOutputs(t *testing.T) {
	db, _, receiverAddress, _ := buildExchangeSpendChain(t, 0)
	indexer, err := NewExchangeIndexer(t.TempDir() + "/index.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := indexer.Sync(db.GenesisHash, db.Blocks); err != nil {
		t.Fatal(err)
	}
	observed, err := indexer.ExchangeDepositOutputs(map[string]string{receiverAddress: "acct-opaque-03"}, uint64(len(db.Blocks)-1))
	if err != nil {
		t.Fatal(err)
	}
	if len(observed) != 1 || observed[0].Address != receiverAddress || observed[0].AccountRef != "acct-opaque-03" || observed[0].ValueDUF <= 0 {
		t.Fatalf("unexpected deposit observations: %+v", observed)
	}
	if _, err := indexer.ExchangeDepositOutputs(map[string]string{"invalid": "acct"}, uint64(len(db.Blocks)-1)); err == nil {
		t.Fatal("invalid monitored address must fail")
	}
}
