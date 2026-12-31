package p2p_utxo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/docufank/docufank.chain/internal/wallet"
)

const exchangeLedgerVersion uint32 = 1

type ExchangeLedgerEntry struct {
	EventID    string `json:"event_id"`
	DepositID  string `json:"deposit_id"`
	AccountRef string `json:"account_ref"`
	AmountDUF  int64  `json:"amount_duf"`
	Kind       string `json:"kind"`
	BlockHash  string `json:"block_hash"`
}

type ExchangeLedgerDepositRecord struct {
	AccountRef  string               `json:"account_ref"`
	Address     string               `json:"address"`
	BlockHeight uint64               `json:"block_height"`
	EventID     string               `json:"event_id"`
	ValueDUF   int64                `json:"value_duf"`
	BlockHash  string               `json:"block_hash"`
	State      ExchangeDepositState `json:"state"`
}

type ExchangeDepositLedgerSnapshot struct {
	Version       uint32                                 `json:"version"`
	Revision      uint64                                 `json:"revision"`
	Checksum      string                                 `json:"checksum"`
	Balances      map[string]int64                       `json:"balances_duf"`
	Deposits      map[string]ExchangeLedgerDepositRecord `json:"deposits"`
	AppliedEvents map[string]struct{}                    `json:"applied_events"`
	Entries       []ExchangeLedgerEntry                  `json:"entries"`
}

// ExchangeDepositLedgerStore persists a complete ledger snapshot. Implementations
// must serialize writers. The file implementation below is single-process only.
type ExchangeDepositLedgerStore interface {
	Load() (ExchangeDepositLedgerSnapshot, error)
	Save(ExchangeDepositLedgerSnapshot) error
}

type FileExchangeDepositLedgerStore struct {
	mu   sync.Mutex
	path string
}

func NewFileExchangeDepositLedgerStore(path string) (*FileExchangeDepositLedgerStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("exchange ledger path is empty")
	}
	return &FileExchangeDepositLedgerStore{path: path}, nil
}

func newExchangeLedgerSnapshot() ExchangeDepositLedgerSnapshot {
	return ExchangeDepositLedgerSnapshot{
		Version:       exchangeLedgerVersion,
		Balances:      make(map[string]int64),
		Deposits:      make(map[string]ExchangeLedgerDepositRecord),
		AppliedEvents: make(map[string]struct{}),
		Entries:       make([]ExchangeLedgerEntry, 0),
	}
}

func exchangeLedgerChecksum(snapshot ExchangeDepositLedgerSnapshot) string {
	snapshot.Checksum = ""
	data, err := json.Marshal(snapshot)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *FileExchangeDepositLedgerStore) Load() (ExchangeDepositLedgerSnapshot, error) {
	if s == nil {
		return ExchangeDepositLedgerSnapshot{}, errors.New("exchange ledger store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return newExchangeLedgerSnapshot(), nil
	}
	if err != nil {
		return ExchangeDepositLedgerSnapshot{}, fmt.Errorf("read exchange ledger: %w", err)
	}
	var snapshot ExchangeDepositLedgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ExchangeDepositLedgerSnapshot{}, fmt.Errorf("decode exchange ledger: %w", err)
	}
	if snapshot.Version != exchangeLedgerVersion || snapshot.Checksum == "" ||
		snapshot.Checksum != exchangeLedgerChecksum(snapshot) ||
		snapshot.Balances == nil || snapshot.Deposits == nil || snapshot.AppliedEvents == nil {
		return ExchangeDepositLedgerSnapshot{}, errors.New("exchange ledger version, checksum, or required data is invalid")
	}
	return snapshot, nil
}

