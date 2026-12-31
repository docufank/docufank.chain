package institutional

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	maxAuditFileBytes   = 64 << 20
	maxAuditRecordBytes = 128 << 10
)

var (
	ErrAuditLogCorrupt        = errors.New("tamper-evident audit log is corrupt")
	ErrAuditLogPoisoned       = errors.New("audit log writer is poisoned after an I/O failure")
	ErrAuditEventInvalid      = errors.New("invalid audit event")
	ErrAuditLogCapacity       = errors.New("audit log reached its configured file size limit")
	ErrAuditCheckpointInvalid = errors.New("audit checkpoint is invalid or does not match the log")
)

type auditRecordPayload struct {
	Sequence     uint64     `json:"sequence"`
	PreviousHash string     `json:"previous_hash"`
	Event        AuditEvent `json:"event"`
}

type auditRecord struct {
	Sequence     uint64     `json:"sequence"`
	PreviousHash string     `json:"previous_hash"`
	Event        AuditEvent `json:"event"`
	Hash         string     `json:"hash_sha256"`
	Signature    []byte     `json:"signature"`
}

type AuditCheckpoint struct {
	Version   int       `json:"version"`
	Sequence  uint64    `json:"sequence"`
	TailHash  string    `json:"tail_hash_sha256"`
	CreatedAt time.Time `json:"created_at"`
	Signature []byte    `json:"signature"`
}

type auditCheckpointPayload struct {
	Version   int       `json:"version"`
	Sequence  uint64    `json:"sequence"`
	TailHash  string    `json:"tail_hash_sha256"`
	CreatedAt time.Time `json:"created_at"`
}

// AuditLog is a single-process append-only hash chain. The signing key must be
// supplied by an institution-controlled HSM or signing service at runtime.
type AuditSigner interface {
	PublicKey() ed25519.PublicKey
	SignAudit(context.Context, []byte) ([]byte, error)
}

type AuditLog struct {
	mu        sync.Mutex
	path      string
	signer    AuditSigner
	publicKey ed25519.PublicKey
	sequence  uint64
	tailHash  string
	poisoned  bool
}

func OpenAuditLog(path string, signer AuditSigner) (*AuditLog, error) {
	if path == "" || signer == nil {
		return nil, errors.New("audit path and signer are required")
	}
	publicKey := signer.PublicKey()
	if len(publicKey) != ed25519.PublicKeySize {
		return nil, errors.New("audit signer must expose an Ed25519 public key")
	}
	publicKey = append(ed25519.PublicKey(nil), publicKey...)
	log := &AuditLog{path: path, signer: signer, publicKey: publicKey}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return nil, err
	}
	sequence, tail, err := verifyAuditFile(path, publicKey)
	if err != nil {
		return nil, err
	}
	log.sequence, log.tailHash = sequence, tail
	return log, nil
}

