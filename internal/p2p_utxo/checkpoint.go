package p2p_utxo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const SyncCheckpointVersion uint32 = 1

// SyncCheckpoint is untrusted resumable download state. It is never an
// authoritative chain or consensus database; every block is replay-validated
// before completeSync may activate the candidate.
type SyncCheckpoint struct {
	Version      uint32              `json:"version"`
	NetworkID    string              `json:"network_id"`
	GenesisHash  string              `json:"genesis_hash"`
	RemoteHeight uint64              `json:"remote_height"`
	RemoteTip    string              `json:"remote_tip"`
	NextHeight   uint64              `json:"next_height"`
	Blocks       []utxoblock.BlockV2 `json:"blocks"`
}

func (c *SyncCheckpoint) Validate() error {
	if c == nil {
		return errors.New("nil sync checkpoint")
	}
	if c.Version != SyncCheckpointVersion {
		return fmt.Errorf("unsupported sync checkpoint version: %d", c.Version)
	}
	if c.NetworkID != NetworkID || c.GenesisHash != utxoblock.GenesisHashV2 {
		return errors.New("sync checkpoint belongs to another network or genesis")
	}
	if len(c.RemoteTip) != 64 || c.RemoteHeight > MaxSyncBlocks {
		return errors.New("sync checkpoint remote tip or height is invalid")
	}
	if len(c.Blocks) == 0 || len(c.Blocks) > MaxSyncBlocks || uint64(len(c.Blocks)) != c.NextHeight {
		return errors.New("sync checkpoint block count does not match next height")
	}
	if c.NextHeight == 0 || c.NextHeight-1 > c.RemoteHeight {
		return errors.New("sync checkpoint progress exceeds remote height")
	}
	if err := utxoblock.ValidateGenesisBlockV2(&c.Blocks[0]); err != nil {
		return fmt.Errorf("sync checkpoint genesis is invalid: %w", err)
	}
	if c.Blocks[0].Hash != c.GenesisHash {
		return errors.New("sync checkpoint genesis hash mismatch")
	}
	var totalBytes int64
	for i := range c.Blocks {
		encoded, err := json.Marshal(c.Blocks[i])
		if err != nil {
			return fmt.Errorf("encode checkpoint block %d: %w", i, err)
		}
		totalBytes += int64(len(encoded))
		if totalBytes > MaxSyncBytes {
			return errors.New("sync checkpoint exceeds maximum staged bytes")
		}
		if i == 0 {
			continue
		}
		block := &c.Blocks[i]
		previous := &c.Blocks[i-1]
		if block.Height != uint64(i) || block.PreviousHash != previous.Hash {
			return fmt.Errorf("sync checkpoint chain linkage invalid at height %d", i)
		}
		if err := block.ValidateProofOfWork(); err != nil {
			return fmt.Errorf("sync checkpoint proof of work invalid at height %d: %w", i, err)
		}
	}
	if c.NextHeight-1 == c.RemoteHeight && c.Blocks[len(c.Blocks)-1].Hash != c.RemoteTip {
		return errors.New("complete sync checkpoint tip does not match remote tip")
	}
	return nil
}

// SaveSyncCheckpoint writes a bounded, validated checkpoint using a same-
// directory temporary file, file fsync, atomic rename, and directory fsync
// where the platform supports syncing directories.
func SaveSyncCheckpoint(path string, checkpoint *SyncCheckpoint) error {
	if path == "" {
		return errors.New("sync checkpoint path is empty")
	}
	if err := checkpoint.Validate(); err != nil {
		return fmt.Errorf("refuse invalid sync checkpoint: %w", err)
	}
	data, err := json.Marshal(checkpoint)
	if err != nil {
		return fmt.Errorf("encode sync checkpoint: %w", err)
	}
	return saveSyncCheckpointAtomic(path, data, defaultCheckpointFileOps())
}

type checkpointTempFile interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type checkpointFileOps struct {
	mkdirAll   func(string, os.FileMode) error
	createTemp func(string, string) (checkpointTempFile, error)
	rename     func(string, string) error
	remove     func(string) error
	syncDir    func(string) error
}

func defaultCheckpointFileOps() checkpointFileOps {
	return checkpointFileOps{
		mkdirAll: os.MkdirAll,
		createTemp: func(dir, pattern string) (checkpointTempFile, error) {
			return os.CreateTemp(dir, pattern)
		},
		rename:  os.Rename,
		remove:  os.Remove,
		syncDir: syncCheckpointDirectory,
	}
}

func saveSyncCheckpointAtomic(path string, data []byte, ops checkpointFileOps) error {
	dir := filepath.Dir(path)
	if err := ops.mkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create sync checkpoint directory: %w", err)
	}
	temp, err := ops.createTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create sync checkpoint temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = ops.remove(tempPath) }()
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set sync checkpoint permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write sync checkpoint: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync sync checkpoint: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close sync checkpoint: %w", err)
	}
	if err := ops.rename(tempPath, path); err != nil {
		return fmt.Errorf("atomically replace sync checkpoint: %w", err)
	}
	if err := ops.syncDir(dir); err != nil {
		return fmt.Errorf("sync checkpoint directory: %w", err)
	}
	return nil
}

// LoadSyncCheckpoint strictly decodes and validates persisted staging data.
// Callers must still perform full consensus replay before activating a chain.
func LoadSyncCheckpoint(path string) (*SyncCheckpoint, error) {
	if path == "" {
		return nil, errors.New("sync checkpoint path is empty")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open sync checkpoint: %w", err)
	}
	defer file.Close()
	// Bound the actual read rather than relying on a preceding Stat, which
	// could become stale if another process replaces or grows the file.
	data, err := io.ReadAll(io.LimitReader(file, MaxSyncBytes+(1<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("read sync checkpoint: %w", err)
	}
	if len(data) == 0 || int64(len(data)) > MaxSyncBytes+(1<<20) {
		return nil, errors.New("sync checkpoint file size is invalid")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var checkpoint SyncCheckpoint
	if err := decoder.Decode(&checkpoint); err != nil {
		return nil, fmt.Errorf("decode sync checkpoint: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("sync checkpoint contains multiple JSON values")
		}
		return nil, fmt.Errorf("decode trailing sync checkpoint data: %w", err)
	}
	if err := checkpoint.Validate(); err != nil {
		return nil, fmt.Errorf("invalid sync checkpoint: %w", err)
	}
	return &checkpoint, nil
}

// DeleteSyncCheckpoint removes obsolete staging state after a successful sync.
func DeleteSyncCheckpoint(path string) error {
	if path == "" {
		return errors.New("sync checkpoint path is empty")
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete sync checkpoint: %w", err)
	}
	return nil
}
