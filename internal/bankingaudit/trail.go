package bankingaudit

import (
"crypto/ed25519"
"crypto/hmac"
"crypto/sha256"
"encoding/binary"
"errors"
"fmt"
"sync"
"time"
)

// Operation identifies the type of banking action recorded in the trail.
type Operation string

const (
OpTransfer Operation = "transfer"
OpGrant    Operation = "grant"
OpRevoke   Operation = "revoke"
OpRead     Operation = "read"
OpExport   Operation = "export"
OpOther    Operation = "other"
)

// Valid reports whether op is a known operation.
func (op Operation) Valid() bool {
switch op {
case OpTransfer, OpGrant, OpRevoke, OpRead, OpExport, OpOther:
return true
default:
return false
}
}

// Errors returned by the trail.
var (
ErrInvalidEntry = errors.New("bankingaudit: invalid audit entry")
ErrChainBroken  = errors.New("bankingaudit: hash chain broken")
ErrBadSignature = errors.New("bankingaudit: signature verification failed")
ErrReplay       = errors.New("bankingaudit: sequence not monotonic")
ErrEmptyTrail   = errors.New("bankingaudit: trail is empty")
)

// Entry is one record in the audit trail.
type Entry struct {
Sequence   uint64
PrevHash   [32]byte
Timestamp  time.Time
TenantRef  string
ActorRef   string
Operation  Operation
Payload    []byte
Hash       [32]byte
Ed25519Sig []byte
HMACSig    []byte
}

// Options configures a Trail.
type Options struct {
// Secret is used for HMAC-SHA256 signing. Must be at least 32 bytes.
Secret []byte
// PrivateKey is the Ed25519 private key used to sign entries.
PrivateKey ed25519.PrivateKey
// PublicKey is the Ed25519 public key used to verify entries.
// Defaults to PrivateKey.Public().(ed25519.PublicKey).
PublicKey ed25519.PublicKey
// MaxPayloadBytes bounds Payload size. Defaults to 4096.
MaxPayloadBytes int
// MaxRefBytes bounds TenantRef and ActorRef length. Defaults to 128.
MaxRefBytes int
// Now overrides the clock, for tests. Defaults to time.Now.
Now func() time.Time
}

// Trail is a tamper-evident, hybrid-signed append-only audit log.
// Trail is safe for concurrent use.
type Trail struct {
mu       sync.RWMutex
entries  []Entry
secret   []byte
privKey  ed25519.PrivateKey
pubKey   ed25519.PublicKey
maxPay   int
maxRef   int
now      func() time.Time
}

// New creates a new Trail.
func New(opts Options) (*Trail, error) {
if len(opts.Secret) < 32 {
return nil, fmt.Errorf("%w: secret must be at least 32 bytes", ErrInvalidEntry)
}
if len(opts.PrivateKey) != ed25519.PrivateKeySize {
return nil, fmt.Errorf("%w: invalid ed25519 private key", ErrInvalidEntry)
}
pub := opts.PublicKey
if pub == nil {
pub = opts.PrivateKey.Public().(ed25519.PublicKey)
}
if len(pub) != ed25519.PublicKeySize {
return nil, fmt.Errorf("%w: invalid ed25519 public key", ErrInvalidEntry)
}
maxPay := opts.MaxPayloadBytes
if maxPay <= 0 {
maxPay = 4096
}
maxRef := opts.MaxRefBytes
if maxRef <= 0 {
maxRef = 128
}
now := opts.Now
if now == nil {
now = time.Now
}
return &Trail{
secret:  append([]byte(nil), opts.Secret...),
privKey: append(ed25519.PrivateKey(nil), opts.PrivateKey...),
pubKey:  append(ed25519.PublicKey(nil), pub...),
maxPay:  maxPay,
maxRef:  maxRef,
now:     now,
}, nil
}

