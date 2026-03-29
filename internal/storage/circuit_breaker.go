package storage

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"distributed-rate-limiter/internal/config"
)

type BreakerState int

const (
	StateClosed BreakerState = iota
	StateOpen
	StateHalfOpen
)

func (s BreakerState) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half_open"
	default:
		return "unknown"
	}
}

type CircuitBreaker struct {
	mu                  sync.RWMutex
	state               BreakerState
	failureCount        int
	successCount        int
	maxFailures         int
	timeout             time.Duration
	halfOpenMaxRequests int
	lastFailureTime     time.Time
	logger              zerolog.Logger
	onStateChange       func(from, to BreakerState)
}

func NewCircuitBreaker(cfg config.CircuitBreakerConfig, logger zerolog.Logger) *CircuitBreaker {
	return &CircuitBreaker{
		state:               StateClosed,
		maxFailures:         cfg.MaxFailures,
		timeout:             cfg.Timeout,
		halfOpenMaxRequests: cfg.HalfOpenMaxRequests,
		logger:              logger.With().Str("component", "circuit_breaker").Logger(),
	}
}

func (cb *CircuitBreaker) SetStateChangeCallback(fn func(from, to BreakerState)) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.onStateChange = fn
}

func (cb *CircuitBreaker) Execute(ctx context.Context, fn func(ctx context.Context) error) error {
	if err := cb.beforeRequest(); err != nil {
		return err
	}

	err := fn(ctx)
	cb.afterRequest(err)

	return err
}

func (cb *CircuitBreaker) beforeRequest() error {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		return nil
	case StateOpen:
		if time.Since(cb.lastFailureTime) > cb.timeout {
			cb.transitionTo(StateHalfOpen)
			cb.successCount = 0
			return nil
		}
		return ErrCircuitOpen
	case StateHalfOpen:
		if cb.successCount >= cb.halfOpenMaxRequests {
			return ErrCircuitOpen
		}
		return nil
	}

	return nil
}

func (cb *CircuitBreaker) afterRequest(err error) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if err != nil {
		cb.onFailure()
		return
	}
	cb.onSuccess()
}

func (cb *CircuitBreaker) onSuccess() {
	switch cb.state {
	case StateClosed:
		cb.failureCount = 0
	case StateHalfOpen:
		cb.successCount++
		if cb.successCount >= cb.halfOpenMaxRequests {
			cb.failureCount = 0
			cb.successCount = 0
			cb.transitionTo(StateClosed)
		}
	}
}

func (cb *CircuitBreaker) onFailure() {
	switch cb.state {
	case StateClosed:
		cb.failureCount++
		if cb.failureCount >= cb.maxFailures {
			cb.lastFailureTime = time.Now()
			cb.transitionTo(StateOpen)
		}
	case StateHalfOpen:
		cb.lastFailureTime = time.Now()
		cb.successCount = 0
		cb.transitionTo(StateOpen)
	}
}

func (cb *CircuitBreaker) transitionTo(state BreakerState) {
	prev := cb.state
	cb.state = state

	cb.logger.Warn().
		Str("from", prev.String()).
		Str("to", state.String()).
		Int("failure_count", cb.failureCount).
		Msg("circuit breaker state transition")

	if cb.onStateChange != nil {
		cb.onStateChange(prev, state)
	}
}

func (cb *CircuitBreaker) State() BreakerState {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.state
}

func (cb *CircuitBreaker) Counts() (failures int, successes int) {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.failureCount, cb.successCount
}

type CircuitOpenError struct{}

func (e *CircuitOpenError) Error() string {
	return "circuit breaker is open, redis operations suspended"
}

var ErrCircuitOpen = &CircuitOpenError{}
