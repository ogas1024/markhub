package core

import (
	"sync"
	"time"
)

type rateEntry struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
}

// loginRateLimiter enforces sliding-window failure tracking with progressive lockouts.
type loginRateLimiter struct {
	mu           sync.Mutex
	entries      map[string]*rateEntry
	maxFailures  int
	window       time.Duration
	baseLockout  time.Duration
	maxLockout   time.Duration
	maxEntrySize int
}

func newLoginRateLimiter(maxFailures int, window, baseLockout, maxLockout time.Duration) *loginRateLimiter {
	return &loginRateLimiter{
		entries:      make(map[string]*rateEntry),
		maxFailures:  maxFailures,
		window:       window,
		baseLockout:  baseLockout,
		maxLockout:   maxLockout,
		maxEntrySize: 4096,
	}
}

func (l *loginRateLimiter) Allow(key string, now time.Time) bool {
	if key == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	e, ok := l.entries[key]
	if !ok {
		return true
	}
	if now.Before(e.lockedUntil) {
		return false
	}
	if now.Sub(e.windowStart) > l.window {
		delete(l.entries, key)
	}
	return true
}

func (l *loginRateLimiter) RecordFailure(key string, now time.Time) {
	if key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.entries) >= l.maxEntrySize {
		l.pruneLocked(now)
	}

	e, ok := l.entries[key]
	if !ok || now.Sub(e.windowStart) > l.window {
		e = &rateEntry{windowStart: now}
		l.entries[key] = e
	}
	e.failures++
	if e.failures >= l.maxFailures {
		shift := min(e.failures-l.maxFailures, 6)
		lockout := min(l.baseLockout<<shift, l.maxLockout)
		e.lockedUntil = now.Add(lockout)
	}
}

func (l *loginRateLimiter) Reset(key string) {
	if key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *loginRateLimiter) pruneLocked(now time.Time) {
	for k, e := range l.entries {
		if now.After(e.lockedUntil) && now.Sub(e.windowStart) > l.window {
			delete(l.entries, k)
		}
	}
}
