package p2p_utxo

import (
	"errors"
	"sync"
	"time"
)

const (
	maxConnectionsPerIP = 4
	messageBurst        = 120
	messageRefillPerSec = 2.0
	failureBanThreshold = 3
	peerBanDuration     = 5 * time.Minute
	maxTrackedIPs       = 4096
)

type guardedIP struct {
	active      int
	failures    int
	bannedUntil time.Time
	tokens      float64
	lastRefill  time.Time
	lastSeen    time.Time
	anomaly     trafficAnomaly
}

type peerGuard struct {
	mu       sync.Mutex
	ips      map[string]*guardedIP
	active   int
	maxPeers int
	now      func() time.Time
}

func newPeerGuard(maxPeers int) *peerGuard {
	return &peerGuard{ips: make(map[string]*guardedIP), maxPeers: maxPeers, now: time.Now}
}

func (g *peerGuard) entry(ip string) *guardedIP {
	now := g.now()
	state := g.ips[ip]
	if state == nil {
		// Bound memory use from unique source IPs. Only idle, expired entries
		// are eligible for eviction; active peers are never evicted.
		if len(g.ips) >= maxTrackedIPs {
			for candidateIP, candidate := range g.ips {
				if candidate.active == 0 && !now.Before(candidate.bannedUntil) &&
					now.Sub(candidate.lastSeen) > 10*time.Minute {
					delete(g.ips, candidateIP)
				}
			}
		}
		if len(g.ips) >= maxTrackedIPs {
			return nil
		}
		state = &guardedIP{tokens: messageBurst, lastRefill: now}
		g.ips[ip] = state
	}
	state.lastSeen = now
	return state
}

func (g *peerGuard) acquire(ip string) error {
	if ip == "" {
		return errors.New("peer IP address is empty")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	state := g.entry(ip)
	if state == nil {
		return errors.New("peer guard tracking capacity reached")
	}
	if now.Before(state.bannedUntil) {
		return errors.New("peer IP is temporarily banned")
	}
	if state.active >= maxConnectionsPerIP {
		return errors.New("peer IP connection quota exceeded")
	}
	if g.active >= g.maxPeers {
		return errors.New("global peer connection quota exceeded")
	}
	state.active++
	g.active++
	return nil
}

func (g *peerGuard) release(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.ips[ip]
	if state == nil || state.active == 0 {
		return
	}
	state.active--
	g.active--
	if state.active == 0 && state.failures == 0 && !g.now().Before(state.bannedUntil) {
		delete(g.ips, ip)
	}
}

// allowMessage applies a per-IP token bucket. It is a transport abuse control,
// not a consensus or transaction-validity rule.
func (g *peerGuard) allowMessage(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	state := g.entry(ip)
	if state == nil || now.Before(state.bannedUntil) {
		return false
	}
	elapsed := now.Sub(state.lastRefill).Seconds()
	if elapsed > 0 {
		state.tokens += elapsed * messageRefillPerSec
		if state.tokens > messageBurst {
			state.tokens = messageBurst
		}
		state.lastRefill = now
	}
	if state.tokens < 1 {
		return false
	}
	state.tokens--
	return true
}

func (g *peerGuard) recordFailure(ip string) {
	if ip == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.entry(ip)
	if state == nil {
		return
	}
	state.failures++
	if state.failures >= failureBanThreshold {
		state.bannedUntil = g.now().Add(peerBanDuration)
		state.failures = 0
		state.tokens = 0
		state.lastRefill = g.now()
	}
}
