package recommend

import (
	"errors"
	"testing"
	"time"

	"opsroom/internal/weather"
)

type scriptedFetcher struct {
	forecasts []weather.LocationForecast
	err       error
}

func (f *scriptedFetcher) FetchForecast(locations []weather.Location, days int) ([]weather.LocationForecast, error) {
	return f.forecasts, f.err
}

func TestForecastStore_KeepsLastGoodForecastUntilTooOld(t *testing.T) {
	clock := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	fetcher := &scriptedFetcher{}
	store := NewForecastStore(fetcher, []weather.Location{{ID: 1}})
	store.now = func() time.Time { return clock }

	if _, err := store.Forecasts(); err == nil {
		t.Fatal("expected an error before the first fetch")
	}

	fetcher.forecasts = []weather.LocationForecast{{LocationID: 1}}
	store.refresh()
	if got, err := store.Forecasts(); err != nil || len(got) != 1 {
		t.Fatalf("after a good fetch: got %d forecasts, err %v", len(got), err)
	}

	fetcher.forecasts, fetcher.err = nil, errors.New("open-meteo down")
	store.refresh()
	if got, err := store.Forecasts(); err != nil || len(got) != 1 {
		t.Fatalf("a failed refresh should keep the previous forecast: got %d, err %v", len(got), err)
	}

	clock = clock.Add(forecastMaxAge + time.Minute)
	if _, err := store.Forecasts(); err == nil {
		t.Fatal("expected an error once the last good forecast is older than forecastMaxAge")
	}
}
