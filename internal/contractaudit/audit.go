package contractaudit

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"sync"
	"time"
)

var (
	ErrInvalidEntry = errors.New("contractaudit: invalid entry")
	ErrChainBroken  = errors.New("contractaudit: chain broken")
)

// Entry is one recorded contract call.
type Entry struct {
	Sequence  uint64
	PrevHash  [32]byte
	Timestamp time.Time
	Caller    string
	Function  string
	Args      []byte
	Result    []byte
	GasUsed   uint64
	Hash      [32]byte
}

// Log is a hash-chained contract audit log.
type Log struct {
	mu      sync.RWMutex
	entries []Entry
	now     func() time.Time
}

// New creates an empty Log.
func New() *Log {
	return &Log{now: time.Now}
}

// Append records a contract call and returns its sequence number.
func (l *Log) Append(caller, function string, args, result []byte, gasUsed uint64) (uint64, error) {
	if caller == "" || function == "" {
		return 0, ErrInvalidEntry
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	seq := uint64(len(l.entries))
	var prev [32]byte
	if seq > 0 {
		prev = l.entries[seq-1].Hash
	}
	e := Entry{
		Sequence:  seq,
		PrevHash:  prev,
		Timestamp: l.now().UTC(),
		Caller:    caller,
		Function:  function,
		Args:      append([]byte(nil), args...),
		Result:    append([]byte(nil), result...),
		GasUsed:   gasUsed,
	}
	e.Hash = computeHash(e)
	l.entries = append(l.entries, e)
	return seq, nil
}

// Verify walks the chain and checks every hash.
func (l *Log) Verify() error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var prev [32]byte
	for i := range l.entries {
		e := &l.entries[i]
		if e.Sequence != uint64(i) {
			return ErrChainBroken
		}
		if e.PrevHash != prev {
			return ErrChainBroken
		}
		if e.Hash != computeHash(*e) {
			return ErrChainBroken
		}
		prev = e.Hash
	}
	return nil
}

// Len returns the number of entries.
func (l *Log) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.entries)
}

// Entries returns a copy of all entries.
func (l *Log) Entries() []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Entry, len(l.entries))
	copy(out, l.entries)
	return out
}

func computeHash(e Entry) [32]byte {
	h := sha256.New()
	h.Write(e.PrevHash[:])
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], e.Sequence)
	h.Write(buf[:])
	binary.BigEndian.PutUint64(buf[:], uint64(e.Timestamp.UTC().UnixNano()))
	h.Write(buf[:])
	h.Write([]byte(e.Caller))
	h.Write([]byte{0})
	h.Write([]byte(e.Function))
	h.Write([]byte{0})
	h.Write(e.Args)
	h.Write([]byte{0})
	h.Write(e.Result)
	h.Write([]byte{0})
	binary.BigEndian.PutUint64(buf[:], e.GasUsed)
	h.Write(buf[:])
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}
