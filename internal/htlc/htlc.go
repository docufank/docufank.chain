package htlc

import (
"crypto/sha256"
"errors"
"fmt"
"sync"
"time"
)

var (
ErrInvalidConfig = errors.New("htlc: invalid config")
ErrTimeout       = errors.New("htlc: timeout exceeded")
ErrBadPreimage   = errors.New("htlc: preimage does not match hash")
ErrAlreadyClosed = errors.New("htlc: contract already closed")
)

// State is the contract lifecycle state.
type State string

const (
StateOpen      State = "open"
StateClaimed   State = "claimed"
StateRefunded  State = "refunded"
)

// Contract is a hash time-locked contract.
type Contract struct {
mu          sync.Mutex
Hash        [32]byte
Sender      string
Recipient   string
Amount      uint64
Timeout     time.Time
State       State
now         func() time.Time
}

// New creates a new HTLC.
func New(sender, recipient string, amount uint64, hash [32]byte, timeout time.Time, now func() time.Time) (*Contract, error) {
if sender == "" || recipient == "" {
return nil, fmt.Errorf("%w: sender/recipient required", ErrInvalidConfig)
}
if amount == 0 {
return nil, fmt.Errorf("%w: amount must be positive", ErrInvalidConfig)
}
if hash == ([32]byte{}) {
return nil, fmt.Errorf("%w: hash required", ErrInvalidConfig)
}
if timeout.IsZero() {
return nil, fmt.Errorf("%w: timeout required", ErrInvalidConfig)
}
if now == nil {
now = time.Now
}
return &Contract{
Hash:      hash,
Sender:    sender,
Recipient: recipient,
Amount:    amount,
Timeout:   timeout,
State:     StateOpen,
now:       now,
}, nil
}

// Claim reveals the preimage and releases funds to the recipient.
// Must be called before timeout.
func (c *Contract) Claim(preimage []byte) error {
c.mu.Lock()
defer c.mu.Unlock()
if c.State != StateOpen {
return fmt.Errorf("%w: state=%s", ErrAlreadyClosed, c.State)
}
if !c.now().Before(c.Timeout) {
return fmt.Errorf("%w: now=%s timeout=%s", ErrTimeout, c.now().UTC(), c.Timeout.UTC())
}
if sha256.Sum256(preimage) != c.Hash {
return ErrBadPreimage
}
c.State = StateClaimed
return nil
}

// Refund returns funds to the sender after timeout.
func (c *Contract) Refund() error {
c.mu.Lock()
defer c.mu.Unlock()
if c.State != StateOpen {
return fmt.Errorf("%w: state=%s", ErrAlreadyClosed, c.State)
}
if c.now().Before(c.Timeout) {
return fmt.Errorf("%w: now=%s timeout=%s", ErrInvalidConfig, c.now().UTC(), c.Timeout.UTC())
}
c.State = StateRefunded
return nil
}

// Status returns the current state.
func (c *Contract) Status() State {
c.mu.Lock()
defer c.mu.Unlock()
return c.State
}