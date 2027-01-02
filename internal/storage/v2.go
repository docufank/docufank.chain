package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/docufank/docufank.chain/internal/monetary"
	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const StorageV2Version uint32 = 2

var ErrV2FileExists = errors.New("V2 database already exists")

type UTXOEntryV2 struct {
	OutPoint utxo.OutPoint `json:"outpoint"`
	Output   utxo.TxOutput `json:"output"`
}

type DatabaseV2 struct {
	Version           uint32              `json:"version"`
	GenesisHash       string              `json:"genesis_hash"`
	Blocks            []utxoblock.BlockV2 `json:"blocks"`
	TotalIssued       int64               `json:"total_issued"`
	TotalMiningIssued int64               `json:"total_mining_issued"`
	UTXOs             []UTXOEntryV2       `json:"utxos"`
}

func NewDatabaseV2() (*DatabaseV2, error) {
	genesis, state, err := utxoblock.NewGenesisStateV2()
	if err != nil {
		return nil, fmt.Errorf("create V2 genesis state: %w", err)
	}

	db := &DatabaseV2{
		Version:           StorageV2Version,
		GenesisHash:       genesis.Hash,
		Blocks:            []utxoblock.BlockV2{*genesis},
		TotalIssued:       state.TotalIssued,
		TotalMiningIssued: state.TotalMiningIssued,
	}

	if err := db.captureUTXOs(state.UTXO); err != nil {
		return nil, err
	}

	if err := db.Validate(); err != nil {
		return nil, fmt.Errorf("validate new V2 database: %w", err)
	}

	return db, nil
}

func (db *DatabaseV2) captureUTXOs(set *utxo.UTXOSet) error {
	if db == nil {
		return errors.New("nil V2 database")
	}
	if set == nil {
		return errors.New("nil UTXO set")
	}

	snapshot := set.Snapshot()
	entries := make([]UTXOEntryV2, 0, len(snapshot))

	for outpoint, output := range snapshot {
		entries = append(entries, UTXOEntryV2{
			OutPoint: outpoint,
			Output:   output,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].OutPoint.TxID != entries[j].OutPoint.TxID {
			return entries[i].OutPoint.TxID < entries[j].OutPoint.TxID
		}
		return entries[i].OutPoint.Index < entries[j].OutPoint.Index
	})

	db.UTXOs = entries
	return nil
}

func (db *DatabaseV2) Validate() error {
	if db == nil {
		return errors.New("nil V2 database")
	}
	if db.Version != StorageV2Version {
		return fmt.Errorf("unsupported storage version: %d", db.Version)
	}
	if len(db.Blocks) == 0 {
		return errors.New("V2 database has no blocks")
	}

	genesis, err := utxoblock.GenesisBlockV2()
	if err != nil {
		return fmt.Errorf("load expected genesis: %w", err)
	}

	if db.GenesisHash != genesis.Hash {
		return errors.New("genesis hash mismatch: database belongs to another network")
	}

	if err := utxoblock.ValidateGenesisBlockV2(&db.Blocks[0]); err != nil {
		return fmt.Errorf("invalid V2 genesis block: %w", err)
	}

	if db.Blocks[0].Hash != db.GenesisHash {
		return errors.New("genesis block hash does not match database identity")
	}

	for i := 1; i < len(db.Blocks); i++ {
		current := &db.Blocks[i]
		previous := &db.Blocks[i-1]

		if current.Height != uint64(i) {
			return fmt.Errorf("invalid block height at index %d", i)
		}
		if current.PreviousHash != previous.Hash {
			return fmt.Errorf("invalid previous hash at block height %d", current.Height)
		}
		if err := current.ValidateProofOfWork(); err != nil {
			return fmt.Errorf("invalid block at height %d: %w", current.Height, err)
		}
	}

	if db.TotalMiningIssued < 0 {
		return errors.New("negative total mining issuance")
	}

	if db.TotalIssued != db.TotalMiningIssued+genesisAllocation() {
		return errors.New("total issued does not match genesis plus mining issuance")
	}

	if db.TotalMiningIssued > miningAllocation() {
		return errors.New("mining issuance exceeds allocation")
	}

	if db.TotalIssued > maximumSupply() {
		return errors.New("total issuance exceeds maximum supply")
	}

	seen := make(map[utxo.OutPoint]struct{}, len(db.UTXOs))

	for i, entry := range db.UTXOs {
		if err := entry.OutPoint.Validate(); err != nil {
			return fmt.Errorf("invalid UTXO outpoint at index %d: %w", i, err)
		}
		if err := entry.Output.Validate(); err != nil {
			return fmt.Errorf("invalid UTXO output at index %d: %w", i, err)
		}
		if _, exists := seen[entry.OutPoint]; exists {
			return fmt.Errorf("duplicate UTXO at index %d", i)
		}
		seen[entry.OutPoint] = struct{}{}
	}

	return nil
}

