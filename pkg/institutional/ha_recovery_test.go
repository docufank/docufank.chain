package institutional

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"
)

type haTestSigner struct{ key ed25519.PrivateKey }

func (s haTestSigner) PublicKey() ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), s.key.Public().(ed25519.PublicKey)...)
}

func (s haTestSigner) SignAudit(ctx context.Context, message []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ed25519.Sign(s.key, message), nil
}

type testRecoveryComponent struct {
	name string
	data []byte
}

func (c testRecoveryComponent) Name() string { return c.name }
func (c testRecoveryComponent) Snapshot(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]byte(nil), c.data...), nil
}
func (c testRecoveryComponent) ValidateSnapshot(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if string(data) != string(c.data) {
		return ErrRecoverySnapshotInvalid
	}
	return nil
}

type testSnapshotBarrier struct {
	released bool
}

func (b *testSnapshotBarrier) Quiesce(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return func() { b.released = true }, nil
}

func TestHALeaseFencingRejectsStaleNode(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryHAStore()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	controller, err := NewHAController(store, store)
	if err != nil {
		t.Fatal(err)
	}
	first, err := controller.Acquire(ctx, "payments", "node-a", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := controller.Acquire(ctx, "payments", "node-b", time.Second); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("expected held lease, got %v", err)
	}
	duplicate, err := controller.Execute(ctx, first, "payment-1", []byte("digest-a"))
	if err != nil || duplicate {
		t.Fatalf("first operation duplicate=%v err=%v", duplicate, err)
	}
	duplicate, err = controller.Execute(ctx, first, "payment-1", []byte("digest-a"))
	if err != nil || !duplicate {
		t.Fatalf("repeat operation duplicate=%v err=%v", duplicate, err)
	}
	if _, err := controller.Execute(ctx, first, "payment-1", []byte("different")); !errors.Is(err, ErrFencedOperationConflict) {
		t.Fatalf("expected operation conflict, got %v", err)
	}

	now = now.Add(2 * time.Second)
	second, err := controller.Acquire(ctx, "payments", "node-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if second.Token <= first.Token {
		t.Fatalf("fencing token did not increase: old=%d new=%d", first.Token, second.Token)
	}
	if _, err := controller.Execute(ctx, first, "payment-2", []byte("digest-b")); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale node should fail preflight, got %v", err)
	}
	if _, err := store.ApplyFenced(ctx, first, "payment-3", []byte("digest-c")); !errors.Is(err, ErrFencingTokenRejected) {
		t.Fatalf("stale token should be rejected atomically by operation store, got %v", err)
	}
	if err := controller.Release(ctx, second); err != nil {
		t.Fatal(err)
	}
}

