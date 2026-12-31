package institutional

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// SQLHSMCeremonyStore persists ceremony state and approval uniqueness in
// PostgreSQL. It contains metadata and approval signatures only; never key
// material, PINs, seeds, credentials or wallet data.
type SQLHSMCeremonyStore struct {
	db *sql.DB
}

func NewSQLHSMCeremonyStore(db *sql.DB) (*SQLHSMCeremonyStore, error) {
	if db == nil {
		return nil, ErrKeyLifecycleStoreUnavailable
	}
	return &SQLHSMCeremonyStore{db: db}, nil
}

// EnsureSchema must be run by a controlled migration identity, not by the
// online application role in production.
func (s *SQLHSMCeremonyStore) EnsureSchema(ctx context.Context) error {
	if s == nil || s.db == nil || ctx == nil {
		return ErrKeyLifecycleStoreUnavailable
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS docufank_hsm_ceremonies (
			ceremony_id VARCHAR(128) PRIMARY KEY,
			participant_id VARCHAR(64) NOT NULL,
			state VARCHAR(16) NOT NULL,
			payload BYTEA NOT NULL,
			version BIGINT NOT NULL DEFAULT 1,
			updated_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS docufank_hsm_ceremonies_participant_state
			ON docufank_hsm_ceremonies (participant_id, state)`,
		`CREATE TABLE IF NOT EXISTS docufank_hsm_ceremony_approvals (
			ceremony_id VARCHAR(128) NOT NULL REFERENCES docufank_hsm_ceremonies(ceremony_id),
			approver_id VARCHAR(64) NOT NULL,
			role VARCHAR(64) NOT NULL,
			approved_at TIMESTAMPTZ NOT NULL,
			PRIMARY KEY (ceremony_id, approver_id),
			UNIQUE (ceremony_id, role)
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("create HSM ceremony schema: %w", err)
		}
	}
	return nil
}

func encodeHSMCeremony(c HSMKeyCeremony) ([]byte, error) {
	if !validToken(c.ID, 128) || !validToken(c.ParticipantID, 64) ||
		c.DigestHex == "" || len(c.Approvals) > 5 {
		return nil, ErrHSMCeremonyInvalid
	}
	data, err := json.Marshal(c)
	if err != nil || len(data) > 64<<10 {
		return nil, ErrHSMCeremonyInvalid
	}
	return data, nil
}

func decodeHSMCeremony(data []byte, id, participant, state string) (HSMKeyCeremony, error) {
	if len(data) == 0 || len(data) > 64<<10 {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	var ceremony HSMKeyCeremony
	decoderErr := json.Unmarshal(data, &ceremony)
	if decoderErr != nil || ceremony.ID != id || ceremony.ParticipantID != participant ||
		string(ceremony.State) != state || ceremony.DigestHex != ceremonyDigest(ceremony) {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	return cloneHSMCeremony(ceremony), nil
}

func (s *SQLHSMCeremonyStore) Create(ctx context.Context, ceremony HSMKeyCeremony) error {
	if s == nil || s.db == nil || ctx == nil {
		return ErrKeyLifecycleStoreUnavailable
	}
	data, err := encodeHSMCeremony(ceremony)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO docufank_hsm_ceremonies
		(ceremony_id, participant_id, state, payload, version, updated_at)
		VALUES ($1, $2, $3, $4, 1, $5) ON CONFLICT (ceremony_id) DO NOTHING`,
		ceremony.ID, ceremony.ParticipantID, string(ceremony.State), data, time.Now().UTC())
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrHSMCeremonyReplay
	}
	return nil
}

func (s *SQLHSMCeremonyStore) Load(ctx context.Context, id string) (HSMKeyCeremony, error) {
	if s == nil || s.db == nil || ctx == nil || !validToken(id, 128) {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	var participant, state string
	var payload []byte
	err := s.db.QueryRowContext(ctx, `SELECT participant_id, state, payload
		FROM docufank_hsm_ceremonies WHERE ceremony_id = $1`, id).
		Scan(&participant, &state, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return HSMKeyCeremony{}, ErrKeyNotFound
	}
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	return decodeHSMCeremony(payload, id, participant, state)
}

func (s *SQLHSMCeremonyStore) AddApproval(ctx context.Context, id string, approval HSMCeremonyApproval, now time.Time) (HSMKeyCeremony, error) {
	if s == nil || s.db == nil || ctx == nil || !validToken(id, 128) {
		return HSMKeyCeremony{}, ErrHSMCeremonyInvalid
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	defer tx.Rollback()

	var participant, state string
	var payload []byte
	err = tx.QueryRowContext(ctx, `SELECT participant_id, state, payload
		FROM docufank_hsm_ceremonies WHERE ceremony_id = $1 FOR UPDATE`, id).
		Scan(&participant, &state, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return HSMKeyCeremony{}, ErrKeyNotFound
	}
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	ceremony, err := decodeHSMCeremony(payload, id, participant, state)
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	if ceremony.State != HSMCeremonyDraft || !ceremony.ExpiresAt.After(now) {
		return HSMKeyCeremony{}, ErrHSMCeremonyState
	}
	for _, existing := range ceremony.Approvals {
		if existing.ApproverID == approval.ApproverID || existing.Role == approval.Role {
			return HSMKeyCeremony{}, ErrHSMCeremonyReplay
		}
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO docufank_hsm_ceremony_approvals
		(ceremony_id, approver_id, role, approved_at)
		VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		id, approval.ApproverID, approval.Role, approval.ApprovedAt.UTC())
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	if rows != 1 {
		return HSMKeyCeremony{}, ErrHSMCeremonyReplay
	}
	ceremony.Approvals = append(ceremony.Approvals, approval)
	updated, err := encodeHSMCeremony(ceremony)
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	result, err = tx.ExecContext(ctx, `UPDATE docufank_hsm_ceremonies
		SET payload = $1, version = version + 1, updated_at = $2
		WHERE ceremony_id = $3 AND version = (SELECT version FROM docufank_hsm_ceremonies WHERE ceremony_id = $3)`,
		updated, now.UTC(), id)
	if err != nil {
		return HSMKeyCeremony{}, err
	}
	if rows, err = result.RowsAffected(); err != nil || rows != 1 {
		if err != nil {
			return HSMKeyCeremony{}, err
		}
		return HSMKeyCeremony{}, ErrHSMCeremonyState
	}
	if err := tx.Commit(); err != nil {
		return HSMKeyCeremony{}, err
	}
	return cloneHSMCeremony(ceremony), nil
}

func (s *SQLHSMCeremonyStore) SetState(ctx context.Context, id string, expected, next HSMCeremonyState) error {
	if s == nil || s.db == nil || ctx == nil || !validToken(id, 128) {
		return ErrHSMCeremonyInvalid
	}
	if expected == next || next == "" {
		return ErrHSMCeremonyState
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var participant, state string
	var payload []byte
	err = tx.QueryRowContext(ctx, `SELECT participant_id, state, payload
		FROM docufank_hsm_ceremonies WHERE ceremony_id = $1 FOR UPDATE`, id).
		Scan(&participant, &state, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrKeyNotFound
	}
	if err != nil {
		return err
	}
	ceremony, err := decodeHSMCeremony(payload, id, participant, state)
	if err != nil {
		return err
	}
	if ceremony.State != expected {
		return ErrHSMCeremonyState
	}
	ceremony.State = next
	updated, err := encodeHSMCeremony(ceremony)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE docufank_hsm_ceremonies
		SET state = $1, payload = $2, version = version + 1, updated_at = $3
		WHERE ceremony_id = $4 AND state = $5`,
		string(next), updated, time.Now().UTC(), id, string(expected))
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrHSMCeremonyState
	}
	return tx.Commit()
}

var _ HSMCeremonyStore = (*SQLHSMCeremonyStore)(nil)
