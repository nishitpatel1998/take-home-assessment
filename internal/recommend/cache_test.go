package recommend

import (
	"errors"
	"testing"
	"time"
)

func TestCacheExpiry(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 8, h, m, 0, 0, time.UTC) }

	tests := []struct {
		name string
		now  time.Time
		o    Outlook
		err  error
		want time.Time
	}{
		{"healthy, mid-block: full TTL", at(13, 0), Outlook{}, nil, at(13, 10)},
		{"healthy, near boundary: capped at next block", at(15, 55), Outlook{}, nil, at(16, 0)},
		{"healthy, last block of day: capped at midnight", at(23, 58), Outlook{}, nil, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)},
		{"weather degraded: short TTL", at(13, 0), Outlook{WeatherDegraded: true}, nil, at(13, 0).Add(degradedCacheTTL)},
		{"error: short TTL", at(13, 0), Outlook{}, errors.New("db down"), at(13, 0).Add(degradedCacheTTL)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cacheExpiry(tt.now, tt.o, tt.err); !got.Equal(tt.want) {
				t.Fatalf("cacheExpiry = %s, want %s", got, tt.want)
			}
		})
	}
}