// Append adds a new entry to the trail and returns its sequence number.
func (t *Trail) Append(tenantRef, actorRef string, op Operation, payload []byte) (uint64, error) {
if !validRef(tenantRef, t.maxRef) || !validRef(actorRef, t.maxRef) {
return 0, fmt.Errorf("%w: tenant/actor refs must be 1..%d chars", ErrInvalidEntry, t.maxRef)
}
if !op.Valid() {
return 0, fmt.Errorf("%w: unknown operation %q", ErrInvalidEntry, op)
}
if len(payload) > t.maxPay {
return 0, fmt.Errorf("%w: payload too large (%d > %d)", ErrInvalidEntry, len(payload), t.maxPay)
}

t.mu.Lock()
defer t.mu.Unlock()

var prev [32]byte
seq := uint64(len(t.entries))
if seq > 0 {
prev = t.entries[seq-1].Hash
}

now := t.now().UTC()
e := Entry{
Sequence:  seq,
PrevHash:  prev,
Timestamp: now,
TenantRef: tenantRef,
ActorRef:  actorRef,
Operation: op,
Payload:   append([]byte(nil), payload...),
}
e.Hash = computeHash(e)

// Ed25519 signature over the hash.
e.Ed25519Sig = ed25519.Sign(t.privKey, e.Hash[:])

// HMAC-SHA256 signature over the hash (PQ placeholder).
mac := hmac.New(sha256.New, t.secret)
mac.Write(e.Hash[:])
e.HMACSig = mac.Sum(nil)

t.entries = append(t.entries, e)
return seq, nil
}

// Len returns the number of entries in the trail.
func (t *Trail) Len() int {
t.mu.RLock()
defer t.mu.RUnlock()
return len(t.entries)
}

// Entries returns a copy of all entries.
func (t *Trail) Entries() []Entry {
t.mu.RLock()
defer t.mu.RUnlock()
out := make([]Entry, len(t.entries))
copy(out, t.entries)
return out
}

// Verify walks the trail from genesis and checks every hash and
// signature. Returns nil if the trail is intact, or a wrapped error
// describing the first broken entry.
func (t *Trail) Verify() error {
t.mu.RLock()
defer t.mu.RUnlock()

if len(t.entries) == 0 {
return ErrEmptyTrail
}

var prev [32]byte
for i := range t.entries {
e := &t.entries[i]
if e.Sequence != uint64(i) {
return fmt.Errorf("%w at index %d: sequence %d", ErrChainBroken, i, e.Sequence)
}
if e.PrevHash != prev {
return fmt.Errorf("%w at index %d: prev hash mismatch", ErrChainBroken, i)
}
want := computeHash(*e)
if e.Hash != want {
return fmt.Errorf("%w at index %d: hash mismatch", ErrChainBroken, i)
}
if !ed25519.Verify(t.pubKey, e.Hash[:], e.Ed25519Sig) {
return fmt.Errorf("%w at index %d: ed25519", ErrBadSignature, i)
}
mac := hmac.New(sha256.New, t.secret)
mac.Write(e.Hash[:])
wantMAC := mac.Sum(nil)
if !hmac.Equal(e.HMACSig, wantMAC) {
return fmt.Errorf("%w at index %d: hmac", ErrBadSignature, i)
}
prev = e.Hash
}
return nil
}

func validRef(s string, max int) bool {
if len(s) == 0 || len(s) > max {
return false
}
for i := 0; i < len(s); i++ {
c := s[i]
if c < 0x20 || c == 0x7f {
return false
}
}
return true
}

func computeHash(e Entry) [32]byte {
h := sha256.New()
h.Write(e.PrevHash[:])
var seq [8]byte
binary.BigEndian.PutUint64(seq[:], e.Sequence)
h.Write(seq[:])
var ts [8]byte
binary.BigEndian.PutUint64(ts[:], uint64(e.Timestamp.UTC().UnixNano()))
h.Write(ts[:])
h.Write([]byte(e.TenantRef))
h.Write([]byte{0})
h.Write([]byte(e.ActorRef))
h.Write([]byte{0})
h.Write([]byte(e.Operation))
h.Write([]byte{0})
h.Write(e.Payload)
var out [32]byte
copy(out[:], h.Sum(nil))
return out
}