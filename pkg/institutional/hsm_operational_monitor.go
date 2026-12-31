package institutional

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// HSMOperationalSnapshot contains bounded, non-identifying operational state.
// It deliberately excludes participant IDs, key IDs, ceremony IDs and errors.
type HSMOperationalSnapshot struct {
	CheckedAt          time.Time
	DatabaseAvailable  bool
	HSMAvailable       bool
	StaleExecuting     int64
	Outcome            string
}

// HSMOperationalObserver must export only bounded labels (outcome). It must
// never attach identifiers, raw errors, payloads, or signatures to telemetry.
type HSMOperationalObserver interface {
	ObserveHSMOperationalSnapshot(HSMOperationalSnapshot)
}

type HSMStaleCeremonyReader interface {
	CountStaleExecuting(context.Context, time.Time) (int64, error)
}

// HSMOperationalMonitor performs read-only health checks. It never retries,
// resumes, aborts, or executes a ceremony.
type HSMOperationalMonitor struct {
	db       *sql.DB
	hsm      HSMBackend
	stale    HSMStaleCeremonyReader
	observer HSMOperationalObserver
	now      func() time.Time
}

func NewHSMOperationalMonitor(db *sql.DB, hsm HSMBackend, stale HSMStaleCeremonyReader, observer HSMOperationalObserver) (*HSMOperationalMonitor, error) {
	if db == nil || hsm == nil || stale == nil {
		return nil, ErrHSMCeremonyInvalid
	}
	return &HSMOperationalMonitor{db: db, hsm: hsm, stale: stale, observer: observer, now: time.Now}, nil
}

func (m *HSMOperationalMonitor) Check(ctx context.Context, staleAfter time.Duration) (HSMOperationalSnapshot, error) {
	if m == nil || ctx == nil || staleAfter < time.Minute || staleAfter > 24*time.Hour {
		return HSMOperationalSnapshot{}, ErrHSMCeremonyInvalid
	}
	snapshot := HSMOperationalSnapshot{CheckedAt: m.now().UTC(), Outcome: "ok"}
	if err := m.db.PingContext(ctx); err != nil {
		snapshot.Outcome = "database_unavailable"
		m.observe(snapshot)
		return snapshot, ErrKeyLifecycleStoreUnavailable
	}
	snapshot.DatabaseAvailable = true
	count, err := m.stale.CountStaleExecuting(ctx, snapshot.CheckedAt.Add(-staleAfter))
	if err != nil {
		snapshot.Outcome = "database_query_failed"
		m.observe(snapshot)
		return snapshot, ErrKeyLifecycleStoreUnavailable
	}
	snapshot.StaleExecuting = count
	if err := m.hsm.Health(ctx); err != nil {
		snapshot.Outcome = "hsm_unavailable"
		m.observe(snapshot)
		return snapshot, ErrHSMUnavailable
	}
	snapshot.HSMAvailable = true
	if count > 0 {
		snapshot.Outcome = "stale_executing"
	}
	m.observe(snapshot)
	return snapshot, nil
}

func (m *HSMOperationalMonitor) observe(snapshot HSMOperationalSnapshot) {
	if m.observer != nil {
		m.observer.ObserveHSMOperationalSnapshot(snapshot)
	}
}

func (s *SQLHSMCeremonyStore) CountStaleExecuting(ctx context.Context, before time.Time) (int64, error) {
	if s == nil || s.db == nil || ctx == nil || before.IsZero() {
		return 0, ErrKeyLifecycleStoreUnavailable
	}
	var count int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM docufank_hsm_ceremonies
		WHERE state = $1 AND updated_at < $2`, string(HSMCeremonyExecuting), before.UTC()).Scan(&count)
	if err != nil {
		return 0, err
	}
	if count < 0 {
		return 0, errors.New("invalid stale ceremony count")
	}
	return count, nil
}

var _ HSMStaleCeremonyReader = (*SQLHSMCeremonyStore)(nil)
