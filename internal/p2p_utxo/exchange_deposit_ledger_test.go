package p2p_utxo

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

func ledgerTestEvent(state ExchangeDepositState, block string) ExchangeDeposit {
	txid := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	return ExchangeDeposit{
		ID: txid + ":0", EventID: depositEventID(txid+":0", block, state),
		TxID: txid, Address: utxoblock.GenesisWalletAddress, AccountRef: "acct-ledger-test",
		OutputIndex: 0, ValueDUF: 250000000, BlockHash: block, Confirmations: 3, State: state,
	}
}

func TestExchangeDepositLedgerCreditsOnlyAfterConfirmationAndReversesReorg(t *testing.T) {
	store, err := NewFileExchangeDepositLedgerStore(filepath.Join(t.TempDir(), "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := NewExchangeDepositLedger(store)
	if err != nil {
		t.Fatal(err)
	}
	pending := ledgerTestEvent(ExchangeDepositPending, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	if applied, err := ledger.Apply(pending); err != nil || !applied || ledger.BalanceDUF(pending.AccountRef) != 0 {
		t.Fatalf("pending must not credit: applied=%v balance=%d err=%v", applied, ledger.BalanceDUF(pending.AccountRef), err)
	}
	confirmed := ledgerTestEvent(ExchangeDepositConfirmed, pending.BlockHash)
	if applied, err := ledger.Apply(confirmed); err != nil || !applied || ledger.BalanceDUF(confirmed.AccountRef) != confirmed.ValueDUF {
		t.Fatalf("confirmed credit: applied=%v balance=%d err=%v", applied, ledger.BalanceDUF(confirmed.AccountRef), err)
	}
	if applied, err := ledger.Apply(confirmed); err != nil || applied {
		t.Fatalf("duplicate event must be idempotent: applied=%v err=%v", applied, err)
	}
	reorged := ledgerTestEvent(ExchangeDepositReorged, pending.BlockHash)
	if applied, err := ledger.Apply(reorged); err != nil || !applied || ledger.BalanceDUF(reorged.AccountRef) != 0 {
		t.Fatalf("reorg must reverse confirmed credit: applied=%v balance=%d err=%v", applied, ledger.BalanceDUF(reorged.AccountRef), err)
	}
	if entries := ledger.Entries(); len(entries) != 2 || entries[0].Kind != "deposit_credit" || entries[1].Kind != "deposit_reversal" {
		t.Fatalf("expected immutable credit and reversal entries, got %+v", entries)
	}
}

func TestExchangeDepositLedgerPersistsAndRejectsCorruptSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	store, err := NewFileExchangeDepositLedgerStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := NewExchangeDepositLedger(store)
	if err != nil {
		t.Fatal(err)
	}
	event := ledgerTestEvent(ExchangeDepositConfirmed, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	if _, err := ledger.Apply(event); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewExchangeDepositLedger(store)
	if err != nil || restarted.BalanceDUF(event.AccountRef) != event.ValueDUF {
		t.Fatalf("restart did not restore ledger: balance=%d err=%v", restarted.BalanceDUF(event.AccountRef), err)
	}
	if err := os.WriteFile(path, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewExchangeDepositLedger(store); err == nil {
		t.Fatal("corrupt ledger snapshot must fail closed")
	}
}

func TestExchangeDepositLedgerConcurrentDuplicateEventCreditsOnce(t *testing.T) {
	store, err := NewFileExchangeDepositLedgerStore(filepath.Join(t.TempDir(), "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := NewExchangeDepositLedger(store)
	if err != nil {
		t.Fatal(err)
	}
	event := ledgerTestEvent(ExchangeDepositConfirmed, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	const callers = 32
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	applied := 0
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, applyErr := ledger.Apply(event)
			mu.Lock()
			defer mu.Unlock()
			if applyErr != nil {
				t.Errorf("apply event: %v", applyErr)
			}
			if ok {
				applied++
			}
		}()
	}
	close(start)
	wg.Wait()
	if applied != 1 || ledger.BalanceDUF(event.AccountRef) != event.ValueDUF {
		t.Fatalf("duplicate event credited more than once: applied=%d balance=%d", applied, ledger.BalanceDUF(event.AccountRef))
	}
}

func TestExchangeDepositLedgerCanRecreditAfterRepeatedReorgCycle(t *testing.T) {
	store, err := NewFileExchangeDepositLedgerStore(filepath.Join(t.TempDir(), "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := NewExchangeDepositLedger(store)
	if err != nil {
		t.Fatal(err)
	}
	block := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	first := ledgerTestEvent(ExchangeDepositConfirmed, block)
	if _, err := ledger.Apply(first); err != nil {
		t.Fatal(err)
	}
	reorg := ledgerTestEvent(ExchangeDepositReorged, block)
	reorg.EventID = depositEventID(reorg.ID, block, ExchangeDepositReorged, first.EventID)
	if _, err := ledger.Apply(reorg); err != nil {
		t.Fatal(err)
	}
	second := ledgerTestEvent(ExchangeDepositConfirmed, block)
	second.EventID = depositEventID(second.ID, block, ExchangeDepositConfirmed, reorg.EventID)
	if applied, err := ledger.Apply(second); err != nil || !applied {
		t.Fatalf("reconfirmation after reorg must be a new event: applied=%v err=%v", applied, err)
	}
	if ledger.BalanceDUF(second.AccountRef) != second.ValueDUF {
		t.Fatalf("expected one net credit after reorg and reconfirmation, got %d", ledger.BalanceDUF(second.AccountRef))
	}
}
