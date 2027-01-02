package p2p_utxo

import (
	"errors"
	"fmt"
)

// ExchangeDepositMonitor coordinates active-chain observations, reorg-aware
// state transitions, and the durable local ledger. The ledger is authoritative
// for restoring watcher state after a process restart.
type ExchangeDepositMonitor struct {
	indexer         *ExchangeIndexer
	tracker         *ExchangeDepositTracker
	ledger          *ExchangeDepositLedger
	addressAccounts map[string]string
}

func NewExchangeDepositMonitor(indexer *ExchangeIndexer, tracker *ExchangeDepositTracker, ledger *ExchangeDepositLedger, addressAccounts map[string]string) (*ExchangeDepositMonitor, error) {
	if indexer == nil || tracker == nil || ledger == nil || len(addressAccounts) == 0 {
		return nil, errors.New("exchange indexer, tracker, ledger, and deposit address mapping are required")
	}
	mapping := make(map[string]string, len(addressAccounts))
	for address, accountRef := range addressAccounts {
		mapping[address] = accountRef
	}
	if err := tracker.Restore(ledger.ObservedDeposits()); err != nil {
		return nil, fmt.Errorf("restore deposit watcher state: %w", err)
	}
	return &ExchangeDepositMonitor{
		indexer: indexer, tracker: tracker, ledger: ledger, addressAccounts: mapping,
	}, nil
}

// Scan reconciles the verified active-chain index at tipHeight. Ledger writes
// are applied before the tracker is advanced permanently; after a partial
// failure, the tracker is reset from the durable ledger so a later scan can
// safely retry the missing transition.
func (m *ExchangeDepositMonitor) Scan(tipHeight uint64) ([]ExchangeDeposit, error) {
	if m == nil {
		return nil, errors.New("exchange deposit monitor is nil")
	}
	if err := m.tracker.Restore(m.ledger.ObservedDeposits()); err != nil {
		return nil, fmt.Errorf("restore watcher state: %w", err)
	}
	active, err := m.indexer.ExchangeDepositOutputs(m.addressAccounts, tipHeight)
	if err != nil {
		return nil, fmt.Errorf("observe active-chain deposits: %w", err)
	}
	events, err := m.tracker.Reconcile(active)
	if err != nil {
		return nil, fmt.Errorf("reconcile active-chain deposits: %w", err)
	}
	for _, event := range events {
		if _, err := m.ledger.Apply(event); err != nil {
			_ = m.tracker.Restore(m.ledger.ObservedDeposits())
			return nil, fmt.Errorf("apply deposit ledger event %s: %w", event.EventID, err)
		}
	}
	if err := m.tracker.Restore(m.ledger.ObservedDeposits()); err != nil {
		return nil, fmt.Errorf("refresh watcher state from ledger: %w", err)
	}
	return events, nil
}
