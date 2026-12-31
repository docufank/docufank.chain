package institutional

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var (
	ErrIdempotencyConflict = errors.New("idempotency key is already bound to another payment digest")
	ErrIdempotencyNotFound = errors.New("idempotency record not found")
	ErrIdempotencyInvalid  = errors.New("invalid idempotency record")
)

type IdempotencyRecord struct {
	ParticipantID  string    `json:"participant_id"`
	IdempotencyKey string    `json:"idempotency_key"`
	DigestHex      string    `json:"digest_sha256"`
	Rail           Rail      `json:"rail"`
	Reference      string    `json:"reference,omitempty"`
	Status         Status    `json:"status"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type idempotencySnapshot struct {
	Version  int                 `json:"version"`
	Records  []IdempotencyRecord `json:"records"`
	Checksum string              `json:"checksum_sha256"`
}

// DurableIdempotencyStore is a single-process, file-backed safety primitive.
// Deployments with multiple writers must use a transactional shared database
// with a unique constraint on (participant_id, idempotency_key).
type DurableIdempotencyStore struct {
	mu      sync.Mutex
	path    string
	records map[string]IdempotencyRecord
}

func OpenDurableIdempotencyStore(path string) (*DurableIdempotencyStore, error) {
	if path == "" {
		return nil, errors.New("idempotency store path is required")
	}
	s := &DurableIdempotencyStore{path: path, records: make(map[string]IdempotencyRecord)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > 32<<20 {
		return nil, errors.New("idempotency snapshot size is invalid")
	}
	var snapshot idempotencySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("decode idempotency snapshot: %w", err)
	}
	if snapshot.Version != 1 {
		return nil, errors.New("unsupported idempotency snapshot version")
	}
	checksum, err := snapshotChecksum(snapshot.Records)
	if err != nil || checksum != snapshot.Checksum {
		return nil, errors.New("idempotency snapshot checksum mismatch")
	}
	for _, record := range snapshot.Records {
		if err := validateIdempotencyRecord(record); err != nil {
			return nil, err
		}
		key := idempotencyMapKey(record.ParticipantID, record.IdempotencyKey)
		if _, exists := s.records[key]; exists {
			return nil, errors.New("duplicate idempotency record in snapshot")
		}
		s.records[key] = record
	}
	return s, nil
}

// Reserve atomically binds the participant/key pair to one canonical digest.
// Repeating the same request is safe and returns the existing record.
func (s *DurableIdempotencyStore) Reserve(record IdempotencyRecord) (IdempotencyRecord, bool, error) {
	if s == nil {
		return IdempotencyRecord{}, false, errors.New("idempotency store is nil")
	}
	if err := validateIdempotencyRecord(record); err != nil {
		return IdempotencyRecord{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := idempotencyMapKey(record.ParticipantID, record.IdempotencyKey)
	if existing, ok := s.records[key]; ok {
		if existing.DigestHex != record.DigestHex || existing.Rail != record.Rail {
			return IdempotencyRecord{}, false, ErrIdempotencyConflict
		}
		return existing, false, nil
	}
	record.UpdatedAt = time.Now().UTC()
	s.records[key] = record
	if err := s.persistLocked(); err != nil {
		delete(s.records, key)
		return IdempotencyRecord{}, false, err
	}
	return record, true, nil
}

// UpdateOutcome records the authoritative gateway outcome for a reserved key.
func (s *DurableIdempotencyStore) UpdateOutcome(participantID, idempotencyKey, digestHex, reference string, status Status) (IdempotencyRecord, error) {
	if s == nil {
		return IdempotencyRecord{}, errors.New("idempotency store is nil")
	}
	if !validToken(participantID, 64) || !validToken(idempotencyKey, 35) ||
		len(digestHex) != 64 || !validPaymentStatus(status) {
		return IdempotencyRecord{}, ErrIdempotencyInvalid
	}
	if _, err := hex.DecodeString(digestHex); err != nil {
		return IdempotencyRecord{}, ErrIdempotencyInvalid
	}
	if status != StatusUnknown && reference == "" {
		return IdempotencyRecord{}, ErrIdempotencyInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := idempotencyMapKey(participantID, idempotencyKey)
	record, ok := s.records[key]
	if !ok {
		return IdempotencyRecord{}, ErrIdempotencyNotFound
	}
	if record.DigestHex != digestHex {
		return IdempotencyRecord{}, ErrIdempotencyConflict
	}
	// A terminal outcome cannot be silently rewritten by a later response.
	if record.Status == StatusSettled && (status != StatusSettled || record.Reference != reference) ||
		record.Status == StatusRejected && (status != StatusRejected || record.Reference != reference) {
		return IdempotencyRecord{}, errors.New("terminal payment outcome cannot be overwritten")
	}
	previous := record
	record.Reference, record.Status, record.UpdatedAt = reference, status, time.Now().UTC()
	s.records[key] = record
	if err := s.persistLocked(); err != nil {
		s.records[key] = previous
		return IdempotencyRecord{}, err
	}
	return record, nil
}

func (s *DurableIdempotencyStore) Get(participantID, idempotencyKey string) (IdempotencyRecord, error) {
	if s == nil {
		return IdempotencyRecord{}, errors.New("idempotency store is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[idempotencyMapKey(participantID, idempotencyKey)]
	if !ok {
		return IdempotencyRecord{}, ErrIdempotencyNotFound
	}
	return record, nil
}

func (s *DurableIdempotencyStore) persistLocked() error {
	records := make([]IdempotencyRecord, 0, len(s.records))
	for _, record := range s.records {
		records = append(records, record)
	}
	// Stable ordering makes the checksum deterministic.
	sortIdempotencyRecords(records)
	checksum, err := snapshotChecksum(records)
	if err != nil {
		return err
	}
	data, err := json.Marshal(idempotencySnapshot{Version: 1, Records: records, Checksum: checksum})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".idempotency-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return err
	}
	return nil
}

func validateIdempotencyRecord(record IdempotencyRecord) error {
	if !validToken(record.ParticipantID, 64) || !validToken(record.IdempotencyKey, 35) ||
		(record.Rail != RailBIFAST && record.Rail != RailBIRTGS && record.Rail != RailOther) ||
		len(record.DigestHex) != 64 {
		return ErrIdempotencyInvalid
	}
	if _, err := hex.DecodeString(record.DigestHex); err != nil {
		return ErrIdempotencyInvalid
	}
	if record.Status != "" && !validPaymentStatus(record.Status) {
		return ErrIdempotencyInvalid
	}
	if record.Status == StatusAccepted || record.Status == StatusSettled || record.Status == StatusRejected {
		if record.Reference == "" {
			return ErrIdempotencyInvalid
		}
	}
	return nil
}

func idempotencyMapKey(participantID, idempotencyKey string) string {
	return participantID + "\x00" + idempotencyKey
}

func snapshotChecksum(records []IdempotencyRecord) (string, error) {
	data, err := json.Marshal(records)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func sortIdempotencyRecords(records []IdempotencyRecord) {
	for i := 1; i < len(records); i++ {
		for j := i; j > 0; j-- {
			left, right := records[j-1], records[j]
			if left.ParticipantID < right.ParticipantID ||
				left.ParticipantID == right.ParticipantID && left.IdempotencyKey <= right.IdempotencyKey {
				break
			}
			records[j-1], records[j] = records[j], records[j-1]
		}
	}
}
