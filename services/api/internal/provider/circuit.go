package provider

import (
	"sync"
	"time"
)

type CircuitBreaker struct {
	mu                sync.Mutex
	state             CircuitState
	failureThreshold  int
	consecutiveFails  int
	openCooldown      time.Duration
	openedAt          time.Time
	rateLimitedUntil  time.Time
	totalRequests     int64
	failedRequests    int64
	rateLimitHits     int64
	latencySumMS      int64
	latencySamples    int64
	windowResults     []bool
	windowMax         int
}

func NewCircuitBreaker(failureThreshold int, openCooldown time.Duration) *CircuitBreaker {
	if failureThreshold < 1 {
		failureThreshold = 3
	}
	if openCooldown <= 0 {
		openCooldown = 30 * time.Second
	}
	return &CircuitBreaker{
		state:            CircuitClosed,
		failureThreshold: failureThreshold,
		openCooldown:     openCooldown,
		windowMax:        20,
		windowResults:    make([]bool, 0, 20),
	}
}

func (cb *CircuitBreaker) Allow(now time.Time) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if now.Before(cb.rateLimitedUntil) {
		return false
	}
	switch cb.state {
	case CircuitClosed:
		return true
	case CircuitOpen:
		if now.Sub(cb.openedAt) >= cb.openCooldown {
			cb.state = CircuitHalfOpen
			return true
		}
		return false
	case CircuitHalfOpen:
		return true
	default:
		return true
	}
}

func (cb *CircuitBreaker) RecordSuccess(latency time.Duration) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.totalRequests++
	cb.consecutiveFails = 0
	cb.state = CircuitClosed
	ms := latency.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	cb.latencySumMS += ms
	cb.latencySamples++
	cb.pushWindow(true)
}

func (cb *CircuitBreaker) RecordFailure(now time.Time, rateLimited bool, retryAfter time.Duration) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.totalRequests++
	cb.failedRequests++
	cb.pushWindow(false)
	if rateLimited {
		cb.rateLimitHits++
		if retryAfter <= 0 {
			retryAfter = 60 * time.Second
		}
		if retryAfter > 10*time.Minute {
			retryAfter = 10 * time.Minute
		}
		cb.rateLimitedUntil = now.Add(retryAfter)
	}
	cb.consecutiveFails++
	if cb.consecutiveFails >= cb.failureThreshold || cb.state == CircuitHalfOpen {
		cb.state = CircuitOpen
		cb.openedAt = now
	}
}

func (cb *CircuitBreaker) pushWindow(ok bool) {
	if len(cb.windowResults) >= cb.windowMax {
		cb.windowResults = cb.windowResults[1:]
	}
	cb.windowResults = append(cb.windowResults, ok)
}

func (cb *CircuitBreaker) IsRateLimited(now time.Time) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return now.Before(cb.rateLimitedUntil)
}

func (cb *CircuitBreaker) Stats(now time.Time) (state CircuitState, successRate float64, total, failed, rateLimits int64, avgLatencyMS int64) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	state = cb.state
	if state == CircuitOpen && now.Sub(cb.openedAt) >= cb.openCooldown {
		state = CircuitHalfOpen
	}
	total = cb.totalRequests
	failed = cb.failedRequests
	rateLimits = cb.rateLimitHits
	if cb.latencySamples > 0 {
		avgLatencyMS = cb.latencySumMS / cb.latencySamples
	}
	if len(cb.windowResults) == 0 {
		successRate = 1.0
	} else {
		var okCount int
		for _, ok := range cb.windowResults {
			if ok {
				okCount++
			}
		}
		successRate = float64(okCount) / float64(len(cb.windowResults))
	}
	return
}

// ExponentialBackoff computes capped jitter-safe exponential backoff duration.
func ExponentialBackoff(attempt int, base, maxDelay time.Duration) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if maxDelay <= 0 {
		maxDelay = 60 * time.Second
	}
	if attempt < 0 {
		attempt = 0
	}
	d := base
	for i := 0; i < attempt; i++ {
		if d >= maxDelay/2 {
			return maxDelay
		}
		d *= 2
	}
	if d > maxDelay {
		return maxDelay
	}
	return d
}
