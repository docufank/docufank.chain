package bankingbridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
)

type sandboxSnapshotPayload struct {
	Version       uint32           `json:"version"`
	Rail          Rail             `json:"rail"`
	ParticipantID string           `json:"participant_id"`
	Sequence      uint64           `json:"sequence"`
	Payments      []sandboxPayment `json:"payments"`
}

type sandboxSnapshot struct {
	Payload  sandboxSnapshotPayload `json:"payload"`
	Checksum string                 `json:"checksum"`
}

// NewPersistentSandboxAdapter creates a local, checksummed sandbox journal.
// It supports process-restart recovery tests only; it is not a replicated HA
// store and must never be used as a production settlement ledger.
func NewPersistentSandboxAdapter(rail Rail, config Config, schnorr SchnorrVerifier, bls BLSVerifierAPI, path string) (*SandboxAdapter, error) {
	if path == "" {
		return nil, errors.New("persistent sandbox snapshot path is required")
	}
	adapter, err := NewSandboxAdapter(rail, config, schnorr, bls)
	if err != nil {
		return nil, err
	}
	adapter.storePath = filepath.Clean(path)

	info, err := os.Stat(adapter.storePath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat sandbox snapshot: %w", err)
		}
		adapter.mu.Lock()
		defer adapter.mu.Unlock()
		if err := adapter.persistLocked(); err != nil {
			return nil, err
		}
		return adapter, nil
	}
	if info.Size() > 64*1024*1024 {
		return nil, errors.New("sandbox snapshot exceeds the 64 MiB recovery limit")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("sandbox snapshot permissions must be owner-only (0600)")
	}
	data, err := os.ReadFile(adapter.storePath)
	if err != nil {
		return nil, fmt.Errorf("read sandbox snapshot: %w", err)
	}

	var snapshot sandboxSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("decode sandbox snapshot: %w", err)
	}
	if snapshot.Payload.Version != 1 || snapshot.Payload.Rail != rail ||
		snapshot.Payload.ParticipantID != config.ParticipantID {
		return nil, errors.New("sandbox snapshot version, rail, or participant mismatch")
	}
	payloadBytes, err := json.Marshal(snapshot.Payload)
	if err != nil {
		return nil, err
	}
	checksum := sha256.Sum256(payloadBytes)
	if snapshot.Checksum != hex.EncodeToString(checksum[:]) {
		return nil, errors.New("sandbox snapshot checksum mismatch")
	}
	if snapshot.Payload.Sequence < uint64(len(snapshot.Payload.Payments)) {
		return nil, errors.New("sandbox snapshot sequence is inconsistent")
	}

	for _, payment := range snapshot.Payload.Payments {
		if err := payment.Instruction.Validate(); err != nil {
			return nil, fmt.Errorf("invalid persisted sandbox instruction: %w", err)
		}
		if payment.Instruction.Rail != rail || payment.Instruction.ParticipantID != config.ParticipantID ||
			payment.Reference == "" {
			return nil, errors.New("persisted sandbox payment does not match adapter")
		}
		digest, err := payment.Instruction.Digest()
		if err != nil || payment.Digest != hex.EncodeToString(digest[:]) {
			return nil, errors.New("persisted sandbox payment digest mismatch")
		}
		switch payment.State {
		case StateAccepted, StateRejected, StateUnknown:
			if payment.ReceiptID != "" {
				return nil, errors.New("non-settled sandbox payment has a settlement receipt")
			}
		case StateSettled:
			if payment.ReceiptID == "" {
				return nil, errors.New("settled sandbox payment has no receipt ID")
			}
		default:
			return nil, errors.New("persisted sandbox payment has an invalid state")
		}
		if _, exists := adapter.byKey[payment.Instruction.IdempotencyKey]; exists {
			return nil, errors.New("duplicate idempotency key in sandbox snapshot")
		}
		if _, exists := adapter.byRef[payment.Reference]; exists {
			return nil, errors.New("duplicate payment reference in sandbox snapshot")
		}
		adapter.byKey[payment.Instruction.IdempotencyKey] = payment
		adapter.byRef[payment.Reference] = payment
	}
	adapter.sequence = snapshot.Payload.Sequence
	return adapter, nil
}

func (s *SandboxAdapter) persistLocked() error {
	if s.storePath == "" {
		return nil
	}
	dir := filepath.Dir(s.storePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create sandbox snapshot directory: %w", err)
	}
	payments := make([]sandboxPayment, 0, len(s.byRef))
	for _, payment := range s.byRef {
		payments = append(payments, payment)
	}
	sort.Slice(payments, func(i, j int) bool {
		return payments[i].Reference < payments[j].Reference
	})
	payload := sandboxSnapshotPayload{
		Version: 1, Rail: s.rail, ParticipantID: s.config.ParticipantID,
		Sequence: s.sequence, Payments: payments,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal sandbox snapshot: %w", err)
	}
	checksum := sha256.Sum256(payloadBytes)
	encoded, err := json.MarshalIndent(sandboxSnapshot{
		Payload: payload, Checksum: hex.EncodeToString(checksum[:]),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal sandbox snapshot envelope: %w", err)
	}

	temporary, err := os.CreateTemp(dir, ".docufank-banking-sandbox-*.tmp")
	if err != nil {
		return fmt.Errorf("create sandbox snapshot temp file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("secure sandbox snapshot temp file: %w", err)
	}
	if _, err := temporary.Write(encoded); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write sandbox snapshot: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("sync sandbox snapshot: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close sandbox snapshot: %w", err)
	}
	if err := os.Rename(temporaryPath, s.storePath); err != nil {
		return fmt.Errorf("replace sandbox snapshot: %w", err)
	}
	directory, err := os.Open(dir)
	if err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}
