package p2p_utxo

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExchangeRateLimiterEnforcesWindowAndResets(t *testing.T) {
	limiter := newExchangeRateLimiter(2, time.Minute, 8)
	now := time.Unix(1000, 0)
	limiter.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if allowed, _ := limiter.allow("192.0.2.10"); !allowed {
			t.Fatalf("request %d unexpectedly denied", i+1)
		}
	}
	if allowed, retry := limiter.allow("192.0.2.10"); allowed || retry != 60 {
		t.Fatalf("over-limit result = (%v, %d), want (false, 60)", allowed, retry)
	}
	now = now.Add(time.Minute)
	if allowed, _ := limiter.allow("192.0.2.10"); !allowed {
		t.Fatal("request should be allowed after window reset")
	}
}

func TestExchangeRateLimiterBoundsClientState(t *testing.T) {
	limiter := newExchangeRateLimiter(10, time.Minute, 1)
	now := time.Unix(2000, 0)
	limiter.now = func() time.Time { return now }

	if allowed, _ := limiter.allow("192.0.2.1"); !allowed {
		t.Fatal("first client should be allowed")
	}
	if allowed, _ := limiter.allow("192.0.2.2"); allowed {
		t.Fatal("new client must be denied when bounded state is full")
	}
	now = now.Add(time.Minute)
	if allowed, _ := limiter.allow("192.0.2.2"); !allowed {
		t.Fatal("expired client state should be reclaimed")
	}
}

func TestExchangeRateLimiterConcurrentRequests(t *testing.T) {
	const limit = 25
	limiter := newExchangeRateLimiter(limit, time.Minute, 4)
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := limiter.allow("198.51.100.8"); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != limit {
		t.Fatalf("allowed requests = %d, want %d", got, limit)
	}
}

func TestExchangeRateLimiterMiddlewareReturnsRetryAfter(t *testing.T) {
	limiter := newExchangeRateLimiter(1, time.Minute, 4)
	limiter.now = func() time.Time { return time.Unix(3000, 0) }
	called := atomic.Int64{}
	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.RemoteAddr = "203.0.113.7:4000"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if i == 0 && rec.Code != http.StatusNoContent {
			t.Fatalf("first status = %d", rec.Code)
		}
		if i == 1 {
			if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
				t.Fatalf("limited response = %d, retry-after=%q", rec.Code, rec.Header().Get("Retry-After"))
			}
		}
	}
	if called.Load() != 1 {
		t.Fatalf("next handler called %d times, want 1", called.Load())
	}
}

func TestExchangeClientKeyDoesNotUseForwardedHeader(t *testing.T) {
	if got := exchangeClientKey("203.0.113.9:1234"); got != "203.0.113.9" {
		t.Fatalf("client key = %q", got)
	}
}