// Nilai moneter diambil dari paket monetary agar aturan supply tetap satu sumber.
func genesisAllocation() int64 {
	return monetary.GenesisAllocation
}

func miningAllocation() int64 {
	return monetary.MiningAllocation
}

func maximumSupply() int64 {
	return monetary.MaximumSupply
}

func (db *DatabaseV2) RestoreConsensusState() (*utxoblock.ConsensusState, error) {
	if err := db.Validate(); err != nil {
		return nil, err
	}

	set := utxo.NewUTXOSet()
	for _, entry := range db.UTXOs {
		if err := set.Add(entry.OutPoint, entry.Output); err != nil {
			return nil, fmt.Errorf("restore UTXO: %w", err)
		}
	}

	state, err := utxoblock.NewConsensusState(set, db.TotalMiningIssued)
	if err != nil {
		return nil, fmt.Errorf("restore consensus state: %w", err)
	}

	if state.TotalIssued != db.TotalIssued {
		return nil, errors.New("restored total issuance mismatch")
	}

	return state, nil
}

func SaveV2(path string, db *DatabaseV2) error {
	if path == "" {
		return errors.New("storage path is empty")
	}
	if err := db.Validate(); err != nil {
		return fmt.Errorf("refusing to save invalid V2 database: %w", err)
	}

	data, err := json.MarshalIndent(db, "", "  ")
	if err != nil {
		return fmt.Errorf("encode V2 database: %w", err)
	}

	return saveV2Atomic(path, data, defaultV2FileOps())
}

type v2TempFile interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type v2FileOps struct {
	mkdirAll   func(string, os.FileMode) error
	createTemp func(string, string) (v2TempFile, error)
	rename     func(string, string) error
	remove     func(string) error
	syncDir    func(string) error
}

func defaultV2FileOps() v2FileOps {
	return v2FileOps{
		mkdirAll: os.MkdirAll,
		createTemp: func(dir, pattern string) (v2TempFile, error) {
			return os.CreateTemp(dir, pattern)
		},
		rename:  os.Rename,
		remove:  os.Remove,
		syncDir: syncV2StorageDirectory,
	}
}

func saveV2Atomic(path string, data []byte, ops v2FileOps) error {
	dir := filepath.Dir(path)
	if err := ops.mkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create storage directory: %w", err)
	}
	temp, err := ops.createTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary V2 database: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = ops.remove(tempPath) }()
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set V2 database permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write V2 database: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync V2 database: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close V2 database: %w", err)
	}
	if err := ops.rename(tempPath, path); err != nil {
		return fmt.Errorf("replace V2 database: %w", err)
	}
	if err := ops.syncDir(dir); err != nil {
		return fmt.Errorf("sync V2 storage directory: %w", err)
	}
	return nil
}

// InitializeV2 hanya boleh membuat database baru.
// File yang sudah ada tidak pernah ditimpa oleh fungsi ini.
func InitializeV2(path string) (*DatabaseV2, error) {
	if path == "" {
		return nil, errors.New("storage path is empty")
	}

	if _, err := os.Stat(path); err == nil {
		return nil, ErrV2FileExists
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("check V2 database path: %w", err)
	}

	db, err := NewDatabaseV2()
	if err != nil {
		return nil, err
	}

	// O_CREATE|O_EXCL mencegah dua proses menginisialisasi file yang sama.
	data, err := json.MarshalIndent(db, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode initial V2 database: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		if os.IsExist(err) {
			return nil, ErrV2FileExists
		}
		return nil, fmt.Errorf("create V2 database: %w", err)
	}

	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return nil, fmt.Errorf("write initial V2 database: %w", err)
	}

	if err := file.Sync(); err != nil {
		file.Close()
		os.Remove(path)
		return nil, fmt.Errorf("sync initial V2 database: %w", err)
	}

	if err := file.Close(); err != nil {
		os.Remove(path)
		return nil, fmt.Errorf("close initial V2 database: %w", err)
	}
	if err := syncV2StorageDirectory(dir); err != nil {
		return nil, fmt.Errorf("sync initial V2 storage directory: %w", err)
	}

	return db, nil
}

func LoadV2(path string) (*DatabaseV2, error) {
	if path == "" {
		return nil, errors.New("storage path is empty")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read V2 database: %w", err)
	}

	var db DatabaseV2
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&db); err != nil {
		return nil, fmt.Errorf("decode V2 database: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("V2 database contains multiple JSON values")
		}
		return nil, fmt.Errorf("decode trailing V2 database data: %w", err)
	}

	if err := db.Validate(); err != nil {
		return nil, fmt.Errorf("invalid V2 database: %w", err)
	}

	return &db, nil
}