func (l *AuditLog) Append(ctx context.Context, event AuditEvent) error {
	if l == nil || ctx == nil {
		return errors.New("audit log and context are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateAuditEvent(event); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.poisoned {
		return ErrAuditLogPoisoned
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	payload := auditRecordPayload{Sequence: l.sequence + 1, PreviousHash: l.tailHash, Event: event}
	hash, err := hashAuditPayload(payload)
	if err != nil {
		return err
	}
	record := auditRecord{
		Sequence:     payload.Sequence,
		PreviousHash: payload.PreviousHash,
		Event:        event,
		Hash:         hex.EncodeToString(hash[:]),
	}
	record.Signature, err = l.signer.SignAudit(ctx, hash[:])
	if err != nil {
		return err
	}
	if len(record.Signature) != ed25519.SignatureSize || !ed25519.Verify(l.publicKey, hash[:], record.Signature) {
		return errors.New("audit signer returned an invalid signature")
	}
	line, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(line) > maxAuditRecordBytes {
		return ErrAuditEventInvalid
	}
	line = append(line, '\n')
	info, err := os.Stat(l.path)
	if err != nil {
		l.poisoned = true
		return err
	}
	if info.Size()+int64(len(line)) > maxAuditFileBytes {
		return ErrAuditLogCapacity
	}
	file, err := os.OpenFile(l.path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		l.poisoned = true
		return err
	}
	written := 0
	for written < len(line) {
		n, writeErr := file.Write(line[written:])
		written += n
		if writeErr != nil {
			_ = file.Close()
			l.poisoned = true
			return writeErr
		}
		if n == 0 {
			_ = file.Close()
			l.poisoned = true
			return io.ErrShortWrite
		}
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		l.poisoned = true
		return err
	}
	if err := file.Close(); err != nil {
		l.poisoned = true
		return err
	}
	l.sequence, l.tailHash = payload.Sequence, record.Hash
	return nil
}

func (l *AuditLog) CreateCheckpoint(ctx context.Context) (AuditCheckpoint, error) {
	if l == nil || ctx == nil {
		return AuditCheckpoint{}, errors.New("audit log and context are required")
	}
	if err := ctx.Err(); err != nil {
		return AuditCheckpoint{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.poisoned {
		return AuditCheckpoint{}, ErrAuditLogPoisoned
	}
	if l.sequence == 0 || l.tailHash == "" {
		return AuditCheckpoint{}, ErrAuditCheckpointInvalid
	}
	payload := auditCheckpointPayload{
		Version:   1,
		Sequence:  l.sequence,
		TailHash:  l.tailHash,
		CreatedAt: time.Now().UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return AuditCheckpoint{}, err
	}
	message := append([]byte("DOCUFANK/INSTITUTIONAL/AUDIT-CHECKPOINT/V1\x00"), encoded...)
	signature, err := l.signer.SignAudit(ctx, message)
	if err != nil {
		return AuditCheckpoint{}, err
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(l.publicKey, message, signature) {
		return AuditCheckpoint{}, ErrAuditCheckpointInvalid
	}
	return AuditCheckpoint{
		Version:   payload.Version,
		Sequence:  payload.Sequence,
		TailHash:  payload.TailHash,
		CreatedAt: payload.CreatedAt,
		Signature: signature,
	}, nil
}

func VerifyAuditCheckpoint(checkpoint AuditCheckpoint, publicKey ed25519.PublicKey) error {
	if checkpoint.Version != 1 || checkpoint.Sequence == 0 ||
		len(checkpoint.TailHash) != 64 || len(checkpoint.Signature) != ed25519.SignatureSize ||
		checkpoint.CreatedAt.IsZero() || len(publicKey) != ed25519.PublicKeySize {
		return ErrAuditCheckpointInvalid
	}
	if _, err := hex.DecodeString(checkpoint.TailHash); err != nil {
		return ErrAuditCheckpointInvalid
	}
	payload := auditCheckpointPayload{
		Version:   checkpoint.Version,
		Sequence:  checkpoint.Sequence,
		TailHash:  checkpoint.TailHash,
		CreatedAt: checkpoint.CreatedAt,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ErrAuditCheckpointInvalid
	}
	message := append([]byte("DOCUFANK/INSTITUTIONAL/AUDIT-CHECKPOINT/V1\x00"), encoded...)
	if !ed25519.Verify(publicKey, message, checkpoint.Signature) {
		return ErrAuditCheckpointInvalid
	}
	return nil
}

func VerifyAuditLogWithCheckpoint(path string, publicKey ed25519.PublicKey, checkpoint AuditCheckpoint) (uint64, string, error) {
	if err := VerifyAuditCheckpoint(checkpoint, publicKey); err != nil {
		return 0, "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, "", err
	}
	if info.Size() < 0 || info.Size() > maxAuditFileBytes {
		return 0, "", ErrAuditLogCorrupt
	}
	data, err := io.ReadAll(io.LimitReader(file, maxAuditFileBytes+1))
	if err != nil {
		return 0, "", err
	}
	return verifyAuditBytesWithCheckpoint(data, publicKey, checkpoint.Sequence, checkpoint.TailHash)
}

func (l *AuditLog) PublicKey() ed25519.PublicKey {
	if l == nil {
		return nil
	}
	return append(ed25519.PublicKey(nil), l.publicKey...)
}

func (l *AuditLog) Position() (uint64, string) {
	if l == nil {
		return 0, ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sequence, l.tailHash
}

func VerifyAuditLog(path string, publicKey ed25519.PublicKey) (uint64, string, error) {
	if path == "" || len(publicKey) != ed25519.PublicKeySize {
		return 0, "", errors.New("audit path and trusted Ed25519 public key are required")
	}
	return verifyAuditFile(path, publicKey)
}

func verifyAuditFile(path string, publicKey ed25519.PublicKey) (uint64, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, "", err
	}
	if info.Size() < 0 || info.Size() > maxAuditFileBytes {
		return 0, "", ErrAuditLogCorrupt
	}
	data, err := io.ReadAll(io.LimitReader(file, maxAuditFileBytes+1))
	if err != nil {
		return 0, "", err
	}
	if int64(len(data)) > maxAuditFileBytes {
		return 0, "", ErrAuditLogCorrupt
	}
	return verifyAuditBytes(data, publicKey)
}

func verifyAuditBytes(data []byte, publicKey ed25519.PublicKey) (uint64, string, error) {
	return verifyAuditBytesWithCheckpoint(data, publicKey, 0, "")
}

func verifyAuditBytesWithCheckpoint(data []byte, publicKey ed25519.PublicKey, checkpointSequence uint64, checkpointHash string) (uint64, string, error) {
	if len(data) > maxAuditFileBytes {
		return 0, "", ErrAuditLogCorrupt
	}
	if len(data) == 0 {
		return 0, "", nil
	}
	if data[len(data)-1] != '\n' {
		return 0, "", ErrAuditLogCorrupt
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), maxAuditRecordBytes)
	var sequence uint64
	var previousHash string
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var record auditRecord
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&record); err != nil {
			return 0, "", ErrAuditLogCorrupt
		}
		if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
			return 0, "", ErrAuditLogCorrupt
		}
		if record.Sequence != sequence+1 || record.PreviousHash != previousHash ||
			len(record.Signature) != ed25519.SignatureSize || validateAuditEvent(record.Event) != nil {
			return 0, "", ErrAuditLogCorrupt
		}
		payload := auditRecordPayload{Sequence: record.Sequence, PreviousHash: record.PreviousHash, Event: record.Event}
		hash, err := hashAuditPayload(payload)
		if err != nil || record.Hash != hex.EncodeToString(hash[:]) ||
			!ed25519.Verify(publicKey, hash[:], record.Signature) {
			return 0, "", ErrAuditLogCorrupt
		}
		if checkpointSequence == record.Sequence && checkpointHash != record.Hash {
			return 0, "", ErrAuditCheckpointInvalid
		}
		sequence, previousHash = record.Sequence, record.Hash
	}
	if checkpointSequence > sequence {
		return 0, "", ErrAuditCheckpointInvalid
	}
	if err := scanner.Err(); err != nil {
		return 0, "", fmt.Errorf("%w: %v", ErrAuditLogCorrupt, err)
	}
	return sequence, previousHash, nil
}

func hashAuditPayload(payload auditRecordPayload) ([32]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(append([]byte("DOCUFANK/INSTITUTIONAL/AUDIT/V1\x00"), encoded...)), nil
}

func validateAuditEvent(event AuditEvent) error {
	if event.At.IsZero() || !validToken(event.ReasonCode, 64) {
		return ErrAuditEventInvalid
	}
	if (event.ParticipantID != "" && !validToken(event.ParticipantID, 64)) ||
		(event.ServiceID != "" && !validToken(event.ServiceID, 64)) ||
		(event.RequestID != "" && !validToken(event.RequestID, 128)) {
		return ErrAuditEventInvalid
	}
	if event.CertificateSHA256 != "" && !validFingerprint(event.CertificateSHA256) {
		return ErrAuditEventInvalid
	}
	if event.Rail != "" && event.Rail != RailBIFAST && event.Rail != RailBIRTGS && event.Rail != RailOther {
		return ErrAuditEventInvalid
	}
	if event.Action != "" && !validAction(event.Action) {
		return ErrAuditEventInvalid
	}
	return nil
}
