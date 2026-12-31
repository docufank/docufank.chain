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
	"time"
)

var ErrRegistryRepositoryUnavailable = errors.New("participant registry repository unavailable")

// ParticipantRegistryRepository must provide linearizable compare-and-swap
// semantics across every gateway instance. A production implementation must
// use a shared transactional database or consensus-backed store.
type ParticipantRegistryRepository interface {
	Load(context.Context) (SignedParticipantRegistry, bool, error)
	CompareAndSwap(context.Context, uint64, SignedParticipantRegistry) error
}

// SQLParticipantRegistryRepository targets PostgreSQL-compatible SQL. The
// caller supplies a database/sql connection configured with its reviewed
// driver, TLS, credentials and connection pool.
type SQLParticipantRegistryRepository struct {
	db *sql.DB
}

func NewSQLParticipantRegistryRepository(db *sql.DB) (*SQLParticipantRegistryRepository, error) {
	if db == nil {
		return nil, ErrRegistryRepositoryUnavailable
	}
	return &SQLParticipantRegistryRepository{db: db}, nil
}

// EnsureSchema creates the single-snapshot table. Run schema changes through
// the institution's migration process in controlled production deployments.
func (r *SQLParticipantRegistryRepository) EnsureSchema(ctx context.Context) error {
	if r == nil || r.db == nil || ctx == nil {
		return ErrRegistryRepositoryUnavailable
	}
	const query = `CREATE TABLE IF NOT EXISTS docufank_participant_registry (
		registry_id SMALLINT PRIMARY KEY CHECK (registry_id = 1),
		version BIGINT NOT NULL CHECK (version > 0),
		snapshot BYTEA NOT NULL,
		digest_sha256 CHAR(64) NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL
	)`
	_, err := r.db.ExecContext(ctx, query)
	return err
}

func (r *SQLParticipantRegistryRepository) Load(ctx context.Context) (SignedParticipantRegistry, bool, error) {
	if r == nil || r.db == nil || ctx == nil {
		return SignedParticipantRegistry{}, false, ErrRegistryRepositoryUnavailable
	}
	var version int64
	var encoded []byte
	var expectedDigest string
	err := r.db.QueryRowContext(ctx,
		`SELECT version, snapshot, digest_sha256 FROM docufank_participant_registry WHERE registry_id = 1`,
	).Scan(&version, &encoded, &expectedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return SignedParticipantRegistry{}, false, nil
	}
	if err != nil {
		return SignedParticipantRegistry{}, false, err
	}
	if version <= 0 || len(encoded) == 0 || len(encoded) > 16<<20 {
		return SignedParticipantRegistry{}, false, errors.New("stored participant registry row is invalid")
	}
	digest := sha256.Sum256(encoded)
	if hex.EncodeToString(digest[:]) != expectedDigest {
		return SignedParticipantRegistry{}, false, errors.New("stored participant registry digest mismatch")
	}
	var snapshot SignedParticipantRegistry
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		return SignedParticipantRegistry{}, false, fmt.Errorf("decode stored participant registry: %w", err)
	}
	if snapshot.Payload.Version != uint64(version) {
		return SignedParticipantRegistry{}, false, errors.New("stored participant registry version mismatch")
	}
	return snapshot, true, nil
}

func (r *SQLParticipantRegistryRepository) CompareAndSwap(ctx context.Context, expectedVersion uint64, snapshot SignedParticipantRegistry) error {
	if r == nil || r.db == nil || ctx == nil {
		return ErrRegistryRepositoryUnavailable
	}
	if expectedVersion > math.MaxInt64 || snapshot.Payload.Version == 0 || snapshot.Payload.Version > math.MaxInt64 ||
		snapshot.Payload.Version <= expectedVersion {
		return ErrRegistryVersion
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(encoded)
	const query = `INSERT INTO docufank_participant_registry
		(registry_id, version, snapshot, digest_sha256, updated_at)
		VALUES (1, $1, $2, $3, $4)
		ON CONFLICT (registry_id) DO UPDATE SET
			version = EXCLUDED.version,
			snapshot = EXCLUDED.snapshot,
			digest_sha256 = EXCLUDED.digest_sha256,
			updated_at = EXCLUDED.updated_at
		WHERE docufank_participant_registry.version = $5`
	result, err := r.db.ExecContext(ctx, query,
		int64(snapshot.Payload.Version), encoded, hex.EncodeToString(digest[:]), time.Now().UTC(), int64(expectedVersion))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRegistryRepositoryUnavailable, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrRegistryVersion
	}
	return nil
}

// NewRepositoryParticipantRegistry restores and verifies the last signed
// snapshot before serving authorization decisions. The repository is then
// used for all subsequent monotonic updates.
func NewRepositoryParticipantRegistry(ctx context.Context, trustKeys map[string]ed25519.PublicKey, repository ParticipantRegistryRepository) (*ParticipantRegistry, error) {
	if ctx == nil || repository == nil {
		return nil, ErrRegistryRepositoryUnavailable
	}
	registry, err := NewParticipantRegistry(trustKeys)
	if err != nil {
		return nil, err
	}
	snapshot, found, err := repository.Load(ctx)
	if err != nil {
		return nil, err
	}
	if found {
		if err := registry.ApplyContext(ctx, snapshot); err != nil {
			return nil, fmt.Errorf("verify restored participant registry: %w", err)
		}
	}
	registry.repository = repository
	return registry, nil
}
