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
)

const (
	maxAuditFileBytes   = 64 << 20
	maxAuditRecordBytes = 128 << 10
)

var (
	ErrAuditLogCorrupt   = errors.New("tamper-evident audit log is corrupt")
	ErrAuditLogPoisoned  = errors.New("audit log writer is poisoned after an I/O failure")
	ErrAuditEventInvalid = errors.New("invalid audit event")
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

// AuditLog is a single-process append-only hash chain. The signing key must be
// supplied by an institution-controlled HSM or signing service at runtime.
type AuditLog struct {
	mu         sync.Mutex
	path       string
	privateKey ed25519.PrivateKey
	publicKey  ed25519.PublicKey
	sequence   uint64
	tailHash   string
	poisoned   bool
}

func OpenAuditLog(path string, privateKey ed25519.PrivateKey) (*AuditLog, error) {
	if path == "" || len(privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("audit path and Ed25519 private key are required")
	}
	keyCopy := append(ed25519.PrivateKey(nil), privateKey...)
	publicKey := append(ed25519.PublicKey(nil), keyCopy.Public().(ed25519.PublicKey)...)
	log := &AuditLog{path: path, privateKey: keyCopy, publicKey: publicKey}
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
		Signature:    ed25519.Sign(l.privateKey, hash[:]),
	}
	line, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(line) > maxAuditRecordBytes {
		return ErrAuditEventInvalid
	}
	line = append(line, '\n')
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
	if info.Size() == 0 {
		return 0, "", nil
	}
	last := []byte{0}
	if _, err := file.ReadAt(last, info.Size()-1); err != nil || last[0] != '\n' {
		return 0, "", ErrAuditLogCorrupt
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return 0, "", err
	}
	scanner := bufio.NewScanner(file)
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
		sequence, previousHash = record.Sequence, record.Hash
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
