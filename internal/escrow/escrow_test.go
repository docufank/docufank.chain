package escrow

import (
"crypto/ed25519"
"crypto/rand"
"crypto/sha256"
"testing"
)

func newEscrow(t *testing.T) (*Escrow, map[string]ed25519.PrivateKey) {
t.Helper()
privs := map[string]ed25519.PrivateKey{}
var parts []Participant
for _, name := range []string{"alice", "bob", "carol"} {
pub, priv, err := ed25519.GenerateKey(rand.Reader)
if err != nil {
t.Fatal(err)
}
privs[name] = priv
parts = append(parts, Participant{Name: name, PublicKey: pub})
}
e, err := New(Config{Participants: parts, Threshold: 2, Description: "test escrow"})
if err != nil {
t.Fatal(err)
}
return e, privs
}

func TestReleaseAfterThreshold(t *testing.T) {
e, privs := newEscrow(t)
msg := []byte("release funds")
if err := e.SetMessage(msg); err != nil {
t.Fatal(err)
}
digest := sha256.Sum256(msg)
for _, name := range []string{"alice", "bob"} {
sig := ed25519.Sign(privs[name], digest[:])
if err := e.Sign(name, sig); err != nil {
t.Fatalf("sign %s: %v", name, err)
}
}
ok, err := e.Release()
if err != nil || !ok {
t.Fatalf("release: ok=%v err=%v", ok, err)
}
}

func TestRejectsDuplicateSigner(t *testing.T) {
e, privs := newEscrow(t)
msg := []byte("x")
e.SetMessage(msg)
digest := sha256.Sum256(msg)
sig := ed25519.Sign(privs["alice"], digest[:])
if err := e.Sign("alice", sig); err != nil {
t.Fatal(err)
}
if err := e.Sign("alice", sig); err == nil {
t.Fatal("expected duplicate error")
}
}

func TestRejectsNonParticipant(t *testing.T) {
e, privs := newEscrow(t)
_ = privs
e.SetMessage([]byte("x"))
sig := make([]byte, ed25519.SignatureSize)
if err := e.Sign("mallory", sig); err == nil {
t.Fatal("expected not-a-party error")
}
}