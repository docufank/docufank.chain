package p2p_utxo

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type exchangeRateWindow struct {
	start time.Time
	count int
}

// ExchangeRateLimiter is a bounded, process-local fixed-window limiter.
// It is an application safety control, not a replacement for an edge gateway.
type ExchangeRateLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	maxKeys   int
	now       func() time.Time
	clients   map[string]exchangeRateWindow
}

func newExchangeRateLimiter(limit int, window time.Duration, maxKeys int) *ExchangeRateLimiter {
	return &ExchangeRateLimiter{
		limit: limit, window: window, maxKeys: maxKeys,
		now: time.Now, clients: make(map[string]exchangeRateWindow),
	}
}

func (l *ExchangeRateLimiter) allow(key string) (bool, int) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	for client, state := range l.clients {
		if now.Sub(state.start) >= l.window {
			delete(l.clients, client)
		}
	}

	state, exists := l.clients[key]
	if !exists {
		if len(l.clients) >= l.maxKeys {
			return false, int(math.Ceil(l.window.Seconds()))
		}
		state = exchangeRateWindow{start: now}
	}
	if now.Sub(state.start) >= l.window {
		state = exchangeRateWindow{start: now}
	}
	if state.count >= l.limit {
		remaining := l.window - now.Sub(state.start)
		retry := int(math.Ceil(remaining.Seconds()))
		if retry < 1 {
			retry = 1
		}
		return false, retry
	}
	state.count++
	l.clients[key] = state
	return true, 0
}

func exchangeClientKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return host
	}
	if remoteAddr == "" {
		return "unknown"
	}
	return remoteAddr
}

// Middleware applies a fixed request budget per direct peer address. It
// intentionally does not trust X-Forwarded-For, which callers can spoof unless
// a separately configured trusted-proxy boundary validates it.
func (l *ExchangeRateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l == nil || l.limit <= 0 || l.window <= 0 || l.maxKeys <= 0 {
			http.Error(w, "exchange API rate limiter unavailable", http.StatusServiceUnavailable)
			return
		}
		allowed, retryAfter := l.allow(exchangeClientKey(r.RemoteAddr))
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeExchangeJSON(w, http.StatusTooManyRequests, map[string]string{
				"error": "rate limit exceeded",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
