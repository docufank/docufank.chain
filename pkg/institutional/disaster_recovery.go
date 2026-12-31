package institutional

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	auditBackupVersion   = 1
	maxAuditBackupBytes = 96 << 20
)

var (
	ErrAuditBackupInvalid = errors.New("invalid or untrusted audit backup")
	ErrAuditBackupExists = errors.New("audit backup destination already exists")
)

type auditBackupPayload struct {
	Version          int       `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	Nonce            []byte    `json:"nonce"`
	CiphertextSHA256 string    `json:"ciphertext_sha256"`
}

type auditBackupEnvelope struct {
	Version          int       `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	Nonce            []byte    `json:"nonce"`
	Ciphertext       []byte    `json:"ciphertext"`
	CiphertextSHA256 string    `json:"ciphertext_sha256"`
	Signature        []byte    `json:"signature"`
}

// CreateEncryptedAuditBackup verifies the source chain, encrypts it with a
// caller-supplied 256-bit key, signs the backup manifest, and writes a
// mode-0600 file without overwriting an existing backup.
func CreateEncryptedAuditBackup(ctx context.Context, sourcePath, backupPath string, signer AuditSigner, encryptionKey []byte) error {
	if ctx == nil || sourcePath == "" || backupPath == "" || sourcePath == backupPath ||
		signer == nil || len(encryptionKey) != 32 {
		return ErrAuditBackupInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	publicKey := signer.PublicKey()
	if len(publicKey) != ed25519.PublicKeySize {
		return ErrAuditBackupInvalid
	}
	if _, _, err := verifyAuditFile(sourcePath, publicKey); err != nil {
		return err
	}
	plain, err := readBoundedFile(sourcePath, maxAuditFileBytes)
	if err != nil {
		return err
	}
	if _, _, err := verifyAuditBytes(plain, publicKey); err != nil {
		return err
	}
	block, err := aes.NewCipher(encryptionKey)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	ciphertext := aead.Seal(nil, nonce, plain, []byte("DOCUFANK/INSTITUTIONAL/AUDIT-BACKUP/V1"))
	sum := sha256.Sum256(ciphertext)
	payload := auditBackupPayload{
		Version:          auditBackupVersion,
		CreatedAt:        time.Now().UTC(),
		Nonce:            nonce,
		CiphertextSHA256: hex.EncodeToString(sum[:]),
	}
	signed, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	envelope := auditBackupEnvelope{
		Version:          payload.Version,
		CreatedAt:        payload.CreatedAt,
		Nonce:            nonce,
		Ciphertext:       ciphertext,
		CiphertextSHA256: payload.CiphertextSHA256,
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	signature, err := signer.SignAudit(ctx, append([]byte("DOCUFANK/INSTITUTIONAL/AUDIT-BACKUP/SIGNATURE/V1\x00"), signed...))
	if err != nil {
		return err
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(publicKey,
		append([]byte("DOCUFANK/INSTITUTIONAL/AUDIT-BACKUP/SIGNATURE/V1\x00"), signed...), signature) {
		return ErrAuditBackupInvalid
	}
	envelope.Signature = signature
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	if len(encoded) > maxAuditBackupBytes {
		return ErrAuditBackupInvalid
	}
	return writeNoReplace(backupPath, encoded)
}

// RestoreEncryptedAuditBackup authenticates the backup signer, decrypts and
// verifies the complete audit chain, then creates a new destination atomically.
// It never overwrites an existing destination file.
func RestoreEncryptedAuditBackup(backupPath, destinationPath string, trustedPublicKey ed25519.PublicKey, encryptionKey []byte) error {
	if backupPath == "" || destinationPath == "" || backupPath == destinationPath ||
		len(trustedPublicKey) != ed25519.PublicKeySize || len(encryptionKey) != 32 {
		return ErrAuditBackupInvalid
	}
	encoded, err := readBoundedFile(backupPath, maxAuditBackupBytes)
	if err != nil {
		return err
	}
	var envelope auditBackupEnvelope
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return ErrAuditBackupInvalid
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ErrAuditBackupInvalid
	}
	if envelope.Version != auditBackupVersion || envelope.CreatedAt.IsZero() ||
		len(envelope.Nonce) != 12 || len(envelope.Signature) != ed25519.SignatureSize ||
		len(envelope.Ciphertext) == 0 {
		return ErrAuditBackupInvalid
	}
	sum := sha256.Sum256(envelope.Ciphertext)
	if envelope.CiphertextSHA256 != hex.EncodeToString(sum[:]) {
		return ErrAuditBackupInvalid
	}
	payload := auditBackupPayload{
		Version:          envelope.Version,
		CreatedAt:        envelope.CreatedAt,
		Nonce:            envelope.Nonce,
		CiphertextSHA256: envelope.CiphertextSHA256,
	}
	signed, err := json.Marshal(payload)
	if err != nil || !ed25519.Verify(trustedPublicKey,
		append([]byte("DOCUFANK/INSTITUTIONAL/AUDIT-BACKUP/SIGNATURE/V1\x00"), signed...), envelope.Signature) {
		return ErrAuditBackupInvalid
	}
	block, err := aes.NewCipher(encryptionKey)
	if err != nil {
		return ErrAuditBackupInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return ErrAuditBackupInvalid
	}
	plain, err := aead.Open(nil, envelope.Nonce, envelope.Ciphertext, []byte("DOCUFANK/INSTITUTIONAL/AUDIT-BACKUP/V1"))
	if err != nil {
		return ErrAuditBackupInvalid
	}
	if _, _, err := verifyAuditBytes(plain, trustedPublicKey); err != nil {
		return ErrAuditBackupInvalid
	}
	return writeNoReplace(destinationPath, plain)
}

func verifyAuditBytes(data []byte, publicKey ed25519.PublicKey) (uint64, string, error) {
	if len(data) > maxAuditFileBytes {
		return 0, "", ErrAuditLogCorrupt
	}
	tmp, err := os.CreateTemp("", "docufank-audit-verify-*.log")
	if err != nil {
		return 0, "", err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return 0, "", err
	}
	if err := tmp.Close(); err != nil {
		return 0, "", err
	}
	return verifyAuditFile(path, publicKey)
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() < 0 || info.Size() > limit {
		return nil, ErrAuditBackupInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrAuditBackupInvalid
	}
	return data, nil
}

func writeNoReplace(path string, data []byte) error {
	if path == "" {
		return ErrAuditBackupInvalid
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".docufank-audit-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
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
	if err := os.Link(tmpPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrAuditBackupExists
		}
		return err
	}
	return nil
}
