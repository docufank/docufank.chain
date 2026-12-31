package p2p_utxo

import (
	"path/filepath"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func TestExchangeDepositMonitorRestoresReorgStateAfterRestart(t *testing.T) {
	store, err := NewFileExchangeDepositLedgerStore(filepath.Join(t.TempDir(), "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := NewExchangeDepositLedger(store)
	if err != nil {
		t.Fatal(err)
	}
	block := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	confirmed := ledgerTestEvent(ExchangeDepositConfirmed, block)
	if _, err := ledger.Apply(confirmed); err != nil {
		t.Fatal(err)
	}

	restartedLedger, err := NewExchangeDepositLedger(store)
	if err != nil {
		t.Fatal(err)
	}
	tracker, err := NewExchangeDepositTracker(3)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracker.Restore(restartedLedger.ObservedDeposits()); err != nil {
		t.Fatal(err)
	}
	events, err := tracker.Reconcile(nil)
	if err != nil || len(events) != 1 || events[0].State != ExchangeDepositReorged {
		t.Fatalf("restart must preserve enough watcher state to detect reorg: events=%+v err=%v", events, err)
	}
	if _, err := restartedLedger.Apply(events[0]); err != nil {
		t.Fatal(err)
	}
	if restartedLedger.BalanceDUF(confirmed.AccountRef) != 0 {
		t.Fatalf("restart reorg must reverse prior credit, got %d", restartedLedger.BalanceDUF(confirmed.AccountRef))
	}
	_ = utxoblock.GenesisWalletAddress
}
