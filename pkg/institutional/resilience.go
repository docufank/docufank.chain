package institutional

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrCircuitOpen       = errors.New("institution rail circuit breaker is open")
	ErrRateLimitExceeded = errors.New("institution rail rate limit exceeded")
	ErrBulkheadFull      = errors.New("institution rail concurrency limit reached")
)

type CircuitState uint8

const (
	CircuitClosed CircuitState = iota
	CircuitOpen
	CircuitHalfOpen
)

type ResilienceConfig struct {
	FailureThreshold  int
	OpenDuration      time.Duration
	RequestsPerSecond float64
	Burst             int
	MaxConcurrent     int
}

func (c ResilienceConfig) validate() error {
	if c.FailureThreshold < 1 || c.OpenDuration <= 0 ||
		c.RequestsPerSecond <= 0 || c.Burst < 1 || c.MaxConcurrent < 1 {
		return errors.New("invalid institutional resilience configuration")
	}
	return nil
}

type CircuitBreaker struct {
	mu               sync.Mutex
	threshold        int
	openDuration     time.Duration
	state            CircuitState
	failures         int
	openedAt         time.Time
	halfOpenInFlight bool
	now              func() time.Time
}

func NewCircuitBreaker(threshold int, openDuration time.Duration) (*CircuitBreaker, error) {
	if threshold < 1 || openDuration <= 0 {
		return nil, errors.New("circuit breaker threshold and open duration must be positive")
	}
	return &CircuitBreaker{threshold: threshold, openDuration: openDuration, now: time.Now}, nil
}

func (b *CircuitBreaker) State() CircuitState {
	if b == nil {
		return CircuitOpen
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshLocked()
	return b.state
}

func (b *CircuitBreaker) refreshLocked() {
	if b.state == CircuitOpen && !b.now().Before(b.openedAt.Add(b.openDuration)) {
		b.state = CircuitHalfOpen
		b.halfOpenInFlight = false
	}
}

func (b *CircuitBreaker) Do(ctx context.Context, operation func(context.Context) error) error {
	if b == nil || ctx == nil || operation == nil {
		return errors.New("circuit breaker, context, and operation are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	b.refreshLocked()
	if b.state == CircuitOpen {
		b.mu.Unlock()
		return ErrCircuitOpen
	}
	halfOpenProbe := b.state == CircuitHalfOpen
	if halfOpenProbe {
		if b.halfOpenInFlight {
			b.mu.Unlock()
			return ErrCircuitOpen
		}
		b.halfOpenInFlight = true
	}
	b.mu.Unlock()

	err := operation(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		b.state = CircuitClosed
		b.failures = 0
		b.halfOpenInFlight = false
		return nil
	}
	if halfOpenProbe {
		b.state = CircuitOpen
		b.openedAt = b.now()
		b.failures = b.threshold
		b.halfOpenInFlight = false
		return err
	}
	if b.state == CircuitClosed {
		b.failures++
		if b.failures >= b.threshold {
			b.state = CircuitOpen
			b.openedAt = b.now()
		}
	}
	return err
}

type tokenBucket struct {
	mu       sync.Mutex
	rate     float64
	burst    float64
	tokens   float64
	lastFill time.Time
	now      func() time.Time
}

func newTokenBucket(rate float64, burst int) *tokenBucket {
	now := time.Now()
	return &tokenBucket{rate: rate, burst: float64(burst), tokens: float64(burst), lastFill: now, now: time.Now}
}

func (b *tokenBucket) Wait(ctx context.Context) error {
	if b == nil || ctx == nil {
		return errors.New("rate limiter and context are required")
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mu.Lock()
		now := b.now()
		elapsed := now.Sub(b.lastFill).Seconds()
		if elapsed > 0 {
			b.tokens += elapsed * b.rate
			if b.tokens > b.burst {
				b.tokens = b.burst
			}
			b.lastFill = now
		}
		if b.tokens >= 1 {
			b.tokens--
			b.mu.Unlock()
			return nil
		}
		wait := time.Duration((1 - b.tokens)/b.rate*float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		b.mu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type bulkhead struct {
	slots chan struct{}
}

func newBulkhead(limit int) *bulkhead {
	return &bulkhead{slots: make(chan struct{}, limit)}
}

func (b *bulkhead) Do(ctx context.Context, operation func(context.Context) error) error {
	if b == nil || ctx == nil || operation == nil {
		return errors.New("bulkhead, context, and operation are required")
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	case <-ctx.Done():
		return ctx.Err()
	default:
		return ErrBulkheadFull
	}
	return operation(ctx)
}

type railResilience struct {
	breaker  *CircuitBreaker
	limiter  *tokenBucket
	bulkhead *bulkhead
}

type ResilienceManager struct {
	config ResilienceConfig
	mu     sync.Mutex
	scopes map[string]*railResilience
}

func NewResilienceManager(config ResilienceConfig) (*ResilienceManager, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	return &ResilienceManager{config: config, scopes: make(map[string]*railResilience)}, nil
}

func (m *ResilienceManager) scope(participantID string, rail Rail) (*railResilience, error) {
	if m == nil || !validToken(participantID, 64) ||
		(rail != RailBIFAST && rail != RailBIRTGS && rail != RailOther) {
		return nil, errors.New("invalid participant or rail resilience scope")
	}
	key := participantID + "\x00" + string(rail)
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing := m.scopes[key]; existing != nil {
		return existing, nil
	}
	breaker, err := NewCircuitBreaker(m.config.FailureThreshold, m.config.OpenDuration)
	if err != nil {
		return nil, err
	}
	created := &railResilience{
		breaker:  breaker,
		limiter:  newTokenBucket(m.config.RequestsPerSecond, m.config.Burst),
		bulkhead: newBulkhead(m.config.MaxConcurrent),
	}
	m.scopes[key] = created
	return created, nil
}

// Execute applies independent rate, concurrency and circuit controls for
// each participant + rail pair. A rejected request never reaches operation.
func (m *ResilienceManager) Execute(ctx context.Context, participantID string, rail Rail, operation func(context.Context) error) error {
	if ctx == nil || operation == nil {
		return errors.New("context and operation are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	scope, err := m.scope(participantID, rail)
	if err != nil {
		return err
	}
	if err := scope.limiter.Wait(ctx); err != nil {
		return fmt.Errorf("%w: %v", ErrRateLimitExceeded, err)
	}
	return scope.bulkhead.Do(ctx, func(ctx context.Context) error {
		return scope.breaker.Do(ctx, operation)
	})
}
