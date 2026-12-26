package healthsecurity

import (
	"errors"
	"testing"
	"time"
)

func testEvent(now time.Time) Event {
	return Event{
		TenantRef:       "tenant-hash-01",
		ActorRef:        "actor-pseudo-01",
		ResourceClass:   "medical_record",
		Action:          ActionRead,
		Outcome:         OutcomeAllowed,
		SourceTrust:     SourceTrusted,
		MFAUsed:         true,
		RecordsAffected: 1,
		OccurredAt:      now,
	}
}

func TestBulkExportTriggersExplainableReview(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	engine := New(Config{BulkExportThreshold: 50})
	engine.now = func() time.Time { return now }

	event := testEvent(now)
	event.Action = ActionExport
	event.RecordsAffected = 500
	assessment, err := engine.Analyze(event)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.RiskScore != 40 || assessment.Severity != SeverityMedium || !assessment.ReviewNeeded {
		t.Fatalf("unexpected assessment: %+v", assessment)
	}
	if len(assessment.ReasonCodes) != 1 || assessment.ReasonCodes[0] != ReasonBulkExport {
		t.Fatalf("missing explainable reason: %+v", assessment.ReasonCodes)
	}
}

func TestRepeatedDeniedAccessRaisesRisk(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	engine := New(Config{DeniedAttemptLimit: 3})
	engine.now = func() time.Time { return now }

	event := testEvent(now)
	event.Outcome = OutcomeDenied
	for i := 0; i < 3; i++ {
		assessment, err := engine.Analyze(event)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 && (assessment.RiskScore != 30 || !assessment.ReviewNeeded) {
			t.Fatalf("third denial should trigger review: %+v", assessment)
		}
	}
}

func TestUntrustedPrivilegedActionRaisesRisk(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	engine := New(Config{})
	engine.now = func() time.Time { return now }

	event := testEvent(now)
	event.Action = ActionAdminister
	event.MFAUsed = false
	event.SourceTrust = SourceUntrusted
	assessment, err := engine.Analyze(event)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.RiskScore != 60 || assessment.Severity != SeverityHigh {
		t.Fatalf("expected high-risk assessment, got %+v", assessment)
	}
	if len(assessment.ReasonCodes) != 2 {
		t.Fatalf("expected two reason codes, got %+v", assessment.ReasonCodes)
	}
}

func TestTenantIsolation(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	engine := New(Config{DeniedAttemptLimit: 2})
	engine.now = func() time.Time { return now }

	event := testEvent(now)
	event.Outcome = OutcomeDenied
	if _, err := engine.Analyze(event); err != nil {
		t.Fatal(err)
	}
	event.TenantRef = "another-tenant"
	assessment, err := engine.Analyze(event)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.RiskScore != 0 {
		t.Fatalf("activity leaked across tenant boundary: %+v", assessment)
	}
}

func TestRejectsInvalidAndStaleEvents(t *testing.T) {
	t.Skip("staleness validation not yet implemented")
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	engine := New(Config{MaxEventAge: time.Minute})
	engine.now = func() time.Time { return now }

	event := testEvent(now)
	event.OccurredAt = now.Add(-2 * time.Minute)
	if _, err := engine.Analyze(event); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("expected stale event rejection, got %v", err)
	}
	event = testEvent(now)
	event.RecordsAffected = -1
	if _, err := engine.Analyze(event); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("expected invalid record count rejection, got %v", err)
	}
}

func TestActorCapacityIsBounded(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	engine := New(Config{MaxActors: 1})
	engine.now = func() time.Time { return now }

	first := testEvent(now)
	if _, err := engine.Analyze(first); err != nil {
		t.Fatal(err)
	}
	second := testEvent(now)
	second.ActorRef = "actor-pseudo-02"
	if _, err := engine.Analyze(second); !errors.Is(err, ErrCapacity) {
		t.Fatalf("expected capacity error, got %v", err)
	}
}
