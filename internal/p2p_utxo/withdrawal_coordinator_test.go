package p2p_utxo

import (
	"errors"
	"sync"
	"testing"
)

const custodyTestAddress = "df19ae828a3ae5cfa28ec9db63d9048fadd9fd1916f"

func newTestWithdrawalCoordinator(t *testing.T) *WithdrawalCoordinator {
	t.Helper()
	coordinator, err := NewWithdrawalCoordinator(NetworkID, 5_000_000_000, 2)
	if err != nil {
		t.Fatal(err)
	}
	return coordinator
}

func TestWithdrawalRequiresTwoDistinctApprovers(t *testing.T) {
	coordinator := newTestWithdrawalCoordinator(t)
	request, err := coordinator.Request("idem-001", custodyTestAddress, 100_000_000, "operator-requester")
	if err != nil {
		t.Fatal(err)
	}
	if request.Status != WithdrawalPending {
		t.Fatalf("initial status = %q", request.Status)
	}
	if _, err := coordinator.Approve(request.ID, "operator-requester"); !errors.Is(err, ErrWithdrawalUnauthorized) {
		t.Fatalf("requester approval error = %v", err)
	}
	first, err := coordinator.Approve(request.ID, "approver-a")
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != WithdrawalPending {
		t.Fatalf("status after one approval = %q", first.Status)
	}
	if _, err := coordinator.Approve(request.ID, "approver-a"); !errors.Is(err, ErrWithdrawalDuplicate) {
		t.Fatalf("duplicate approval error = %v", err)
	}
	second, err := coordinator.Approve(request.ID, "approver-b")
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != WithdrawalApproved || len(second.Approvals) != 2 {
		t.Fatalf("final approval state = %+v", second)
	}
	if _, err := coordinator.ReadyForSigning(request.ID); err != nil {
		t.Fatalf("approved request should pass policy gate: %v", err)
	}
}

func TestWithdrawalIdempotencyAndConflict(t *testing.T) {
	coordinator := newTestWithdrawalCoordinator(t)
	first, err := coordinator.Request("same-key", custodyTestAddress, 10, "requester-a")
	if err != nil {
		t.Fatal(err)
	}
	retry, err := coordinator.Request("same-key", custodyTestAddress, 10, "requester-a")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != retry.ID {
		t.Fatal("idempotent retry returned a different request")
	}
	if _, err := coordinator.Request("same-key", custodyTestAddress, 11, "requester-a"); !errors.Is(err, ErrWithdrawalConflict) {
		t.Fatalf("changed payload error = %v", err)
	}
	second, err := coordinator.Request("different-key", custodyTestAddress, 10, "requester-a")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatal("different idempotency keys must create distinct request IDs")
	}
}

func TestWithdrawalPauseBlocksNewRequestsAndApprovals(t *testing.T) {
	coordinator := newTestWithdrawalCoordinator(t)
	request, err := coordinator.Request("pause-key", custodyTestAddress, 100, "requester")
	if err != nil {
		t.Fatal(err)
	}
	coordinator.SetPaused(true)
	if _, err := coordinator.Request("new-key", custodyTestAddress, 100, "requester"); !errors.Is(err, ErrWithdrawalPaused) {
		t.Fatalf("request while paused error = %v", err)
	}
	if _, err := coordinator.Approve(request.ID, "approver-a"); !errors.Is(err, ErrWithdrawalPaused) {
		t.Fatalf("approval while paused error = %v", err)
	}
	if _, err := coordinator.ReadyForSigning(request.ID); !errors.Is(err, ErrWithdrawalPaused) {
		t.Fatalf("signing gate while paused error = %v", err)
	}
	coordinator.SetPaused(false)
	if _, err := coordinator.Approve(request.ID, "approver-a"); err != nil {
		t.Fatalf("approval after unpause failed: %v", err)
	}
}

func TestWithdrawalRejectAndLimits(t *testing.T) {
	coordinator := newTestWithdrawalCoordinator(t)
	if _, err := coordinator.Request("zero", custodyTestAddress, 0, "requester"); !errors.Is(err, ErrWithdrawalInvalid) {
		t.Fatalf("zero amount error = %v", err)
	}
	if _, err := coordinator.Request("too-large", custodyTestAddress, 5_000_000_001, "requester"); !errors.Is(err, ErrWithdrawalInvalid) {
		t.Fatalf("excess amount error = %v", err)
	}
	request, err := coordinator.Request("reject-key", custodyTestAddress, 1, "requester")
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := coordinator.Reject(request.ID, "risk-officer")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != WithdrawalRejected {
		t.Fatalf("status = %q, want rejected", rejected.Status)
	}
	if _, err := coordinator.ReadyForSigning(request.ID); !errors.Is(err, ErrWithdrawalNotReady) {
		t.Fatalf("rejected request signing error = %v", err)
	}
}

func TestWithdrawalConcurrentApprovalsAreSerialized(t *testing.T) {
	coordinator := newTestWithdrawalCoordinator(t)
	request, err := coordinator.Request("concurrent-key", custodyTestAddress, 100, "requester")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, actor := range []string{"approver-a", "approver-b", "approver-c", "approver-d"} {
		wg.Add(1)
		go func(actor string) {
			defer wg.Done()
			_, _ = coordinator.Approve(request.ID, actor)
		}(actor)
	}
	wg.Wait()
	result, ok := coordinator.Get(request.ID)
	if !ok {
		t.Fatal("request disappeared")
	}
	if result.Status != WithdrawalApproved || len(result.Approvals) != 2 {
		t.Fatalf("concurrent approval state = %+v", result)
	}
}
