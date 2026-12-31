package p2p_utxo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/docufank/docufank.chain/internal/wallet"
)

type ExchangeDepositState string

const (
	ExchangeDepositPending   ExchangeDepositState = "pending"
	ExchangeDepositConfirmed ExchangeDepositState = "confirmed"
	ExchangeDepositReorged   ExchangeDepositState = "reorged"
)

type ExchangeDeposit struct {
	ID            string               `json:"id"`
	EventID       string               `json:"event_id"`
	TxID          string               `json:"txid"`
	OutputIndex   uint32               `json:"output_index"`
	Address       string               `json:"address"`
	AccountRef    string               `json:"account_ref"`
	ValueDUF      int64                `json:"value_duf"`
	BlockHash     string               `json:"block_hash"`
	BlockHeight   uint64               `json:"block_height"`
	Confirmations uint64               `json:"confirmations"`
	State         ExchangeDepositState `json:"state"`
}

type exchangeDepositRecord struct {
	Deposit ExchangeDeposit
}

// ExchangeDepositTracker is an in-memory event planner for local development.
// It does not credit balances, sign transactions, or persist exchange ledgers.
type ExchangeDepositTracker struct {
	mu               sync.Mutex
	minConfirmations uint64
	records          map[string]exchangeDepositRecord
}

func NewExchangeDepositTracker(minConfirmations uint64) (*ExchangeDepositTracker, error) {
	if minConfirmations == 0 || minConfirmations > 100000 {
		return nil, errors.New("exchange deposit confirmation threshold is outside allowed bounds")
	}
	return &ExchangeDepositTracker{
		minConfirmations: minConfirmations,
		records:          make(map[string]exchangeDepositRecord),
	}, nil
}

// ExchangeDepositOutputs extracts non-coinbase outputs paid to configured
// exchange deposit addresses. Account references must be opaque internal IDs;
// customer PII must never be placed in chain data or these events.
func (i *ExchangeIndexer) ExchangeDepositOutputs(addressAccounts map[string]string, tipHeight uint64) ([]ExchangeDeposit, error) {
	if i == nil || len(addressAccounts) == 0 {
		return nil, errors.New("exchange deposit address mapping is required")
	}
	for address, accountRef := range addressAccounts {
		if !wallet.IsValidAddress(address) || strings.TrimSpace(accountRef) == "" || len(accountRef) > 128 {
			return nil, errors.New("invalid exchange deposit address mapping")
		}
	}

	i.mu.RLock()
	defer i.mu.RUnlock()
	if !i.verified || len(i.snapshot.BlockHashes) == 0 || tipHeight >= uint64(len(i.snapshot.BlockHashes)) {
		return nil, errors.New("exchange index is not synchronized to requested tip")
	}

	deposits := make([]ExchangeDeposit, 0)
	for txid, record := range i.snapshot.Transactions {
		if record.Transaction.Coinbase || record.BlockHeight > tipHeight {
			continue
		}
		for outputIndex, output := range record.Transaction.Outputs {
			accountRef, monitored := addressAccounts[output.Address]
			if !monitored {
				continue
			}
			if output.Value <= 0 {
				return nil, fmt.Errorf("indexed deposit output %s:%d has invalid value", txid, outputIndex)
			}
			if uint64(outputIndex) > uint64(^uint32(0)) {
				return nil, errors.New("deposit output index exceeds supported range")
			}
			deposits = append(deposits, ExchangeDeposit{
				ID:            fmt.Sprintf("%s:%d", txid, outputIndex),
				TxID:          txid,
				OutputIndex:   uint32(outputIndex),
				Address:       output.Address,
				AccountRef:    accountRef,
				ValueDUF:      output.Value,
				BlockHash:     record.BlockHash,
				BlockHeight:   record.BlockHeight,
				Confirmations: tipHeight - record.BlockHeight + 1,
			})
		}
	}
	sort.Slice(deposits, func(a, b int) bool { return deposits[a].ID < deposits[b].ID })
	return deposits, nil
}

func isHexDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func depositEventID(depositID, blockHash string, state ExchangeDepositState, previousEventID ...string) string {
	previous := ""
	if len(previousEventID) > 0 {
		previous = previousEventID[0]
	}
	sum := sha256.Sum256([]byte("DOCUFANK/EXCHANGE-DEPOSIT/V1\x00" + depositID + "\x00" + blockHash + "\x00" + string(state) + "\x00" + previous))
	return hex.EncodeToString(sum[:])
}

