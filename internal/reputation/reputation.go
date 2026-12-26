package reputation

import (
	"errors"
	"math"
	"sync"
	"time"
)

var (
	ErrInvalidConfig = errors.New("reputation: invalid config")
	ErrUnknownPeer   = errors.New("reputation: unknown peer")
)

// Config configures a Tracker.
type Config struct {
	// InitialScore is the score for new peers. Default 50.
	InitialScore float64
	// MinScore is the lowest possible score. Default 0.
	MinScore float64
	// MaxScore is the highest possible score. Default 100.
	MaxScore float64
	// DecayHalfLife is the half-life for score decay toward InitialScore.
	// Default 24h.
	DecayHalfLife time.Duration
	// Now overrides the clock for tests.
	Now func() time.Time
}

// peerState holds a peer's score and last update time.
type peerState struct {
	score     float64
	updatedAt time.Time
}

// Tracker tracks peer reputation.
type Tracker struct {
	mu       sync.Mutex
	peers    map[string]*peerState
	initial  float64
	min      float64
	max      float64
	halfLife time.Duration
	now      func() time.Time
}

// New creates a Tracker.
func New(cfg Config) (*Tracker, error) {
	if cfg.InitialScore == 0 {
		cfg.InitialScore = 50
	}
	if cfg.MaxScore == 0 {
		cfg.MaxScore = 100
	}
	if cfg.MaxScore <= cfg.MinScore {
		return nil, ErrInvalidConfig
	}
	if cfg.DecayHalfLife <= 0 {
		cfg.DecayHalfLife = 24 * time.Hour
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Tracker{
		peers:    make(map[string]*peerState),
		initial:  cfg.InitialScore,
		min:      cfg.MinScore,
		max:      cfg.MaxScore,
		halfLife: cfg.DecayHalfLife,
		now:      cfg.Now,
	}, nil
}

func (t *Tracker) decayedScore(ps *peerState, now time.Time) float64 {
	if ps == nil {
		return t.initial
	}
	elapsed := now.Sub(ps.updatedAt)
	if elapsed <= 0 {
		return ps.score
	}
	// Exponential decay toward initial score.
	factor := math.Pow(0.5, float64(elapsed)/float64(t.halfLife))
	return t.initial + (ps.score-t.initial)*factor
}

// Score returns the current (decayed) score for a peer.
func (t *Tracker) Score(peer string) float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	ps, ok := t.peers[peer]
	if !ok {
		return t.initial
	}
	return t.decayedScore(ps, now)
}

// Report adjusts a peer's score by delta. Positive delta rewards,
// negative penalizes. Returns the new score.
func (t *Tracker) Report(peer string, delta float64) float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	ps, ok := t.peers[peer]
	if !ok {
		ps = &peerState{score: t.initial, updatedAt: now}
		t.peers[peer] = ps
	} else {
		ps.score = t.decayedScore(ps, now)
	}
	ps.score += delta
	if ps.score > t.max {
		ps.score = t.max
	}
	if ps.score < t.min {
		ps.score = t.min
	}
	ps.updatedAt = now
	return ps.score
}

// Top returns the n peers with the highest current scores.
func (t *Tracker) Top(n int) []PeerScore {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	out := make([]PeerScore, 0, len(t.peers))
	for p, ps := range t.peers {
		out = append(out, PeerScore{Peer: p, Score: t.decayedScore(ps, now)})
	}
	// Simple selection sort for small n.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Score > out[i].Score {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	if n > 0 && n < len(out) {
		out = out[:n]
	}
	return out
}

// PeerScore is a peer with its current score.
type PeerScore struct {
	Peer  string
	Score float64
}
