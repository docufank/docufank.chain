package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

var (
	ErrKeyLifecycleStoreUnavailable = errors.New("institutional SQL key lifecycle store unavailable")
	ErrKeyLifecycleAuditCorrupt     = errors.New("institutional SQL key lifecycle audit chain is corrupt")
)

const maxSQLKeyLifecycleRecords = 10000
const maxSQLKeyLifecycleAuditRows = 1000000

// SQLKeyLifecycleStore is a PostgreSQL-compatible shared store. State changes,
// public metadata and the signed audit-chain append commit in one transaction.
// The supplied AuditSigner should use a separately governed HSM audit key.
type SQLKeyLifecycleStore struct {
	db        *sql.DB
	validator PublicKeyValidator
	signer    AuditSigner
	publicKey ed25519.PublicKey
}

func NewSQLKeyLifecycleStore(db *sql.DB, validator PublicKeyValidator, signer AuditSigner) (*SQLKeyLifecycleStore, error) {
	if db == nil || validator == nil || signer == nil {
		return nil, ErrKeyLifecycleStoreUnavailable
	}
	publicKey := signer.PublicKey()
	if len(publicKey) != ed25519.PublicKeySize {
		return nil, ErrKeyLifecycleStoreUnavailable
	}
	return &SQLKeyLifecycleStore{
		db: db, validator: validator, signer: signer,
		publicKey: append(ed25519.PublicKey(nil), publicKey...),
	}, nil
}

// EnsureSchema is intended for controlled migrations, not automatic startup
// mutation in a production deployment.
func (s *SQLKeyLifecycleStore) EnsureSchema(ctx context.Context) error {
	if s == nil || s.db == nil || ctx == nil {
		return ErrKeyLifecycleStoreUnavailable
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS docufank_key_lifecycle_meta (
			singleton SMALLINT PRIMARY KEY CHECK (singleton = 1),
			version BIGINT NOT NULL CHECK (version >= 0),
			audit_sequence BIGINT NOT NULL CHECK (audit_sequence >= 0),
			audit_tail_hash CHAR(64) NOT NULL
		)`,
		`INSERT INTO docufank_key_lifecycle_meta (singleton, version, audit_sequence, audit_tail_hash)
			VALUES (1, 0, 0, '') ON CONFLICT (singleton) DO NOTHING`,
		`CREATE TABLE IF NOT EXISTS docufank_institutional_keys (
			participant_id VARCHAR(64) NOT NULL,
			key_id VARCHAR(128) NOT NULL,
			algorithm VARCHAR(64) NOT NULL,
			public_key BYTEA NOT NULL,
			state VARCHAR(16) NOT NULL,
			created_at TIMESTAMPTZ NOT NULL,
			activated_at TIMESTAMPTZ NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL,
			PRIMARY KEY (participant_id, key_id)
		)`,
		`CREATE TABLE IF NOT EXISTS docufank_key_lifecycle_audit (
			sequence BIGINT PRIMARY KEY,
			previous_hash CHAR(64) NOT NULL,
			event BYTEA NOT NULL,
			hash_sha256 CHAR(64) NOT NULL,
			signature BYTEA NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize institutional key lifecycle schema: %w", err)
		}
	}
	return nil
}

