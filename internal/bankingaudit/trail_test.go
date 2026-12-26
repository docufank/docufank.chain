package bankingaudit

import (
"crypto/ed25519"
"crypto/rand"
"errors"
"testing"
"time"
)

func newTestTrail(t *testing.T) *Trail {
t.Helper()
pub, priv, err := ed25519.GenerateKey(rand.Reader)
if err != nil {
t.Fatal(err)
}
secret := make([]byte, 32)
if _, err := rand.Read(secret); err != nil {
t.Fatal(err)
}
tr, err := New(Options{
Secret:     secret,
PrivateKey: priv,
PublicKey:  pub,
Now:        func() time.Time { return time.Unix(1700000000, 0).UTC() },
})
if err != nil {
t.Fatal(err)
}
return tr
}

func TestNewRejectsShortSecret(t *testing.T) {
_, priv, _ := ed25519.GenerateKey(rand.Reader)
if _, err := New(Options{Secret: []byte("short"), PrivateKey: priv}); err == nil {
t.Fatal("expected error for short secret")
}
}

func TestAppendAndVerify(t *testing.T) {
tr := newTestTrail(t)
for i := 0; i < 5; i++ {
if _, err := tr.Append("tenant-a", "actor-1", OpTransfer, []byte("payload")); err != nil {
t.Fatalf("append %d: %v", i, err)
}
}
if tr.Len() != 5 {
t.Fatalf("len = %d, want 5", tr.Len())
}
if err := tr.Verify(); err != nil {
t.Fatalf("verify: %v", err)
}
}

func TestTamperDetection(t *testing.T) {
tr := newTestTrail(t)
for i := 0; i < 3; i++ {
if _, err := tr.Append("tenant-a", "actor-1", OpTransfer, []byte("payload")); err != nil {
t.Fatal(err)
}
}
// Tamper with an entry.
tr.mu.Lock()
tr.entries[1].Payload = []byte("evil")
tr.mu.Unlock()
err := tr.Verify()
if !errors.Is(err, ErrChainBroken) && !errors.Is(err, ErrBadSignature) {
t.Fatalf("expected chain/signature error, got %v", err)
}
}

func TestSignatureTamper(t *testing.T) {
tr := newTestTrail(t)
if _, err := tr.Append("tenant-a", "actor-1", OpGrant, nil); err != nil {
t.Fatal(err)
}
tr.mu.Lock()
tr.entries[0].Ed25519Sig[0] ^= 0xff
tr.mu.Unlock()
err := tr.Verify()
if !errors.Is(err, ErrBadSignature) {
t.Fatalf("expected bad signature, got %v", err)
}
}

func TestRejectsInvalidInput(t *testing.T) {
tr := newTestTrail(t)
if _, err := tr.Append("", "actor", OpTransfer, nil); err == nil {
t.Fatal("expected error for empty tenant")
}
if _, err := tr.Append("tenant", "actor", Operation("bogus"), nil); err == nil {
t.Fatal("expected error for unknown operation")
}
}

func TestConcurrentAppend(t *testing.T) {
tr := newTestTrail(t)
done := make(chan error, 10)
for i := 0; i < 10; i++ {
go func() {
_, err := tr.Append("tenant-a", "actor-1", OpRead, []byte("x"))
done <- err
}()
}
for i := 0; i < 10; i++ {
if err := <-done; err != nil {
t.Fatalf("concurrent append: %v", err)
}
}
if err := tr.Verify(); err != nil {
t.Fatalf("verify after concurrent: %v", err)
}
}