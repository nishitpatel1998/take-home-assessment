package weather

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_FetchForecast_MultiLocation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			{"hourly": {"time": ["2024-01-15T09:00","2024-01-15T10:00"], "precipitation": [0.0, 2.5], "precipitation_probability": [10, 90], "snowfall": [0,0], "temperature_2m": [1.0, 1.5]}},
			{"hourly": {"time": ["2024-01-15T09:00","2024-01-15T10:00"], "precipitation": [0.0, 0.0], "precipitation_probability": [5, 5], "snowfall": [0,0], "temperature_2m": [2.0, 2.0]}}
		]`))
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	got, err := c.FetchForecast([]Location{{ID: 1, Lat: 41.9, Lon: -87.6}, {ID: 2, Lat: 41.8, Lon: -87.7}}, 1)
	if err != nil {
		t.Fatalf("FetchForecast: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 location forecasts, got %d", len(got))
	}
	if got[0].LocationID != 1 || got[1].LocationID != 2 {
		t.Fatalf("location IDs not preserved: %+v", got)
	}
	if len(got[0].Hours) != 2 || got[0].Hours[1].PrecipitationProb != 90 {
		t.Fatalf("unexpected hourly data for location 1: %+v", got[0].Hours)
	}
}

func TestClient_FetchForecast_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL}
	_, err := c.FetchForecast([]Location{{ID: 1, Lat: 41.9, Lon: -87.6}}, 1)
	if err == nil {
		t.Fatal("expected an error when the upstream API returns a non-200 status")
	}
}
