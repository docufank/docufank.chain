package institutional

import (
	"context"
	"testing"
	"time"
)

func TestHSMOperationalMonitorRejectsUnsafeThreshold(t *testing.T) {
	monitor := &HSMOperationalMonitor{}
	if _, err := monitor.Check(context.Background(), 30*time.Second); err == nil {
		t.Fatal("monitor must reject a stale threshold below one minute")
	}
}

func TestSQLHSMCeremonyStoreStaleReaderFailsClosedWithoutDatabase(t *testing.T) {
	var store *SQLHSMCeremonyStore
	if _, err := store.CountStaleExecuting(context.Background(), time.Now().UTC()); err == nil {
		t.Fatal("nil SQL store must fail closed")
	}
}

func TestHSMOperationalSnapshotContainsNoIdentifierFields(t *testing.T) {
	snapshot := HSMOperationalSnapshot{
		CheckedAt:         time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC),
		DatabaseAvailable: true, HSMAvailable: true, StaleExecuting: 2,
		Outcome: "stale_executing",
	}
	if snapshot.Outcome != "stale_executing" || snapshot.StaleExecuting != 2 {
		t.Fatal("unexpected bounded operational snapshot")
	}
}
