package institutional

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func auditTestKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return publicKey, privateKey
}

type testAuditSigner struct {
	privateKey ed25519.PrivateKey
}

func (s testAuditSigner) PublicKey() ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), s.privateKey.Public().(ed25519.PublicKey)...)
}

func (s testAuditSigner) SignAudit(ctx context.Context, message []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ed25519.Sign(s.privateKey, message), nil
}

func auditTestEvent(requestID string) AuditEvent {
	return AuditEvent{
		At:            time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC),
		ParticipantID: "bank-a",
		ServiceID:     "payment-api",
		Rail:          RailBIFAST,
		Action:        ActionPaymentSubmit,
		RequestID:     requestID,
		Allowed:       true,
		ReasonCode:    "exact_grant",
	}
}

func TestAuditLogAppendVerifyAndReopen(t *testing.T) {
	publicKey, privateKey := auditTestKey(t)
	path := filepath.Join(t.TempDir(), "audit", "events.log")
	log, err := OpenAuditLog(path, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-2")); err != nil {
		t.Fatal(err)
	}
	sequence, tail, err := VerifyAuditLog(path, publicKey)
	if err != nil || sequence != 2 || tail == "" {
		t.Fatalf("verify sequence=%d tail=%q err=%v", sequence, tail, err)
	}
	reopened, err := OpenAuditLog(path, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Append(context.Background(), auditTestEvent("request-3")); err != nil {
		t.Fatal(err)
	}
	sequence, _, err = VerifyAuditLog(path, publicKey)
	if err != nil || sequence != 3 {
		t.Fatalf("reopened log sequence=%d err=%v", sequence, err)
	}
}

func TestAuditLogDetectsMutationAndTruncation(t *testing.T) {
	publicKey, privateKey := auditTestKey(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	log, err := OpenAuditLog(path, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mutated := append([]byte(nil), original...)
	for i := range mutated {
		if mutated[i] == '1' {
			mutated[i] = '2'
			break
		}
	}
	if err := os.WriteFile(path, mutated, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyAuditLog(path, publicKey); !errors.Is(err, ErrAuditLogCorrupt) {
		t.Fatalf("expected mutation detection, got %v", err)
	}
	if err := os.WriteFile(path, original[:len(original)-3], 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyAuditLog(path, publicKey); !errors.Is(err, ErrAuditLogCorrupt) {
		t.Fatalf("expected truncated record rejection, got %v", err)
	}
}

func TestAuditLogRejectsWrongSigningKeyAndInvalidEvent(t *testing.T) {
	_, privateKey := auditTestKey(t)
	_, wrongKey := auditTestKey(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	log, err := OpenAuditLog(path, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAuditLog(path, testAuditSigner{privateKey: wrongKey}); !errors.Is(err, ErrAuditLogCorrupt) {
		t.Fatalf("expected signing key mismatch rejection, got %v", err)
	}
	if err := log.Append(context.Background(), AuditEvent{ReasonCode: "bad"}); !errors.Is(err, ErrAuditEventInvalid) {
		t.Fatalf("expected invalid event rejection, got %v", err)
	}
}

func TestEncryptedAuditBackupRestoreAndTamperDetection(t *testing.T) {
	publicKey, privateKey := auditTestKey(t)
	encryptionKey := make([]byte, 32)
	if _, err := rand.Read(encryptionKey); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "audit.log")
	log, err := OpenAuditLog(source, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backup", "audit.backup")
	if err := CreateEncryptedAuditBackup(context.Background(), source, backup, testAuditSigner{privateKey: privateKey}, encryptionKey); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(dir, "restore", "audit.log")
	if err := RestoreEncryptedAuditBackup(backup, restored, publicKey, encryptionKey); err != nil {
		t.Fatal(err)
	}
	sequence, _, err := VerifyAuditLog(restored, publicKey)
	if err != nil || sequence != 1 {
		t.Fatalf("restored sequence=%d err=%v", sequence, err)
	}
	if err := RestoreEncryptedAuditBackup(backup, restored, publicKey, encryptionKey); !errors.Is(err, ErrAuditBackupExists) {
		t.Fatalf("expected no-overwrite protection, got %v", err)
	}
}

func TestEncryptedAuditBackupRejectsWrongKeyAndTampering(t *testing.T) {
	publicKey, privateKey := auditTestKey(t)
	encryptionKey := make([]byte, 32)
	if _, err := rand.Read(encryptionKey); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "audit.log")
	log, err := OpenAuditLog(source, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "audit.backup")
	if err := CreateEncryptedAuditBackup(context.Background(), source, backup, testAuditSigner{privateKey: privateKey}, encryptionKey); err != nil {
		t.Fatal(err)
	}
	wrongKey := make([]byte, 32)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatal(err)
	}
	if err := RestoreEncryptedAuditBackup(backup, filepath.Join(dir, "wrong-key.log"), publicKey, wrongKey); !errors.Is(err, ErrAuditBackupInvalid) {
		t.Fatalf("expected wrong encryption key rejection, got %v", err)
	}
	data, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 1
	if err := os.WriteFile(backup, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreEncryptedAuditBackup(backup, filepath.Join(dir, "tampered.log"), publicKey, encryptionKey); !errors.Is(err, ErrAuditBackupInvalid) {
		t.Fatalf("expected backup tamper detection, got %v", err)
	}
}

func TestAuditCheckpointDetectsTruncatedSuffix(t *testing.T) {
	publicKey, privateKey := auditTestKey(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	log, err := OpenAuditLog(path, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-2")); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := log.CreateCheckpoint(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sequence, _, err := VerifyAuditLogWithCheckpoint(path, publicKey, checkpoint); err != nil || sequence != 2 {
		t.Fatalf("valid checkpoint verification sequence=%d err=%v", sequence, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) < 3 {
		t.Fatal("expected two audit records")
	}
	truncated := append(append([]byte(nil), lines[0]...), '\n')
	if err := os.WriteFile(path, truncated, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyAuditLogWithCheckpoint(path, publicKey, checkpoint); !errors.Is(err, ErrAuditCheckpointInvalid) {
		t.Fatalf("expected anchored suffix truncation detection, got %v", err)
	}
}

func TestAuditCheckpointRejectsAlteredSignature(t *testing.T) {
	publicKey, privateKey := auditTestKey(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	log, err := OpenAuditLog(path, testAuditSigner{privateKey: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(context.Background(), auditTestEvent("request-1")); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := log.CreateCheckpoint(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.Signature[0] ^= 1
	if err := VerifyAuditCheckpoint(checkpoint, publicKey); !errors.Is(err, ErrAuditCheckpointInvalid) {
		t.Fatalf("expected invalid checkpoint rejection, got %v", err)
	}
}