func TestHALeaseRenewalAndIsolation(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryHAStore()
	first, err := store.Acquire(ctx, "bi-fast", "node-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Acquire(ctx, "bi-rtgs", "node-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := store.Renew(ctx, first, 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.Token != first.Token {
		t.Fatal("renewal must not rotate fencing token")
	}
	if err := store.Validate(ctx, other); err != nil {
		t.Fatalf("independent rail lease invalid: %v", err)
	}
}

func TestCoordinatedBackupVerifyAndRejectTampering(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := haTestSigner{key: privateKey}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	components := []RecoveryComponent{
		testRecoveryComponent{name: "idempotency", data: []byte("idempotency-state-v1")},
		testRecoveryComponent{name: "audit", data: []byte("audit-state-v1")},
	}
	barrier := &testSnapshotBarrier{}
	backup, err := CreateCoordinatedBackup(context.Background(), barrier, components, signer, key)
	if err != nil {
		t.Fatal(err)
	}
	if !barrier.released {
		t.Fatal("snapshot barrier was not released")
	}
	verified, err := VerifyCoordinatedBackup(context.Background(), backup, key, publicKey, components)
	if err != nil {
		t.Fatal(err)
	}
	if got := verified.ComponentNames(); len(got) != 2 || got[0] != "audit" || got[1] != "idempotency" {
		t.Fatalf("unexpected component order: %v", got)
	}
	data, ok := verified.Component("audit")
	if !ok || string(data) != "audit-state-v1" {
		t.Fatalf("unexpected recovered audit data: %q", data)
	}
	data[0] ^= 1
	again, _ := verified.Component("audit")
	if string(again) != "audit-state-v1" {
		t.Fatal("component accessor exposed mutable internal bytes")
	}

	tampered := append([]byte(nil), backup...)
	tampered[len(tampered)/2] ^= 1
	if _, err := VerifyCoordinatedBackup(context.Background(), tampered, key, publicKey, components); !errors.Is(err, ErrRecoverySnapshotInvalid) {
		t.Fatalf("expected tamper rejection, got %v", err)
	}
	wrongKey := append([]byte(nil), key...)
	wrongKey[0] ^= 1
	if _, err := VerifyCoordinatedBackup(context.Background(), backup, wrongKey, publicKey, components); !errors.Is(err, ErrRecoverySnapshotInvalid) {
		t.Fatalf("expected wrong key rejection, got %v", err)
	}
	wrongComponentSet := []RecoveryComponent{components[0]}
	if _, err := VerifyCoordinatedBackup(context.Background(), backup, key, publicKey, wrongComponentSet); !errors.Is(err, ErrRecoverySnapshotInvalid) {
		t.Fatalf("expected component-set mismatch, got %v", err)
	}
}

func TestCoordinatedBackupRequiresBarrierAndUniqueComponents(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	component := testRecoveryComponent{name: "audit", data: []byte("data")}
	if _, err := CreateCoordinatedBackup(context.Background(), &testSnapshotBarrier{}, []RecoveryComponent{component, component}, haTestSigner{key: privateKey}, key); !errors.Is(err, ErrRecoverySnapshotInvalid) {
		t.Fatalf("expected duplicate component rejection, got %v", err)
	}
}

func TestBuiltInRecoveryComponentAdapters(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auditPath := t.TempDir() + "/audit.jsonl"
	audit, err := OpenAuditLog(auditPath, haTestSigner{key: privateKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := audit.Append(context.Background(), auditTestEvent("request-ha")); err != nil {
		t.Fatal(err)
	}
	auditComponent := AuditLogRecoveryComponent{ID: "audit", Log: audit}
	auditData, err := auditComponent.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := auditComponent.ValidateSnapshot(context.Background(), auditData); err != nil {
		t.Fatal(err)
	}
	auditData[len(auditData)-2] ^= 1
	if err := auditComponent.ValidateSnapshot(context.Background(), auditData); !errors.Is(err, ErrAuditLogCorrupt) {
		t.Fatalf("expected audit corruption rejection, got %v", err)
	}

	storePath := t.TempDir() + "/idempotency.json"
	store, err := OpenDurableIdempotencyStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	record := IdempotencyRecord{
		ParticipantID: "bank-a", IdempotencyKey: "payment-1",
		DigestHex: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Rail:      RailBIFAST,
		Status:    StatusUnknown,
	}
	if _, _, err := store.Reserve(record); err != nil {
		t.Fatal(err)
	}
	component := IdempotencyRecoveryComponent{ID: "idempotency", Store: store}
	snapshot, err := component.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := component.ValidateSnapshot(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot[len(snapshot)-2] ^= 1
	if err := component.ValidateSnapshot(context.Background(), snapshot); !errors.Is(err, ErrRecoverySnapshotInvalid) {
		t.Fatalf("expected idempotency snapshot tamper rejection, got %v", err)
	}
	if len(publicKey) != ed25519.PublicKeySize {
		t.Fatal("invalid test key")
	}
}

func TestCoordinatedBackupReleasesBarrierOnSnapshotFailure(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	barrier := &testSnapshotBarrier{}
	bad := testRecoveryComponent{name: "empty", data: nil}
	if _, err := CreateCoordinatedBackup(context.Background(), barrier, []RecoveryComponent{bad}, haTestSigner{key: privateKey}, key); !errors.Is(err, ErrRecoverySnapshotInvalid) {
		t.Fatalf("expected invalid component snapshot, got %v", err)
	}
	if !barrier.released {
		t.Fatal("snapshot barrier was not released after failure")
	}
}