func (s *SQLKeyLifecycleStore) Load(ctx context.Context) (uint64, []InstitutionalKeyRecord, error) {
	if s == nil || s.db == nil || ctx == nil {
		return 0, nil, ErrKeyLifecycleStoreUnavailable
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()

	var version int64
	if err := tx.QueryRowContext(ctx,
		`SELECT version FROM docufank_key_lifecycle_meta WHERE singleton = 1`,
	).Scan(&version); err != nil {
		return 0, nil, err
	}
	if version < 0 {
		return 0, nil, ErrKeyValidation
	}
	rows, err := tx.QueryContext(ctx, `SELECT participant_id, key_id, algorithm, public_key, state,
		created_at, activated_at, updated_at FROM docufank_institutional_keys
		ORDER BY participant_id, key_id`)
	if err != nil {
		return 0, nil, err
	}
	records := make([]InstitutionalKeyRecord, 0)
	for rows.Next() {
		var record InstitutionalKeyRecord
		var algorithm, state string
		if err := rows.Scan(&record.ParticipantID, &record.KeyID, &algorithm, &record.PublicKey,
			&state, &record.CreatedAt, &record.ActivatedAt, &record.UpdatedAt); err != nil {
			rows.Close()
			return 0, nil, err
		}
		record.Algorithm, record.State = KeyAlgorithm(algorithm), KeyState(state)
		records = append(records, record)
		if len(records) > maxSQLKeyLifecycleRecords {
			rows.Close()
			return 0, nil, ErrKeyValidation
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, nil, err
	}
	if err := rows.Close(); err != nil {
		return 0, nil, err
	}
	if err := validateKeySnapshot(records, s.validator); err != nil && len(records) != 0 {
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return uint64(version), cloneKeyRecords(records), nil
}

type keyAuditRecordPayload struct {
	Sequence     uint64        `json:"sequence"`
	PreviousHash string        `json:"previous_hash"`
	Event        KeyAuditEvent `json:"event"`
}

func hashKeyAuditPayload(payload keyAuditRecordPayload) ([32]byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(append([]byte("DOCUFANK/INSTITUTIONAL/KEY-AUDIT/V1\x00"), encoded...)), nil
}

func validateKeyAuditEvent(event KeyAuditEvent) error {
	if event.At.IsZero() || !validToken(event.OperationID, 128) ||
		!validToken(event.ParticipantID, 64) || !validToken(event.KeyID, 128) ||
		!validKeyAlgorithm(event.Algorithm) || !validKeyState(event.To) ||
		(event.From != "" && !validKeyState(event.From)) || len(event.DigestSHA256) != 64 {
		return ErrKeyOperationInput
	}
	if _, err := hex.DecodeString(event.DigestSHA256); err != nil {
		return ErrKeyOperationInput
	}
	if !validToken(event.ApproverIDs[0], 64) || !validToken(event.ApproverIDs[1], 64) ||
		event.ApproverIDs[0] == event.ApproverIDs[1] {
		return ErrDualApprovalRequired
	}
	return nil
}

func (s *SQLKeyLifecycleStore) Commit(
	ctx context.Context,
	expectedVersion uint64,
	records []InstitutionalKeyRecord,
	event KeyAuditEvent,
) (uint64, error) {
	if s == nil || s.db == nil || ctx == nil || len(records) > maxSQLKeyLifecycleRecords {
		return 0, ErrKeyLifecycleStoreUnavailable
	}
	if expectedVersion >= math.MaxInt64 {
		return 0, ErrKeyStoreConflict
	}
	if err := validateKeySnapshot(records, s.validator); err != nil && len(records) != 0 {
		return 0, err
	}
	if err := validateKeyAuditEvent(event); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var version, sequence int64
	var tailHash string
	if err := tx.QueryRowContext(ctx, `SELECT version, audit_sequence, audit_tail_hash
		FROM docufank_key_lifecycle_meta WHERE singleton = 1 FOR UPDATE`,
	).Scan(&version, &sequence, &tailHash); err != nil {
		return 0, err
	}
	if version < 0 || sequence < 0 || uint64(version) != expectedVersion || version == math.MaxInt64 || sequence == math.MaxInt64 {
		return 0, ErrKeyStoreConflict
	}
	var previousAlgorithm, previousState string
	lookupErr := tx.QueryRowContext(ctx, `SELECT algorithm, state FROM docufank_institutional_keys
		WHERE participant_id = $1 AND key_id = $2 FOR UPDATE`,
		event.ParticipantID, event.KeyID,
	).Scan(&previousAlgorithm, &previousState)
	if errors.Is(lookupErr, sql.ErrNoRows) {
		if event.From != "" || event.To != KeyStatePending {
			return 0, ErrKeyStateConflict
		}
	} else if lookupErr != nil {
		return 0, lookupErr
	} else if KeyAlgorithm(previousAlgorithm) != event.Algorithm || KeyState(previousState) != event.From {
		return 0, ErrKeyStateConflict
	}
	matched := false
	for _, record := range records {
		if record.ParticipantID == event.ParticipantID && record.KeyID == event.KeyID {
			matched = record.Algorithm == event.Algorithm && record.State == event.To
			break
		}
	}
	if !matched {
		return 0, ErrKeyStateConflict
	}
	var priorHash string
	if sequence > 0 {
		if len(tailHash) != 64 {
			return 0, ErrKeyLifecycleAuditCorrupt
		}
		priorHash = tailHash
	} else if tailHash != "" {
		return 0, ErrKeyLifecycleAuditCorrupt
	}

	// Replacing the bounded snapshot inside one serializable transaction keeps
	// state and audit atomic. WithActiveKey locks the matching key row, so a
	// concurrent transition waits for an in-flight HSM signing operation.
	if _, err := tx.ExecContext(ctx, `DELETE FROM docufank_institutional_keys`); err != nil {
		return 0, err
	}
	for _, record := range records {
		if _, err := tx.ExecContext(ctx, `INSERT INTO docufank_institutional_keys
			(participant_id, key_id, algorithm, public_key, state, created_at, activated_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			record.ParticipantID, record.KeyID, string(record.Algorithm), record.PublicKey,
			string(record.State), record.CreatedAt.UTC(), record.ActivatedAt.UTC(), record.UpdatedAt.UTC()); err != nil {
			return 0, err
		}
	}

	payload := keyAuditRecordPayload{
		Sequence: uint64(sequence + 1), PreviousHash: priorHash, Event: event,
	}
	hash, err := hashKeyAuditPayload(payload)
	if err != nil {
		return 0, err
	}
	signature, err := s.signer.SignAudit(ctx, hash[:])
	if err != nil {
		return 0, fmt.Errorf("sign key lifecycle audit event: %w", err)
	}
	if len(signature) != ed25519.SignatureSize || !ed25519.Verify(s.publicKey, hash[:], signature) {
		return 0, ErrKeyLifecycleAuditCorrupt
	}
	encodedEvent, err := json.Marshal(event)
	if err != nil {
		return 0, err
	}
	hashHex := hex.EncodeToString(hash[:])
	if _, err := tx.ExecContext(ctx, `INSERT INTO docufank_key_lifecycle_audit
		(sequence, previous_hash, event, hash_sha256, signature) VALUES ($1,$2,$3,$4,$5)`,
		sequence+1, priorHash, encodedEvent, hashHex, signature); err != nil {
		return 0, err
	}
	nextVersion := version + 1
	if _, err := tx.ExecContext(ctx, `UPDATE docufank_key_lifecycle_meta
		SET version = $1, audit_sequence = $2, audit_tail_hash = $3 WHERE singleton = 1`,
		nextVersion, sequence+1, hashHex); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(nextVersion), nil
}

// WithActiveKey holds a database row lock for the complete signing callback.
// A concurrent Commit cannot replace or revoke the key until HSM signing and
// signature verification finish.
func (s *SQLKeyLifecycleStore) WithActiveKey(
	ctx context.Context,
	participantID, keyID string,
	algorithm KeyAlgorithm,
	fn func(InstitutionalKeyRecord) error,
) error {
	if s == nil || s.db == nil || ctx == nil || fn == nil ||
		!validToken(participantID, 64) || !validToken(keyID, 128) || !validKeyAlgorithm(algorithm) {
		return ErrKeyOperationInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var record InstitutionalKeyRecord
	var algorithmText, stateText string
	err = tx.QueryRowContext(ctx, `SELECT participant_id, key_id, algorithm, public_key, state,
		created_at, activated_at, updated_at
		FROM docufank_institutional_keys
		WHERE participant_id = $1 AND key_id = $2 FOR UPDATE`,
		participantID, keyID,
	).Scan(&record.ParticipantID, &record.KeyID, &algorithmText, &record.PublicKey,
		&stateText, &record.CreatedAt, &record.ActivatedAt, &record.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrKeyNotFound
	}
	if err != nil {
		return err
	}
	record.Algorithm, record.State = KeyAlgorithm(algorithmText), KeyState(stateText)
	if record.Algorithm != algorithm || record.State != KeyStateActive {
		return ErrKeyNotActive
	}
	if err := s.validator.ValidatePublicKey(record.Algorithm, record.PublicKey); err != nil {
		return fmt.Errorf("%w: %v", ErrKeyValidation, err)
	}
	if err := fn(cloneKeyRecord(record)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

// VerifyAuditChain checks every persisted key-lifecycle audit record and the
// database's committed tail. Run at startup and during independent audits.
func (s *SQLKeyLifecycleStore) VerifyAuditChain(ctx context.Context) error {
	if s == nil || s.db == nil || ctx == nil {
		return ErrKeyLifecycleStoreUnavailable
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var expectedSequence int64
	var expectedTail string
	if err := tx.QueryRowContext(ctx, `SELECT audit_sequence, audit_tail_hash
		FROM docufank_key_lifecycle_meta WHERE singleton = 1`).Scan(&expectedSequence, &expectedTail); err != nil {
		return err
	}
	if expectedSequence < 0 || expectedSequence > maxSQLKeyLifecycleAuditRows {
		return ErrKeyLifecycleAuditCorrupt
	}
	rows, err := tx.QueryContext(ctx, `SELECT sequence, previous_hash, event, hash_sha256, signature
		FROM docufank_key_lifecycle_audit ORDER BY sequence ASC`)
	if err != nil {
		return err
	}
	var sequence int64
	var previousHash string
	for rows.Next() {
		var current int64
		var prev, hashHex string
		var encoded, signature []byte
		if err := rows.Scan(&current, &prev, &encoded, &hashHex, &signature); err != nil {
			rows.Close()
			return err
		}
		sequence++
		if current != sequence || prev != previousHash {
			rows.Close()
			return ErrKeyLifecycleAuditCorrupt
		}
		var event KeyAuditEvent
		if err := json.Unmarshal(encoded, &event); err != nil || validateKeyAuditEvent(event) != nil {
			rows.Close()
			return ErrKeyLifecycleAuditCorrupt
		}
		payload := keyAuditRecordPayload{Sequence: uint64(current), PreviousHash: prev, Event: event}
		hash, err := hashKeyAuditPayload(payload)
		if err != nil || hex.EncodeToString(hash[:]) != hashHex ||
			len(signature) != ed25519.SignatureSize || !ed25519.Verify(s.publicKey, hash[:], signature) {
			rows.Close()
			return ErrKeyLifecycleAuditCorrupt
		}
		previousHash = hashHex
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if sequence != expectedSequence || previousHash != expectedTail {
		return ErrKeyLifecycleAuditCorrupt
	}
	return tx.Commit()
}
