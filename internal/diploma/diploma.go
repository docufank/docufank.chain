package diploma

import (
"crypto/ed25519"
"crypto/sha256"
"errors"
"fmt"
"sync"
"time"

"github.com/docufank/docufank.chain/internal/bankingaudit"
)

// Errors returned by the registry.
var (
ErrInvalidRecord   = errors.New("diploma: invalid diploma record")
ErrDuplicate       = errors.New("diploma: diploma number already exists")
ErrNotFound        = errors.New("diploma: diploma not found")
ErrRevoked         = errors.New("diploma: diploma has been revoked")
ErrHashMismatch    = errors.New("diploma: document hash does not match")
ErrBadSignature    = errors.New("diploma: invalid institutional signature")
ErrInvalidFileHash = errors.New("diploma: invalid file hash")
)

// DiplomaRecord is one diploma entry in the registry.
type DiplomaRecord struct {
DiplomaID      string
Institution    string
GraduateRef    string
Program        string
GraduationYear int
DocumentHash   [32]byte
IssuedAt       time.Time
Revoked        bool
RevokeReason   string
RevokedAt      *time.Time
Signature      []byte
}

// Options configures a Registry.
type Options struct {
// Institution is the default institution code for this registry.
Institution string
// PrivateKey is the Ed25519 key used to sign records.
PrivateKey ed25519.PrivateKey
// PublicKey verifies signatures. Defaults to PrivateKey.Public().
PublicKey ed25519.PublicKey
// Audit is optional. When set, every Issue and Revoke is appended
// to this trail.
Audit *bankingaudit.Trail
// Now overrides the clock for tests.
Now func() time.Time
}

// Registry holds diploma records and supports issuance, revocation,
// and public verification.
type Registry struct {
mu          sync.RWMutex
records     map[string]*DiplomaRecord
institution string
privKey     ed25519.PrivateKey
pubKey      ed25519.PublicKey
audit       *bankingaudit.Trail
now         func() time.Time
}

// New creates a new diploma Registry.
func New(opts Options) (*Registry, error) {
if opts.Institution == "" {
return nil, fmt.Errorf("%w: institution is required", ErrInvalidRecord)
}
if len(opts.PrivateKey) != ed25519.PrivateKeySize {
return nil, fmt.Errorf("%w: invalid ed25519 private key", ErrInvalidRecord)
}
pub := opts.PublicKey
if pub == nil {
pub = opts.PrivateKey.Public().(ed25519.PublicKey)
}
if len(pub) != ed25519.PublicKeySize {
return nil, fmt.Errorf("%w: invalid ed25519 public key", ErrInvalidRecord)
}
now := opts.Now
if now == nil {
now = time.Now
}
return &Registry{
records:     make(map[string]*DiplomaRecord),
institution: opts.Institution,
privKey:     append(ed25519.PrivateKey(nil), opts.PrivateKey...),
pubKey:      append(ed25519.PublicKey(nil), pub...),
audit:       opts.Audit,
now:         now,
}, nil
}

// Issue registers a new diploma. documentHash must be the SHA-256 of
// the diploma file. The record is signed with the institution key.
func (r *Registry) Issue(rec DiplomaRecord) error {
if rec.DiplomaID == "" || rec.Institution == "" || rec.GraduateRef == "" {
return fmt.Errorf("%w: diploma_id, institution, and graduate_ref are required", ErrInvalidRecord)
}
if rec.Program == "" || rec.GraduationYear <= 0 {
return fmt.Errorf("%w: program and graduation_year are required", ErrInvalidRecord)
}
if rec.DocumentHash == ([32]byte{}) {
return fmt.Errorf("%w: document_hash is required", ErrInvalidRecord)
}

r.mu.Lock()
defer r.mu.Unlock()

if _, exists := r.records[rec.DiplomaID]; exists {
return fmt.Errorf("%w: %s", ErrDuplicate, rec.DiplomaID)
}

rec.IssuedAt = r.now().UTC()
rec.Revoked = false
rec.RevokeReason = ""
rec.RevokedAt = nil

// Sign the canonical record bytes.
signingBytes := recordSigningBytes(rec)
rec.Signature = ed25519.Sign(r.privKey, signingBytes)

r.records[rec.DiplomaID] = &rec

// Append to audit trail if configured.
if r.audit != nil {
payload := append([]byte(rec.DiplomaID), 0)
payload = append(payload, rec.DocumentHash[:]...)
if _, err := r.audit.Append(rec.Institution, rec.GraduateRef, bankingaudit.OpOther, payload); err != nil {
// Audit failure should not roll back a successful issuance;
// surface it as a warning-only condition is out of scope here.
return fmt.Errorf("diploma: audit append failed: %w", err)
}
}
return nil
}