func (t *ExchangeDepositTracker) Restore(observations []ExchangeDeposit) error {
	if t == nil {
		return errors.New("exchange deposit tracker is nil")
	}
	restored := make(map[string]exchangeDepositRecord, len(observations))
	for _, observation := range observations {
		if len(observation.TxID) != 64 || !isHexDigest(observation.TxID) ||
			observation.ID != fmt.Sprintf("%s:%d", strings.ToLower(observation.TxID), observation.OutputIndex) ||
			!isHexDigest(observation.BlockHash) || !wallet.IsValidAddress(observation.Address) ||
			strings.TrimSpace(observation.AccountRef) == "" || len(observation.AccountRef) > 128 ||
			observation.ValueDUF <= 0 || observation.EventID == "" {
			return errors.New("invalid persisted exchange deposit observation")
		}
		if _, duplicate := restored[observation.ID]; duplicate {
			return errors.New("duplicate persisted exchange deposit observation")
		}
		restored[observation.ID] = exchangeDepositRecord{Deposit: observation}
	}
	t.mu.Lock()
	t.records = restored
	t.mu.Unlock()
	return nil
}

// Reconcile emits deterministic state-transition events for the current active
// chain. A previously confirmed deposit that disappears after a reorg emits a
// reorged event; the consumer must reverse any prior credit idempotently.
func (t *ExchangeDepositTracker) Reconcile(active []ExchangeDeposit) ([]ExchangeDeposit, error) {
	if t == nil {
		return nil, errors.New("exchange deposit tracker is nil")
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	current := make(map[string]ExchangeDeposit, len(active))
	for _, deposit := range active {
		if len(deposit.TxID) != 64 || deposit.ID != fmt.Sprintf("%s:%d", strings.ToLower(deposit.TxID), deposit.OutputIndex) ||
			!isHexDigest(deposit.TxID) || len(deposit.BlockHash) != 64 || !isHexDigest(deposit.BlockHash) || deposit.ValueDUF <= 0 ||
			!wallet.IsValidAddress(deposit.Address) || strings.TrimSpace(deposit.AccountRef) == "" || len(deposit.AccountRef) > 128 ||
			deposit.Confirmations == 0 {
			return nil, errors.New("invalid active exchange deposit observation")
		}
		if _, duplicate := current[deposit.ID]; duplicate {
			return nil, errors.New("duplicate active exchange deposit observation")
		}
		current[deposit.ID] = deposit
	}

	events := make([]ExchangeDeposit, 0)
	for id, previous := range t.records {
		if _, exists := current[id]; exists {
			continue
		}
		if previous.Deposit.State == ExchangeDepositReorged {
			continue
		}
		reorged := previous.Deposit
		reorged.State = ExchangeDepositReorged
		reorged.Confirmations = 0
		reorged.EventID = depositEventID(id, reorged.BlockHash, reorged.State, previous.Deposit.EventID)
		events = append(events, reorged)
		t.records[id] = exchangeDepositRecord{Deposit: reorged}
	}

	for id, observed := range current {
		previous, exists := t.records[id]
		if exists && previous.Deposit.BlockHash == observed.BlockHash &&
			(previous.Deposit.Address != observed.Address || previous.Deposit.AccountRef != observed.AccountRef ||
				previous.Deposit.ValueDUF != observed.ValueDUF) {
			return nil, errors.New("active deposit identity conflicts with persisted observation")
		}
		if exists && previous.Deposit.BlockHash != observed.BlockHash {
			if previous.Deposit.State != ExchangeDepositReorged {
				reorged := previous.Deposit
				reorged.State = ExchangeDepositReorged
				reorged.Confirmations = 0
				reorged.EventID = depositEventID(id, reorged.BlockHash, reorged.State, previous.Deposit.EventID)
				events = append(events, reorged)
			}
			exists = false
		}
		state := ExchangeDepositPending
		if observed.Confirmations >= t.minConfirmations ||
			(exists && previous.Deposit.State == ExchangeDepositConfirmed) {
			state = ExchangeDepositConfirmed
		}
		if exists && previous.Deposit.State == state {
			observed.State = state
			observed.EventID = previous.Deposit.EventID
			t.records[id] = exchangeDepositRecord{Deposit: observed}
			continue
		}
		observed.State = state
		observed.EventID = depositEventID(id, observed.BlockHash, state, previous.Deposit.EventID)
		events = append(events, observed)
		t.records[id] = exchangeDepositRecord{Deposit: observed}
	}

	sort.Slice(events, func(a, b int) bool {
		if events[a].ID != events[b].ID {
			return events[a].ID < events[b].ID
		}
		if events[a].State == ExchangeDepositReorged {
			return events[b].State != ExchangeDepositReorged
		}
		return false
	})
	return events, nil
}
