package apple

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Only the automatically fetched developer token is shared across clients.
var developerTokens tokenCache

type tokenCache struct {
	mu      sync.Mutex
	current *tokenEntry
}

type tokenEntry struct {
	ready     chan struct{}
	value     string
	refreshAt time.Time
	err       error
}

func (c *tokenCache) get() (*tokenEntry, error) {
	c.mu.Lock()
	if entry := c.current; entry != nil {
		select {
		case <-entry.ready:
			if time.Now().Before(entry.refreshAt) {
				c.mu.Unlock()
				return entry, nil
			}
		default:
			c.mu.Unlock()
			<-entry.ready
			return entry, entry.err
		}
	}
	entry := &tokenEntry{ready: make(chan struct{})}
	c.current = entry
	c.mu.Unlock()

	// Publish the result to all waiters, including errors. Failed fetches
	// leave refreshAt zero so the next independent call can try again.
	defer close(entry.ready)
	entry.value, entry.err = fetchAppleToken()
	if entry.err == nil {
		now := time.Now()
		entry.refreshAt = tokenRefreshTime(entry.value, now)
		if !entry.refreshAt.After(now) {
			entry.err = errors.New("apple: developer token already expired")
		}
	}
	return entry, entry.err
}

func (c *tokenCache) invalidate(rejected *tokenEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A late 401 must not discard another request's refreshed token.
	if c.current == rejected {
		c.current = nil
	}
}

// exp is a scheduling hint only. Use a short lifetime if it is unavailable.
func tokenRefreshTime(token string, now time.Time) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) == 3 {
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims struct {
			Expires *int64 `json:"exp"`
		}
		if err == nil && json.Unmarshal(payload, &claims) == nil && claims.Expires != nil {
			expiry := time.Unix(*claims.Expires, 0)
			lead := min(time.Minute, max(0, expiry.Sub(now)/10))
			return expiry.Add(-lead)
		}
	}
	return now.Add(10 * time.Minute)
}
