package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// fixedWindow tracks how many requests a client made in the current window.
type fixedWindow struct {
	count       int
	windowStart time.Time
}

// rateLimiter is a concurrency-safe, in-memory fixed-window limiter keyed by
// client IP. It needs no external dependency (no Redis), which suits a single
// instance deployment; for a multi-instance setup swap this for a shared store.
type rateLimiter struct {
	mu      sync.Mutex
	clients map[string]*fixedWindow
	limit   int
	window  time.Duration
	// sweepEvery bounds memory by purging stale entries periodically.
	sweepEvery int
	sinceSweep int
}

// RateLimit returns middleware allowing at most `limit` requests per `window`
// per client IP. Excess requests get a 429 with a Retry-After header. Intended
// for sensitive unauthenticated endpoints (login, register) to blunt brute force.
func RateLimit(limit int, window time.Duration) gin.HandlerFunc {
	rl := &rateLimiter{
		clients:    make(map[string]*fixedWindow),
		limit:      limit,
		window:     window,
		sweepEvery: 1000,
	}
	return func(c *gin.Context) {
		if rl.allow(c.ClientIP(), time.Now()) {
			c.Next()
			return
		}
		c.Header("Retry-After", retryAfterSeconds(window))
		response.Fail(c, apperror.New(http.StatusTooManyRequests, "RATE_LIMITED",
			"Too many attempts. Please wait a moment and try again."))
		c.Abort()
	}
}

// allow records a hit for key and reports whether it is within the limit.
func (rl *rateLimiter) allow(key string, now time.Time) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.maybeSweep(now)

	w, ok := rl.clients[key]
	if !ok || now.Sub(w.windowStart) >= rl.window {
		rl.clients[key] = &fixedWindow{count: 1, windowStart: now}
		return true
	}
	if w.count >= rl.limit {
		return false
	}
	w.count++
	return true
}

// maybeSweep purges windows that have fully expired. Caller holds the lock.
func (rl *rateLimiter) maybeSweep(now time.Time) {
	rl.sinceSweep++
	if rl.sinceSweep < rl.sweepEvery {
		return
	}
	rl.sinceSweep = 0
	for k, w := range rl.clients {
		if now.Sub(w.windowStart) >= rl.window {
			delete(rl.clients, k)
		}
	}
}

func retryAfterSeconds(window time.Duration) string {
	secs := int(window.Seconds())
	if secs < 1 {
		secs = 1
	}
	return strconv.Itoa(secs)
}
