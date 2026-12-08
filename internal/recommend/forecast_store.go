package recommend

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"opsroom/internal/weather"
)

// ForecastSource supplies the latest hourly forecast per community area,
// keyed by area id. The returned map is shared: callers must not modify it.
type ForecastSource interface {
	Forecasts() (map[int]weather.LocationForecast, error)
}

const (
	forecastRefreshInterval = 15 * time.Minute
	// forecastMaxAge is how old the last good forecast may get (because
	// refreshes keep failing) before it is reported as unavailable rather
	// than silently used.
	forecastMaxAge = 2 * time.Hour
)

// ForecastStore keeps one shared forecast for every area the engine can
// ever recommend, refreshed in the background. No HTTP request waits on
// Open-Meteo, and request volume never turns into external API volume.
type ForecastStore struct {
	fetcher   WeatherFetcher
	locations []weather.Location
	now       func() time.Time

	mu        sync.RWMutex
	byArea    map[int]weather.LocationForecast
	fetchedAt time.Time
	lastErr   error
}

func NewForecastStore(fetcher WeatherFetcher, locations []weather.Location) *ForecastStore {
	return &ForecastStore{fetcher: fetcher, locations: locations, now: time.Now}
}

// Run refreshes immediately, then every forecastRefreshInterval, for the
// life of the process.
func (s *ForecastStore) Run() {
	s.refresh()
	for range time.Tick(forecastRefreshInterval) {
		s.refresh()
	}
}

// refresh fetches the full forecast horizon in one batched call. On failure
// it keeps the previous forecast, so one bad fetch doesn't blank the weather.
func (s *ForecastStore) refresh() {
	forecasts, err := s.fetcher.FetchForecast(s.locations, maxForecastDaysAhead+1)
	if err != nil {
		log.Printf("weather refresh failed, keeping previous forecast: %v", err)
		s.mu.Lock()
		s.lastErr = err
		s.mu.Unlock()
		return
	}

	byArea := make(map[int]weather.LocationForecast, len(forecasts))
	for _, f := range forecasts {
		byArea[f.LocationID] = f
	}
	s.mu.Lock()
	s.byArea, s.fetchedAt, s.lastErr = byArea, s.now(), nil
	s.mu.Unlock()
}

func (s *ForecastStore) Forecasts() (map[int]weather.LocationForecast, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	switch {
	case s.byArea == nil && s.lastErr != nil:
		return nil, s.lastErr
	case s.byArea == nil:
		return nil, errors.New("weather forecast not loaded yet")
	}
	if age := s.now().Sub(s.fetchedAt); age > forecastMaxAge {
		return nil, fmt.Errorf("last successful weather fetch was %s ago (latest error: %v)", age.Round(time.Minute), s.lastErr)
	}
	return s.byArea, nil
}

// CandidateLocations returns every area that appears in any weekday/block's
// eligible candidates. The trips table doesn't change while the server runs, so
// this is the complete, fixed set of places the engine will ever need
// weather for.
func CandidateLocations(db *sql.DB) ([]weather.Location, error) {
	seen := map[int]weather.Location{}
	for weekday := 0; weekday < 7; weekday++ {
		for _, start := range BlockStarts {
			candidates, err := topCandidates(db, weekday, start, start+3)
			if err != nil {
				return nil, fmt.Errorf("rank candidates for weekday %d, hour %d: %w", weekday, start, err)
			}
			for _, c := range candidates {
				seen[c.AreaID] = weather.Location{ID: c.AreaID, Lat: c.Lat, Lon: c.Lon}
			}
		}
	}

	out := make([]weather.Location, 0, len(seen))
	for _, loc := range seen {
		out = append(out, loc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
