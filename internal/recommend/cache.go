package recommend

import (
	"sync"
	"time"
)

const (
	// outlookCacheTTL bounds how long a healthy outlook is reused across
	// requests. The outlook doesn't depend on who's asking, so this is
	// request de-duplication, not per-user staleness.
	outlookCacheTTL = 10 * time.Minute
	// degradedCacheTTL applies to errors and weather-less fallbacks, so the
	// real answer comes back soon after the dependency recovers.
	degradedCacheTTL = 30 * time.Second
)

// outlookCache memoizes the outlook until an expiry chosen per result.
// Holding the lock across a cache-miss compute collapses concurrent misses
// into a single recompute. That compute is SQL only (weather comes from the
// background ForecastStore), so waiters block for milliseconds, not for a
// network call.
type outlookCache struct {
	mu        sync.Mutex
	expiresAt time.Time
	outlook   Outlook
	err       error
}

// get returns the cached outlook while now is before its expiry. Otherwise
// it calls compute, which returns the fresh result and when it expires, and
// reports that this call refreshed the cache.
func (c *outlookCache) get(now time.Time, compute func() (Outlook, time.Time, error)) (Outlook, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if now.Before(c.expiresAt) {
		return c.outlook, c.err, false
	}

	c.outlook, c.expiresAt, c.err = compute()
	return c.outlook, c.err, true
}

// cacheExpiry decides how long an outlook computed at now may be reused.
// It never lasts past the start of the next 4-hour block, because that's
// when "right now" refers to a different window.
func cacheExpiry(now time.Time, o Outlook, err error) time.Time {
	ttl := outlookCacheTTL
	if err != nil || o.WeatherDegraded {
		ttl = degradedCacheTTL
	}
	expiry := now.Add(ttl)
	if next := nextBlockStart(now); next.Before(expiry) {
		return next
	}
	return expiry
}

func nextBlockStart(t time.Time) time.Time {
	start := t.Hour() / 4 * 4
	return time.Date(t.Year(), t.Month(), t.Day(), start+4, 0, 0, 0, t.Location())
}
