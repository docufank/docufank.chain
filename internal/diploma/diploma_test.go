package diploma

import (
"crypto/ed25519"
"crypto/rand"
"crypto/sha256"
"errors"
"testing"
"time"
)

func newTestRegistry(t *testing.T) *Registry {
t.Helper()
pub, priv, err := ed25519.GenerateKey(rand.Reader)
if err != nil {
t.Fatal(err)
}
reg, err := New(Options{
Institution: "univ-test",
PrivateKey:  priv,
PublicKey:   pub,
Now:         func() time.Time { return time.Unix(1700000000, 0).UTC() },
})
if err != nil {
t.Fatal(err)
}
return reg
}

func sampleRecord() DiplomaRecord {
doc := []byte("synthetic diploma pdf content")
return DiplomaRecord{
DiplomaID:      "DIP-2026-0001",
Institution:    "univ-test",
GraduateRef:    "grad-pseudo-01",
Program:        "Computer Science",
GraduationYear: 2026,
DocumentHash:   sha256.Sum256(doc),
}
}

func TestIssueAndVerifyByID(t *testing.T) {
reg := newTestRegistry(t)
if err := reg.Issue(sampleRecord()); err != nil {
t.Fatalf("issue: %v", err)
}
rec, valid, err := reg.VerifyByID("DIP-2026-0001")
if err != nil {
t.Fatalf("verify: %v", err)
}
if !valid {
t.Fatal("expected valid")
}
if rec.Program != "Computer Science" {
t.Fatalf("program = %q", rec.Program)
}
}

func TestVerifyByFile(t *testing.T) {
reg := newTestRegistry(t)
doc := []byte("synthetic diploma pdf content")
if err := reg.Issue(sampleRecord()); err != nil {
t.Fatal(err)
}
rec, valid, err := reg.VerifyByFile("DIP-2026-0001", doc)
if err != nil {
t.Fatalf("verify file: %v", err)
}
if !valid || rec.DiplomaID != "DIP-2026-0001" {
t.Fatalf("unexpected: %+v valid=%v", rec, valid)
}
}

func TestVerifyByFileRejectsTampered(t *testing.T) {
reg := newTestRegistry(t)
doc := []byte("synthetic diploma pdf content")
if err := reg.Issue(sampleRecord()); err != nil {
t.Fatal(err)
}
tampered := append([]byte(nil), doc...)
tampered[0] ^= 0xff
_, _, err := reg.VerifyByFile("DIP-2026-0001", tampered)
if !errors.Is(err, ErrHashMismatch) {
t.Fatalf("expected hash mismatch, got %v", err)
}
}

func TestRevokeAndVerify(t *testing.T) {
reg := newTestRegistry(t)
if err := reg.Issue(sampleRecord()); err != nil {
t.Fatal(err)
}
if err := reg.Revoke("DIP-2026-0001", "issued in error"); err != nil {
t.Fatalf("revoke: %v", err)
}
rec, valid, err := reg.VerifyByID("DIP-2026-0001")
if err != nil {
t.Fatalf("verify after revoke: %v", err)
}
if valid {
t.Fatal("expected invalid after revoke")
}
if !rec.Revoked || rec.RevokeReason != "issued in error" {
t.Fatalf("unexpected revoke state: %+v", rec)
}
}

func TestDuplicateRejected(t *testing.T) {
reg := newTestRegistry(t)
if err := reg.Issue(sampleRecord()); err != nil {
t.Fatal(err)
}
if err := reg.Issue(sampleRecord()); !errors.Is(err, ErrDuplicate) {
t.Fatalf("expected duplicate, got %v", err)
}
}

func TestSignatureTamperDetected(t *testing.T) {
reg := newTestRegistry(t)
if err := reg.Issue(sampleRecord()); err != nil {
t.Fatal(err)
}
reg.mu.Lock()
reg.records["DIP-2026-0001"].Signature[0] ^= 0xff
reg.mu.Unlock()
_, _, err := reg.VerifyByID("DIP-2026-0001")
if !errors.Is(err, ErrBadSignature) {
t.Fatalf("expected bad signature, got %v", err)
}
}

func TestNotFound(t *testing.T) {
reg := newTestRegistry(t)
if _, _, err := reg.VerifyByID("DIP-NOPE"); !errors.Is(err, ErrNotFound) {
t.Fatalf("expected not found, got %v", err)
}
}