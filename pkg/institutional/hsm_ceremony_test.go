package institutional

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type ceremonyVerifierStub struct{ err error }

func (v ceremonyVerifierStub) VerifyCeremonyApproval(context.Context, HSMKeyCeremony, HSMCeremonyApproval) error {
	return v.err
}

type ceremonyAuditStub struct {
	events []HSMCeremonyAuditEvent
	err    error
}

func (a *ceremonyAuditStub) AppendCeremonyEvent(_ context.Context, event HSMCeremonyAuditEvent) error {
	if a.err != nil {
		return a.err
	}
	a.events = append(a.events, event)
	return nil
}

type ceremonyExecutorStub struct {
	calls int
	err   error
}

func (e *ceremonyExecutorStub) ExecuteCeremony(context.Context, HSMKeyCeremony) error {
	e.calls++
	return e.err
}

func newCeremonyTest(t *testing.T) (*HSMCeremonyCoordinator, *MemoryHSMCeremonyStore, *ceremonyAuditStub, *ceremonyExecutorStub) {
	t.Helper()
	store := NewMemoryHSMCeremonyStore()
	audit := &ceremonyAuditStub{}
	executor := &ceremonyExecutorStub{}
	coordinator, err := NewHSMCeremonyCoordinator(store, ceremonyVerifierStub{}, audit, executor)
	if err != nil {
		t.Fatal(err)
	}
	coordinator.now = func() time.Time { return time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) }
	return coordinator, store, audit, executor
}

func createCeremony(t *testing.T, c *HSMCeremonyCoordinator) HSMKeyCeremony {
	t.Helper()
	ceremony, err := c.Create(context.Background(), HSMKeyCeremony{
		ID: "ceremony-01", ParticipantID: "bank-01", Kind: HSMCeremonyRotate,
		KeyID: "key-v2", PreviousKeyID: "key-v1", Algorithm: KeyAlgorithmBIP340,
		InitiatorID: "requester", ReasonCode: "scheduled_rotation", PolicyVersion: 1,
		RequiredRoles: []string{"key-custodian", "security-officer"},
		ExpiresAt:     c.now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	return ceremony
}

func approvalFor(c HSMKeyCeremony, who, role string, now time.Time) HSMCeremonyApproval {
	return HSMCeremonyApproval{ApproverID: who, Role: role, DigestHex: c.DigestHex,
		ApprovedAt: now, Signature: []byte("signed-approval")}
}

func TestHSMCeremonyRequiresDistinctRoleSeparatedApprovalsBeforeExecution(t *testing.T) {
	coordinator, _, audit, executor := newCeremonyTest(t)
	ceremony := createCeremony(t, coordinator)
	if err := coordinator.Execute(context.Background(), ceremony.ID); !errors.Is(err, ErrHSMCeremonyState) {
		t.Fatalf("execution before approvals must fail: %v", err)
	}
	if executor.calls != 0 {
		t.Fatal("executor ran before approval threshold")
	}
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "requester", "key-custodian", coordinator.now())); !errors.Is(err, ErrHSMCeremonyPolicy) {
		t.Fatalf("initiator cannot approve: %v", err)
	}
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "operator-a", "key-custodian", coordinator.now())); err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "operator-b", "key-custodian", coordinator.now())); !errors.Is(err, ErrHSMCeremonyReplay) {
		t.Fatalf("same role cannot satisfy two-person control: %v", err)
	}
	approved, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "operator-b", "security-officer", coordinator.now()))
	if err != nil || approved.State != HSMCeremonyApproved {
		t.Fatalf("threshold approval failed: state=%s err=%v", approved.State, err)
	}
	if err := coordinator.Execute(context.Background(), ceremony.ID); err != nil {
		t.Fatal(err)
	}
	final, err := coordinator.store.Load(context.Background(), ceremony.ID)
	if err != nil || final.State != HSMCeremonyCompleted || executor.calls != 1 {
		t.Fatalf("ceremony did not complete exactly once: state=%s calls=%d err=%v", final.State, executor.calls, err)
	}
	if len(audit.events) != 6 {
		t.Fatalf("expected create, three approval submissions, start and completion audit; got %d", len(audit.events))
	}
	if err := coordinator.Execute(context.Background(), ceremony.ID); !errors.Is(err, ErrHSMCeremonyState) {
		t.Fatalf("completed ceremony replay must fail: %v", err)
	}
}