// Get returns a copy of the record for the given diploma number.
func (r *Registry) Get(diplomaID string) (DiplomaRecord, error) {
r.mu.RLock()
defer r.mu.RUnlock()
rec, ok := r.records[diplomaID]
if !ok {
return DiplomaRecord{}, fmt.Errorf("%w: %s", ErrNotFound, diplomaID)
}
return *rec, nil
}

// Revoke marks a diploma as revoked. The record is kept so the audit
// trail remains intact.
func (r *Registry) Revoke(diplomaID, reason string) error {
if reason == "" {
return fmt.Errorf("%w: revoke reason is required", ErrInvalidRecord)
}
r.mu.Lock()
defer r.mu.Unlock()
rec, ok := r.records[diplomaID]
if !ok {
return fmt.Errorf("%w: %s", ErrNotFound, diplomaID)
}
if rec.Revoked {
return fmt.Errorf("%w: %s", ErrRevoked, diplomaID)
}
now := r.now().UTC()
rec.Revoked = true
rec.RevokeReason = reason
rec.RevokedAt = &now

if r.audit != nil {
payload := append([]byte(diplomaID), 0)
payload = append(payload, []byte(reason)...)
if _, err := r.audit.Append(rec.Institution, "revoker", bankingaudit.OpRevoke, payload); err != nil {
return fmt.Errorf("diploma: audit append failed: %w", err)
}
}
return nil
}

// VerifyByID returns the record and whether it is currently valid
// (issued and not revoked). The signature is verified before return.
func (r *Registry) VerifyByID(diplomaID string) (DiplomaRecord, bool, error) {
r.mu.RLock()
rec, ok := r.records[diplomaID]
if !ok {
r.mu.RUnlock()
return DiplomaRecord{}, false, fmt.Errorf("%w: %s", ErrNotFound, diplomaID)
}
copyRec := *rec
r.mu.RUnlock()

if !ed25519.Verify(r.pubKey, recordSigningBytes(copyRec), copyRec.Signature) {
return copyRec, false, ErrBadSignature
}
valid := !copyRec.Revoked
return copyRec, valid, nil
}

// VerifyByFile computes the SHA-256 of fileBytes, looks up the record,
// and checks that the hash matches. Returns the record and validity.
func (r *Registry) VerifyByFile(diplomaID string, fileBytes []byte) (DiplomaRecord, bool, error) {
if len(fileBytes) == 0 {
return DiplomaRecord{}, false, ErrInvalidFileHash
}
sum := sha256.Sum256(fileBytes)
rec, valid, err := r.VerifyByID(diplomaID)
if err != nil {
return rec, false, err
}
if rec.DocumentHash != sum {
return rec, false, ErrHashMismatch
}
return rec, valid, nil
}

// Len returns the number of records in the registry.
func (r *Registry) Len() int {
r.mu.RLock()
defer r.mu.RUnlock()
return len(r.records)
}

func recordSigningBytes(rec DiplomaRecord) []byte {
h := sha256.New()
h.Write([]byte(rec.DiplomaID))
h.Write([]byte{0})
h.Write([]byte(rec.Institution))
h.Write([]byte{0})
h.Write([]byte(rec.GraduateRef))
h.Write([]byte{0})
h.Write([]byte(rec.Program))
h.Write([]byte{0})
var year [8]byte
for i := 0; i < 8; i++ {
year[i] = byte(uint64(rec.GraduationYear) >> (8 * (7 - i)))
}
h.Write(year[:])
h.Write(rec.DocumentHash[:])
var ts [8]byte
tsVal := uint64(rec.IssuedAt.UTC().UnixNano())
for i := 0; i < 8; i++ {
ts[i] = byte(tsVal >> (8 * (7 - i)))
}
h.Write(ts[:])
return h.Sum(nil)
}