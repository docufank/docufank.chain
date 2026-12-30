package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/docufank/docufank.chain/internal/utxo"
	"github.com/docufank/docufank.chain/internal/utxoblock"
)

const (
	OfflineSnapshotV2FormatVersion uint32 = 1
	OfflineSnapshotV2NetworkID            = "docufank-utxo-v2-mainnet"
	MaxOfflineSnapshotV2Bytes             = 256 << 20 // 256 MiB hard parser limit
)

// SnapshotAnchorV2 is a trust anchor obtained independently of the snapshot.
// Do not load this anchor from the same removable medium or file as the snapshot.
type SnapshotAnchorV2 struct {
	NetworkID string
	Height    uint64
	BlockHash string
}

// OfflineSnapshotV2 transports the complete Genesis-first V2 history and its
// cached state. Cached UTXOs and issuance are treated as claims and rebuilt.
type OfflineSnapshotV2 struct {
	FormatVersion uint32      `json:"format_version"`
	NetworkID     string      `json:"network_id"`
	ExportedAt    time.Time   `json:"exported_at"`
	ChainHeight   uint64      `json:"chain_height"`
	ChainTip      string      `json:"chain_tip"`
	Database      *DatabaseV2 `json:"database"`
}

// EncodeOfflineSnapshotV2 creates a portable snapshot envelope.
// It does not make the snapshot trusted; verification requires an independent anchor.
func EncodeOfflineSnapshotV2(db *DatabaseV2, exportedAt time.Time) ([]byte, error) {
	if db == nil || len(db.Blocks) == 0 {
		return nil, errors.New("V2 database has no blocks")
	}
	if exportedAt.IsZero() {
		return nil, errors.New("snapshot export time is required")
	}
	snapshot := OfflineSnapshotV2{
		FormatVersion: OfflineSnapshotV2FormatVersion,
		NetworkID:     OfflineSnapshotV2NetworkID,
		ExportedAt:    exportedAt.UTC(),
		ChainHeight:   db.Blocks[len(db.Blocks)-1].Height,
		ChainTip:      db.Blocks[len(db.Blocks)-1].Hash,
		Database:      db,
	}
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode offline V2 snapshot: %w", err)
	}
	if len(encoded) == 0 || len(encoded) > MaxOfflineSnapshotV2Bytes {
		return nil, errors.New("offline V2 snapshot exceeds size limit")
	}
	return encoded, nil
}

// VerifyOfflineSnapshotV2 validates a portable snapshot entirely offline.
// It requires a separately provisioned exact-height/hash anchor, replays every
// block from the hard-coded V2 Genesis under the supplied consensus rule, and
// compares all cached state against the replay-derived result.
//
// V2 currently uses fixed difficulty 2 for non-genesis blocks. This is weak
// proof-of-work, so Genesis-only validation is NOT sufficient to identify the
// canonical chain. The independent anchor is mandatory and must be trusted.
func VerifyOfflineSnapshotV2(
	data []byte,
	anchor SnapshotAnchorV2,
	difficultyRule DifficultyRuleV2,
	now time.Time,
) (*DatabaseV2, error) {
	if len(data) == 0 || len(data) > MaxOfflineSnapshotV2Bytes {
		return nil, errors.New("offline V2 snapshot size is invalid")
	}
	if anchor.NetworkID != OfflineSnapshotV2NetworkID {
		return nil, errors.New("trusted snapshot anchor network mismatch")
	}
	if !isSnapshotHash(anchor.BlockHash) {
		return nil, errors.New("trusted snapshot anchor block hash is invalid")
	}
	if difficultyRule == nil {
		return nil, errors.New("V2 consensus difficulty rule is required")
	}
	if err := rejectDuplicateSnapshotJSONKeys(data); err != nil {
		return nil, fmt.Errorf("invalid offline V2 snapshot JSON: %w", err)
	}

	var snapshot OfflineSnapshotV2
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return nil, fmt.Errorf("decode offline V2 snapshot: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("multiple JSON values are not allowed")
		}
		return nil, fmt.Errorf("trailing snapshot data: %w", err)
	}

	if snapshot.FormatVersion != OfflineSnapshotV2FormatVersion {
		return nil, errors.New("unsupported offline V2 snapshot format")
	}
	if snapshot.NetworkID != OfflineSnapshotV2NetworkID {
		return nil, errors.New("offline V2 snapshot network mismatch")
	}
	if snapshot.ExportedAt.IsZero() || snapshot.ExportedAt.After(now.Add(5*time.Minute)) {
		return nil, errors.New("offline V2 snapshot export time is invalid")
	}
	if snapshot.Database == nil || len(snapshot.Database.Blocks) == 0 {
		return nil, errors.New("offline V2 snapshot contains no block history")
	}
	blocks := snapshot.Database.Blocks
	tip := blocks[len(blocks)-1]
	if snapshot.ChainHeight != tip.Height || snapshot.ChainTip != tip.Hash {
		return nil, errors.New("offline V2 snapshot tip metadata mismatch")
	}
	if tip.Height != anchor.Height || tip.Hash != anchor.BlockHash {
		return nil, errors.New("offline V2 snapshot does not match independently trusted anchor")
	}

	// Reconstruct all consensus state from Genesis. Never restore cached UTXOs
	// from the snapshot before this replay succeeds.
	rebuilt, err := BuildDatabaseV2FromBlocks(blocks, difficultyRule)
	if err != nil {
		return nil, fmt.Errorf("offline V2 full-chain verification failed: %w", err)
	}
	if snapshot.Database.Version != rebuilt.Version ||
		snapshot.Database.GenesisHash != rebuilt.GenesisHash ||
		snapshot.Database.TotalIssued != rebuilt.TotalIssued ||
		snapshot.Database.TotalMiningIssued != rebuilt.TotalMiningIssued {
		return nil, errors.New("offline V2 cached consensus metadata differs from replay")
	}
	if err := compareUTXOSnapshots(
		utxoEntriesToMap(rebuilt.UTXOs),
		snapshot.Database.UTXOs,
	); err != nil {
		return nil, fmt.Errorf("offline V2 cached UTXO state differs from replay: %w", err)
	}
	return rebuilt, nil
}

