package institutional

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testResilienceConfig() ResilienceConfig {
	return ResilienceConfig{
		FailureThreshold: 2, OpenDuration: 20 * time.Millisecond,
		RequestsPerSecond: 1000, Burst: 100, MaxConcurrent: 8, MaxScopes: 16,
	}
}

func TestCircuitBreakerOpensAndHalfOpenRecovers(t *testing.T) {
	breaker, err := NewCircuitBreaker(2, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	fail := func(context.Context) error { return errors.New("gateway unavailable") }
	if err := breaker.Do(context.Background(), fail); err == nil {
		t.Fatal("expected operation failure")
	}
	if err := breaker.Do(context.Background(), fail); err == nil {
		t.Fatal("expected second operation failure")
	}
	if breaker.State() != CircuitOpen {
		t.Fatal("breaker did not open")
	}
	if err := breaker.Do(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected open-circuit rejection, got %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	if breaker.State() != CircuitHalfOpen {
		t.Fatal("breaker did not enter half-open")
	}
	if err := breaker.Do(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if breaker.State() != CircuitClosed {
		t.Fatal("breaker did not close after successful probe")
	}
}

func TestCircuitBreakerAllowsOnlyOneHalfOpenProbe(t *testing.T) {
	breaker, _ := NewCircuitBreaker(1, time.Millisecond)
	_ = breaker.Do(context.Background(), func(context.Context) error { return errors.New("fail") })
	time.Sleep(3 * time.Millisecond)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- breaker.Do(context.Background(), func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	if err := breaker.Do(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected second probe rejection, got %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestResilienceScopesAreIsolatedByParticipantAndRail(t *testing.T) {
	config := testResilienceConfig()
	config.FailureThreshold = 1
	manager, err := NewResilienceManager(config)
	if err != nil {
		t.Fatal(err)
	}
	fail := func(context.Context) error { return errors.New("gateway failed") }
	if err := manager.Execute(context.Background(), "bank-a", RailBIFAST, fail); err == nil {
		t.Fatal("expected gateway failure")
	}
	if err := manager.Execute(context.Background(), "bank-a", RailBIFAST, func(context.Context) error { return nil }); !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected BI-FAST circuit to open, got %v", err)
	}
	if err := manager.Execute(context.Background(), "bank-a", RailBIRTGS, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("RTGS scope was affected by FAST failure: %v", err)
	}
	if err := manager.Execute(context.Background(), "bank-b", RailBIFAST, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("other participant was affected: %v", err)
	}
}

func TestBulkheadRejectsExcessConcurrency(t *testing.T) {
	b := newBulkhead(1)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- b.Do(context.Background(), func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	if err := b.Do(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, ErrBulkheadFull) {
		t.Fatalf("expected bulkhead rejection, got %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTokenBucketRejectsWhenBurstIsExhausted(t *testing.T) {
	limiter := newTokenBucket(0.1, 1)
	if !limiter.Allow() {
		t.Fatal("first burst token should be available")
	}
	if limiter.Allow() {
		t.Fatal("second immediate request should be rate limited")
	}
}

func TestResilienceManagerBoundsScopeAllocation(t *testing.T) {
	config := testResilienceConfig()
	config.MaxScopes = 1
	manager, err := NewResilienceManager(config)
	if err != nil {
		t.Fatal(err)
	}
	noop := func(context.Context) error { return nil }
	if err := manager.Execute(context.Background(), "bank-a", RailBIFAST, noop); err != nil {
		t.Fatal(err)
	}
	if err := manager.Execute(context.Background(), "bank-b", RailBIFAST, noop); !errors.Is(err, ErrResilienceCapacity) {
		t.Fatalf("expected bounded scope rejection, got %v", err)
	}
}

func TestResilienceManagerConcurrentScopes(t *testing.T) {
	config := testResilienceConfig()
	config.MaxConcurrent = 40
	manager, err := NewResilienceManager(config)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := manager.Execute(context.Background(), "bank-concurrent", RailBIFAST,
				func(context.Context) error { calls.Add(1); return nil }); err != nil {
				t.Errorf("execute: %v", err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 40 {
		t.Fatalf("expected 40 calls, got %d", calls.Load())
	}
}
