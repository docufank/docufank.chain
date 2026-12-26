package proofofexistence

import (
"crypto/ed25519"
"crypto/rand"
"testing"
"time"
)

func TestAnchorAndVerify(t *testing.T) {
pub, priv, _ := ed25519.GenerateKey(rand.Reader)
iss, err := NewIssuer("issuer-1", priv)
if err != nil {
t.Fatal(err)
}
iss.now = func() time.Time { return time.Unix(1700000000, 0).UTC() }
doc := []byte("important document")
c, err := iss.Anchor(doc)
if err != nil {
t.Fatalf("anchor: %v", err)
}
if err := VerifyDocument(c, doc, pub); err != nil {
t.Fatalf("verify doc: %v", err)
}
}

func TestVerifyRejectsWrongDocument(t *testing.T) {
pub, priv, _ := ed25519.GenerateKey(rand.Reader)
iss, _ := NewIssuer("issuer-1", priv)
c, _ := iss.Anchor([]byte("doc"))
if err := VerifyDocument(c, []byte("other"), pub); err == nil {
t.Fatal("expected error")
}
}

func TestVerifyRejectsBadSignature(t *testing.T) {
pub, priv, _ := ed25519.GenerateKey(rand.Reader)
iss, _ := NewIssuer("issuer-1", priv)
c, _ := iss.Anchor([]byte("doc"))
c.Signature[0] ^= 0xff
if err := Verify(c, pub); err == nil {
t.Fatal("expected error")
}
}