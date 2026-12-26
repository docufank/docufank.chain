// Package quantumdefense provides defensive, local peer-abuse controls.
// It does not attack remote systems or claim to implement quantum cryptography.
package quantumdefense

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

type ThreatClass string

const (
	ThreatMalformedMessage  ThreatClass = "malformed_message"
	ThreatInvalidSignature  ThreatClass = "invalid_signature"
	ThreatProtocolViolation ThreatClass = "protocol_violation"
	ThreatExcessiveRequests ThreatClass = "excessive_requests"
)

func (t ThreatClass) valid() bool {
	switch t {
	case ThreatMalformedMessage, ThreatInvalidSignature, ThreatProtocolViolation, ThreatExcessiveRequests:
		return true
	default:
		return false
	}
}

type Config struct {
	Window             time.Duration
	MaxEvents          int
	QuarantineDuration time.Duration
	MaxPeers           int
}

func (c Config) withDefaults() Config {
	if c.Window <= 0 {
		c.Window = time.Minute
	}
	if c.MaxEvents <= 0 {
		c.MaxEvents = 10
	}
	if c.QuarantineDuration <= 0 {
		c.QuarantineDuration = 15 * time.Minute
	}
	if c.MaxPeers <= 0 {
		c.MaxPeers = 4096
	}
	return c
}

type Event struct {
	Time     time.Time   `json:"time"`
	Peer     string      `json:"peer"`
	Threat   ThreatClass `json:"threat"`
	Count    int         `json:"count"`
	Decision string      `json:"decision"`
	Until    *time.Time  `json:"quarantined_until,omitempty"`
}

type Decision struct {
	Allowed bool       `json:"allowed"`
	Reason  string     `json:"reason"`
	Until   *time.Time `json:"quarantined_until,omitempty"`
}

type peerState struct {
	windowStart   time.Time
	count         int
	quarantineEnd time.Time
}

type Guard struct {
	mu     sync.Mutex
	config Config
	peers  map[string]peerState
	audit  io.Writer
	now    func() time.Time
}

func New(config Config, audit io.Writer) *Guard {
	return &Guard{
		config: config.withDefaults(),
		peers:  make(map[string]peerState),
		audit:  audit,
		now:    time.Now,
	}
}

// Observe records a defensive threat signal. The caller must enforce a denied
// decision by refusing or closing the connection; this package never changes
// host firewall rules or contacts remote systems.
func (g *Guard) Observe(peer string, threat ThreatClass) (Decision, error) {
	if g == nil {
		return Decision{}, errors.New("quantumdefense: nil guard")
	}
	peer = strings.TrimSpace(peer)
	if peer == "" || len(peer) > 256 {
		return Decision{}, errors.New("quantumdefense: peer identifier must be 1..256 bytes")
	}
	if !threat.valid() {
		return Decision{}, fmt.Errorf("quantumdefense: unsupported threat class %q", threat)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.now().UTC()
	g.prune(now)
	state, exists := g.peers[peer]
	if !exists {
		if len(g.peers) >= g.config.MaxPeers {
			return Decision{Allowed: false, Reason: "peer_capacity_reached"}, errors.New("quantumdefense: peer capacity reached")
		}
		state.windowStart = now
	}
	if state.quarantineEnd.After(now) {
		until := state.quarantineEnd
		if err := g.writeAudit(Event{Time: now, Peer: peer, Threat: threat, Count: state.count, Decision: "denied_quarantined", Until: &until}); err != nil {
			return Decision{Allowed: false, Reason: "quarantined", Until: &until}, err
		}
		return Decision{Allowed: false, Reason: "quarantined", Until: &until}, nil
	}
	if !now.Before(state.windowStart.Add(g.config.Window)) {
		state.windowStart = now
		state.count = 0
	}
	state.count++
	if state.count >= g.config.MaxEvents {
		state.quarantineEnd = now.Add(g.config.QuarantineDuration)
		until := state.quarantineEnd
		g.peers[peer] = state
		if err := g.writeAudit(Event{Time: now, Peer: peer, Threat: threat, Count: state.count, Decision: "quarantined", Until: &until}); err != nil {
			return Decision{Allowed: false, Reason: "quarantined", Until: &until}, err
		}
		return Decision{Allowed: false, Reason: "quarantined", Until: &until}, nil
	}
	g.peers[peer] = state
	if err := g.writeAudit(Event{Time: now, Peer: peer, Threat: threat, Count: state.count, Decision: "observed"}); err != nil {
		return Decision{Allowed: true, Reason: "observed"}, err
	}
	return Decision{Allowed: true, Reason: "observed"}, nil
}

func (g *Guard) IsQuarantined(peer string) (bool, time.Time) {
	if g == nil {
		return false, time.Time{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now().UTC()
	state, ok := g.peers[strings.TrimSpace(peer)]
	if !ok || !state.quarantineEnd.After(now) {
		return false, time.Time{}
	}
	return true, state.quarantineEnd
}

// Release removes a peer from local quarantine. Restrict this operation to an
// authorized administrative workflow after reviewing the audit trail.
func (g *Guard) Release(peer string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	peer = strings.TrimSpace(peer)
	if _, ok := g.peers[peer]; !ok {
		return false
	}
	delete(g.peers, peer)
	return true
}

func (g *Guard) prune(now time.Time) {
	for peer, state := range g.peers {
		windowExpired := !state.windowStart.Add(g.config.Window).After(now)
		quarantineExpired := state.quarantineEnd.IsZero() || !state.quarantineEnd.After(now)
		if windowExpired && quarantineExpired {
			delete(g.peers, peer)
		}
	}
}

func (g *Guard) writeAudit(event Event) error {
	if g.audit == nil {
		return nil
	}
	if err := json.NewEncoder(g.audit).Encode(event); err != nil {
		return fmt.Errorf("quantumdefense: write audit event: %w", err)
	}
	return nil
}
