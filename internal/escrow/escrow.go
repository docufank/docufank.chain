package escrow

import (
"crypto/ed25519"
"crypto/sha256"
"errors"
"fmt"
"sync"
)

var (
ErrInvalidConfig = errors.New("escrow: invalid config")
ErrNotEnoughSigs = errors.New("escrow: not enough signatures")
ErrAlreadySigned = errors.New("escrow: already signed")
ErrNotAParty     = errors.New("escrow: signer is not a participant")
)

// Participant is one party in an escrow.
type Participant struct {
Name      string
PublicKey ed25519.PublicKey
}

// Config configures an escrow.
type Config struct {
Participants []Participant
Threshold    int
Description  string
}

// Escrow is an M-of-N multisig escrow.
type Escrow struct {
mu           sync.Mutex
participants map[string]ed25519.PublicKey // name -> pubkey
threshold    int
description  string
signers      map[string]bool
message      []byte
released     bool
}

// New creates a new escrow.
func New(cfg Config) (*Escrow, error) {
if len(cfg.Participants) < 2 {
return nil, fmt.Errorf("%w: need at least 2 participants", ErrInvalidConfig)
}
if cfg.Threshold < 2 || cfg.Threshold > len(cfg.Participants) {
return nil, fmt.Errorf("%w: threshold %d out of range", ErrInvalidConfig, cfg.Threshold)
}
m := make(map[string]ed25519.PublicKey, len(cfg.Participants))
for _, p := range cfg.Participants {
if p.Name == "" || len(p.PublicKey) != ed25519.PublicKeySize {
return nil, fmt.Errorf("%w: bad participant", ErrInvalidConfig)
}
if _, dup := m[p.Name]; dup {
return nil, fmt.Errorf("%w: duplicate participant %q", ErrInvalidConfig, p.Name)
}
m[p.Name] = p.PublicKey
}
return &Escrow{
participants: m,
threshold:    cfg.Threshold,
description:  cfg.Description,
signers:      make(map[string]bool),
}, nil
}

// SetMessage sets the message to be signed by all parties.
func (e *Escrow) SetMessage(msg []byte) error {
e.mu.Lock()
defer e.mu.Unlock()
if e.released {
return fmt.Errorf("%w: already released", ErrInvalidConfig)
}
e.message = append([]byte(nil), msg...)
return nil
}

// Sign adds a participant's signature.
func (e *Escrow) Sign(signer string, sig []byte) error {
e.mu.Lock()
defer e.mu.Unlock()
pk, ok := e.participants[signer]
if !ok {
return fmt.Errorf("%w: %s", ErrNotAParty, signer)
}
if e.signers[signer] {
return fmt.Errorf("%w: %s", ErrAlreadySigned, signer)
}
if len(e.message) == 0 {
return fmt.Errorf("%w: message not set", ErrInvalidConfig)
}
digest := sha256.Sum256(e.message)
if !ed25519.Verify(pk, digest[:], sig) {
return fmt.Errorf("%w: bad signature for %s", ErrInvalidConfig, signer)
}
e.signers[signer] = true
return nil
}

// Release reports whether threshold has been reached.
func (e *Escrow) Release() (bool, error) {
e.mu.Lock()
defer e.mu.Unlock()
if e.released {
return true, nil
}
if len(e.signers) < e.threshold {
return false, fmt.Errorf("%w: have %d, need %d", ErrNotEnoughSigs, len(e.signers), e.threshold)
}
e.released = true
return true, nil
}

// Status returns the current signer count and whether released.
func (e *Escrow) Status() (int, bool) {
e.mu.Lock()
defer e.mu.Unlock()
return len(e.signers), e.released
}

// ParticipantNames returns the sorted list of participant names.
func (e *Escrow) ParticipantNames() []string {
e.mu.Lock()
defer e.mu.Unlock()
out := make([]string, 0, len(e.participants))
for n := range e.participants {
out = append(out, n)
}
return out
}