func utxoEntriesToMap(entries []UTXOEntryV2) map[utxo.OutPoint]utxo.TxOutput {
	result := make(map[utxo.OutPoint]utxo.TxOutput, len(entries))
	for _, entry := range entries {
		result[entry.OutPoint] = entry.Output
	}
	return result
}

func isSnapshotHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// Reject duplicate object members before decoding; encoding/json otherwise
// accepts duplicates and silently applies the last value.
func rejectDuplicateSnapshotJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := consumeSnapshotJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values are not allowed")
		}
		return err
	}
	return nil
}

func consumeSnapshotJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("JSON object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate JSON object member %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeSnapshotJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return errors.New("malformed JSON object")
		}
	case '[':
		for decoder.More() {
			if err := consumeSnapshotJSONValue(decoder); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return errors.New("malformed JSON array")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

 
// SaveOfflineSnapshotV2 writes a snapshot as a new private-permission file.
// Existing files and symlink destinations are never overwritten.
func SaveOfflineSnapshotV2(path string, db *DatabaseV2, exportedAt time.Time) error {
	if path == "" {
		return errors.New("offline snapshot path is empty")
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("offline snapshot destination already exists")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect offline snapshot destination: %w", err)
	}
	data, err := EncodeOfflineSnapshotV2(db, exportedAt)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create offline snapshot directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".offline-snapshot-v2-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary offline snapshot: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		temp.Close()
		return fmt.Errorf("protect temporary offline snapshot: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write offline snapshot: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync offline snapshot: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close offline snapshot: %w", err)
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("offline snapshot destination appeared during export")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("recheck offline snapshot destination: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("publish offline snapshot: %w", err)
	}
	return nil
}

// LoadAndVerifyOfflineSnapshotV2 rejects symlinks and non-regular files before
// reading a bounded snapshot and performing full offline verification.
func LoadAndVerifyOfflineSnapshotV2(
	path string,
	anchor SnapshotAnchorV2,
	difficultyRule DifficultyRuleV2,
	now time.Time,
) (*DatabaseV2, error) {
	if path == "" {
		return nil, errors.New("offline snapshot path is empty")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect offline snapshot: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("offline snapshot must be a regular non-symlink file")
	}
	if info.Size() <= 0 || info.Size() > MaxOfflineSnapshotV2Bytes {
		return nil, errors.New("offline snapshot file size is invalid")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read offline snapshot: %w", err)
	}
	return VerifyOfflineSnapshotV2(data, anchor, difficultyRule, now)
}