func (s *FileExchangeDepositLedgerStore) Save(snapshot ExchangeDepositLedgerSnapshot) error {
	if s == nil {
		return errors.New("exchange ledger store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot.Version = exchangeLedgerVersion
	snapshot.Checksum = exchangeLedgerChecksum(snapshot)
	if snapshot.Checksum == "" {
		return errors.New("calculate exchange ledger checksum")
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode exchange ledger: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create exchange ledger directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create exchange ledger temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		return fmt.Errorf("replace exchange ledger: %w", err)
	}
	if directory, err := os.Open(dir); err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

type ExchangeDepositLedger struct {
	mu    sync.Mutex
	store ExchangeDepositLedgerStore
	state ExchangeDepositLedgerSnapshot
}

func NewExchangeDepositLedger(store ExchangeDepositLedgerStore) (*ExchangeDepositLedger, error) {
	if store == nil {
		return nil, errors.New("exchange ledger store is required")
	}
	state, err := store.Load()
	if err != nil {
		return nil, err
	}
	if state.Version != exchangeLedgerVersion || state.Balances == nil ||
		state.Deposits == nil || state.AppliedEvents == nil {
		return nil, errors.New("exchange ledger snapshot is invalid")
	}
	return &ExchangeDepositLedger{store: store, state: state}, nil
}

// Apply records an observation and posts a credit only after the tracker emits
// confirmed. A reorg reverses a prior credit exactly once. Negative balances
// are permitted for reorg debt and must be frozen from withdrawals by consumers.
func (l *ExchangeDepositLedger) Apply(event ExchangeDeposit) (bool, error) {
	if l == nil {
		return false, errors.New("exchange deposit ledger is nil")
	}
	if !isHexDigest(event.EventID) || !isHexDigest(event.TxID) ||
		!isHexDigest(event.BlockHash) ||
		event.ID != fmt.Sprintf("%s:%d", strings.ToLower(event.TxID), event.OutputIndex) ||
		strings.TrimSpace(event.AccountRef) == "" || len(event.AccountRef) > 128 || !wallet.IsValidAddress(event.Address) {
		return false, errors.New("invalid exchange deposit ledger event")
	}
	if event.ValueDUF <= 0 {
		return false, errors.New("exchange deposit value must be positive")
	}
	if event.State != ExchangeDepositPending && event.State != ExchangeDepositConfirmed && event.State != ExchangeDepositReorged {
		return false, errors.New("unsupported exchange deposit state")
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.state.AppliedEvents[event.EventID]; exists {
		return false, nil
	}

	next := l.state
	next.Balances = cloneInt64Map(l.state.Balances)
	next.Deposits = cloneLedgerDeposits(l.state.Deposits)
	next.AppliedEvents = cloneEventSet(l.state.AppliedEvents)
	next.Entries = append([]ExchangeLedgerEntry(nil), l.state.Entries...)
	previous, exists := next.Deposits[event.ID]

	switch event.State {
	case ExchangeDepositPending:
		if exists && previous.State != ExchangeDepositReorged && previous.BlockHash != event.BlockHash {
			return false, errors.New("deposit must be reorged before a different block can be observed")
		}
		if exists && previous.State != ExchangeDepositReorged &&
			(previous.AccountRef != event.AccountRef || previous.ValueDUF != event.ValueDUF) {
			return false, errors.New("deposit account or amount changed")
		}
		if exists && previous.BlockHash == event.BlockHash && previous.State == ExchangeDepositConfirmed {
			return false, errors.New("confirmed deposit cannot transition backwards to pending")
		}
		next.Deposits[event.ID] = ExchangeLedgerDepositRecord{
			AccountRef: event.AccountRef, Address: event.Address, BlockHeight: event.BlockHeight,
			EventID: event.EventID, ValueDUF: event.ValueDUF,
			BlockHash: event.BlockHash, State: ExchangeDepositPending,
		}
	case ExchangeDepositConfirmed:
		if exists && previous.State == ExchangeDepositConfirmed {
			if previous.BlockHash != event.BlockHash || previous.AccountRef != event.AccountRef || previous.ValueDUF != event.ValueDUF {
				return false, errors.New("confirmed deposit identity conflicts with existing ledger record")
			}
			next.AppliedEvents[event.EventID] = struct{}{}
			next.Revision++
			if err := l.store.Save(next); err != nil {
				return false, err
			}
			l.state = next
			return false, nil
		}
		if exists && previous.BlockHash != event.BlockHash && previous.State != ExchangeDepositReorged {
			return false, errors.New("deposit block changed without a reorg transition")
		}
		if exists && previous.State != ExchangeDepositReorged &&
			(previous.AccountRef != event.AccountRef || previous.ValueDUF != event.ValueDUF) {
			return false, errors.New("deposit account or amount changed")
		}
		balance := next.Balances[event.AccountRef]
		if event.ValueDUF > 0 && balance > math.MaxInt64-event.ValueDUF {
			return false, errors.New("exchange ledger balance overflow")
		}
		next.Balances[event.AccountRef] = balance + event.ValueDUF
		next.Entries = append(next.Entries, ExchangeLedgerEntry{
			EventID: event.EventID, DepositID: event.ID, AccountRef: event.AccountRef,
			AmountDUF: event.ValueDUF, Kind: "deposit_credit", BlockHash: event.BlockHash,
		})
		next.Deposits[event.ID] = ExchangeLedgerDepositRecord{
			AccountRef: event.AccountRef, Address: event.Address, BlockHeight: event.BlockHeight,
			EventID: event.EventID, ValueDUF: event.ValueDUF,
			BlockHash: event.BlockHash, State: ExchangeDepositConfirmed,
		}
	case ExchangeDepositReorged:
		if !exists {
			next.Deposits[event.ID] = ExchangeLedgerDepositRecord{
				AccountRef: event.AccountRef, Address: event.Address, BlockHeight: event.BlockHeight,
				EventID: event.EventID, ValueDUF: event.ValueDUF,
				BlockHash: event.BlockHash, State: ExchangeDepositReorged,
			}
			break
		}
		if previous.BlockHash != event.BlockHash {
			return false, errors.New("stale reorg event does not match the active ledger deposit block")
		}
		if previous.State == ExchangeDepositConfirmed {
			balance := next.Balances[previous.AccountRef]
			if balance < math.MinInt64+previous.ValueDUF {
				return false, errors.New("exchange ledger reversal overflow")
			}
			next.Balances[previous.AccountRef] = balance - previous.ValueDUF
			next.Entries = append(next.Entries, ExchangeLedgerEntry{
				EventID: event.EventID, DepositID: event.ID, AccountRef: previous.AccountRef,
				AmountDUF: -previous.ValueDUF, Kind: "deposit_reversal", BlockHash: event.BlockHash,
			})
		}
		next.Deposits[event.ID] = ExchangeLedgerDepositRecord{
			AccountRef: previous.AccountRef, Address: previous.Address, BlockHeight: previous.BlockHeight,
			EventID: event.EventID, ValueDUF: previous.ValueDUF,
			BlockHash: previous.BlockHash, State: ExchangeDepositReorged,
		}
	}

	next.AppliedEvents[event.EventID] = struct{}{}
	next.Revision++
	if err := l.store.Save(next); err != nil {
		return false, err
	}
	l.state = next
	return true, nil
}


func (l *ExchangeDepositLedger) ObservedDeposits() []ExchangeDeposit {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	observations := make([]ExchangeDeposit, 0, len(l.state.Deposits))
	for id, record := range l.state.Deposits {
		separator := strings.LastIndexByte(id, ':')
		if separator <= 0 {
			continue
		}
		index, err := strconv.ParseUint(id[separator+1:], 10, 32)
		if err != nil {
			continue
		}
		confirmations := uint64(1)
		if record.State == ExchangeDepositConfirmed {
			confirmations = 100000
		}
		if record.State == ExchangeDepositReorged {
			confirmations = 0
		}
		observations = append(observations, ExchangeDeposit{
			ID: id, EventID: record.EventID, TxID: id[:separator], OutputIndex: uint32(index),
			Address: record.Address, AccountRef: record.AccountRef, ValueDUF: record.ValueDUF,
			BlockHash: record.BlockHash, BlockHeight: record.BlockHeight,
			Confirmations: confirmations, State: record.State,
		})
	}
	return observations
}

func (l *ExchangeDepositLedger) BalanceDUF(accountRef string) int64 {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state.Balances[accountRef]
}

func (l *ExchangeDepositLedger) Entries() []ExchangeLedgerEntry {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]ExchangeLedgerEntry(nil), l.state.Entries...)
}

func cloneInt64Map(source map[string]int64) map[string]int64 {
	result := make(map[string]int64, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func cloneLedgerDeposits(source map[string]ExchangeLedgerDepositRecord) map[string]ExchangeLedgerDepositRecord {
	result := make(map[string]ExchangeLedgerDepositRecord, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func cloneEventSet(source map[string]struct{}) map[string]struct{} {
	result := make(map[string]struct{}, len(source))
	for key := range source {
		result[key] = struct{}{}
	}
	return result
}