func TestHSMCeremonyBindsApprovalsToDigestAndVerifier(t *testing.T) {
	coordinator, _, _, executor := newCeremonyTest(t)
	ceremony := createCeremony(t, coordinator)
	bad := approvalFor(ceremony, "operator-a", "key-custodian", coordinator.now())
	bad.DigestHex = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, bad); !errors.Is(err, ErrHSMCeremonyPolicy) {
		t.Fatalf("wrong digest must fail: %v", err)
	}
	coordinator.verifier = ceremonyVerifierStub{err: errors.New("untrusted identity")}
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "operator-a", "key-custodian", coordinator.now())); !errors.Is(err, ErrHSMCeremonyPolicy) {
		t.Fatalf("verifier failure must fail closed: %v", err)
	}
	if executor.calls != 0 {
		t.Fatal("no execution expected")
	}
}

func TestHSMCeremonyAuditFailureBlocksCreationAndExecution(t *testing.T) {
	coordinator, _, audit, executor := newCeremonyTest(t)
	audit.err = errors.New("audit unavailable")
	if _, err := coordinator.Create(context.Background(), HSMKeyCeremony{
		ID: "ceremony-01", ParticipantID: "bank-01", Kind: HSMCeremonyRevoke,
		KeyID: "key-v1", Algorithm: KeyAlgorithmBIP340, InitiatorID: "requester",
		ReasonCode: "incident", PolicyVersion: 1, RequiredRoles: []string{"custodian", "security"},
		ExpiresAt: coordinator.now().Add(time.Hour),
	}); !errors.Is(err, ErrAuditUnavailable) {
		t.Fatalf("audit failure must block create: %v", err)
	}
	if executor.calls != 0 {
		t.Fatal("executor must not run")
	}
}

func TestHSMCeremonyExpiryAndDuplicateApproverRejected(t *testing.T) {
	coordinator, _, _, _ := newCeremonyTest(t)
	ceremony := createCeremony(t, coordinator)
	approval := approvalFor(ceremony, "operator-a", "key-custodian", coordinator.now())
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approval); err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "operator-a", "security-officer", coordinator.now())); !errors.Is(err, ErrHSMCeremonyReplay) {
		t.Fatalf("duplicate approver must fail: %v", err)
	}
	coordinator.now = func() time.Time { return time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC) }
	if _, err := coordinator.Approve(context.Background(), ceremony.ID, approvalFor(ceremony, "operator-b", "security-officer", coordinator.now())); !errors.Is(err, ErrHSMCeremonyState) {
		t.Fatalf("expired ceremony must fail: %v", err)
	}
}

func TestMemoryHSMCeremonyStoreConcurrentDuplicateRoleIsAtomic(t *testing.T) {
	coordinator, store, _, _ := newCeremonyTest(t)
	ceremony := createCeremony(t, coordinator)

	const attempts = 32
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	replays := 0
	unexpected := make([]error, 0)

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			approval := approvalFor(ceremony, fmt.Sprintf("operator-%02d", i), "key-custodian", coordinator.now())
			_, err := store.AddApproval(context.Background(), ceremony.ID, approval, coordinator.now())
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrHSMCeremonyReplay):
				replays++
			default:
				unexpected = append(unexpected, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if successes != 1 || replays != attempts-1 || len(unexpected) != 0 {
		t.Fatalf("concurrent same-role approvals: successes=%d replays=%d unexpected=%v", successes, replays, unexpected)
	}
	stored, err := store.Load(context.Background(), ceremony.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Approvals) != 1 || stored.Approvals[0].Role != "key-custodian" {
		t.Fatalf("store violated role uniqueness: %+v", stored.Approvals)
	}
}

func TestMemoryHSMCeremonyStoreConcurrentSameApproverIsAtomic(t *testing.T) {
	coordinator, store, _, _ := newCeremonyTest(t)
	ceremony := createCeremony(t, coordinator)

	roles := []string{"key-custodian", "security-officer"}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	replays := 0
	unexpected := make([]error, 0)

	for _, role := range roles {
		wg.Add(1)
		go func(role string) {
			defer wg.Done()
			<-start
			approval := approvalFor(ceremony, "same-operator", role, coordinator.now())
			_, err := store.AddApproval(context.Background(), ceremony.ID, approval, coordinator.now())
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrHSMCeremonyReplay):
				replays++
			default:
				unexpected = append(unexpected, err)
			}
		}(role)
	}
	close(start)
	wg.Wait()

	if successes != 1 || replays != 1 || len(unexpected) != 0 {
		t.Fatalf("concurrent same-approver submissions: successes=%d replays=%d unexpected=%v", successes, replays, unexpected)
	}
	stored, err := store.Load(context.Background(), ceremony.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Approvals) != 1 || stored.Approvals[0].ApproverID != "same-operator" {
		t.Fatalf("store violated approver uniqueness: %+v", stored.Approvals)
	}
}
