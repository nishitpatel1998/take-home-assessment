// Package weather fetches live forecast context from Open-Meteo
// (https://open-meteo.com), a free, no-API-key forecast service.
package weather

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"opsroom/internal/citytime"
)

// HourlyPoint is one hour's forecast for one location.
type HourlyPoint struct {
	Time                 time.Time
	PrecipitationMM      float64
	PrecipitationProb    float64 // 0-100
	SnowfallCM           float64
	TemperatureC         float64
}

// Client talks to the Open-Meteo forecast API.
type Client struct {
	HTTP    *http.Client
	BaseURL string // overridable for tests
}

// NewClient returns a client with sane defaults.
func NewClient() *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 8 * time.Second},
		BaseURL: "https://api.open-meteo.com/v1/forecast",
	}
}

// Location is a point to fetch a forecast for.
type Location struct {
	ID       int // caller-defined, e.g. community area id
	Lat, Lon float64
}

// LocationForecast is the parsed hourly forecast for one requested location.
type LocationForecast struct {
	LocationID int
	Hours      []HourlyPoint
}

type forecastResponse struct {
	Hourly struct {
		Time                   []string  `json:"time"`
		Precipitation          []float64 `json:"precipitation"`
		PrecipitationProb      []float64 `json:"precipitation_probability"`
		Snowfall               []float64 `json:"snowfall"`
		Temperature2m          []float64 `json:"temperature_2m"`
	} `json:"hourly"`
}

// FetchForecast fetches `days` days of hourly forecast (starting today) for
// each location in a single batched request (Open-Meteo supports
// comma-separated lat/lon lists).
func (c *Client) FetchForecast(locations []Location, days int) ([]LocationForecast, error) {
	if len(locations) == 0 {
		return nil, nil
	}

	lats := make([]string, len(locations))
	lons := make([]string, len(locations))
	for i, loc := range locations {
		lats[i] = strconv.FormatFloat(loc.Lat, 'f', 6, 64)
		lons[i] = strconv.FormatFloat(loc.Lon, 'f', 6, 64)
	}

	q := url.Values{}
	q.Set("latitude", strings.Join(lats, ","))
	q.Set("longitude", strings.Join(lons, ","))
	q.Set("hourly", "precipitation,precipitation_probability,snowfall,temperature_2m")
	q.Set("forecast_days", strconv.Itoa(days))
	q.Set("timezone", citytime.Location.String())

	req, err := http.NewRequest(http.MethodGet, c.BaseURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch forecast: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("open-meteo returned status %d", resp.StatusCode)
	}

	// Open-Meteo returns a single object for one location, or an array for
	// multiple. Normalize both shapes.
	var multi []forecastResponse
	var single forecastResponse

	dec := json.NewDecoder(resp.Body)
	raw, err := decodeEither(dec, &multi, &single)
	if err != nil {
		return nil, fmt.Errorf("decode forecast: %w", err)
	}
	if raw == 1 {
		multi = []forecastResponse{single}
	}
	if len(multi) != len(locations) {
		return nil, fmt.Errorf("expected %d forecasts, got %d", len(locations), len(multi))
	}

	out := make([]LocationForecast, len(locations))
	for i, fr := range multi {
		hours := make([]HourlyPoint, 0, len(fr.Hourly.Time))
		for j, ts := range fr.Hourly.Time {
			t, err := time.ParseInLocation("2006-01-02T15:04", ts, citytime.Location)
			if err != nil {
				continue
			}
			hours = append(hours, HourlyPoint{
				Time:              t,
				PrecipitationMM:   valueAt(fr.Hourly.Precipitation, j),
				PrecipitationProb: valueAt(fr.Hourly.PrecipitationProb, j),
				SnowfallCM:        valueAt(fr.Hourly.Snowfall, j),
				TemperatureC:      valueAt(fr.Hourly.Temperature2m, j),
			})
		}
		out[i] = LocationForecast{LocationID: locations[i].ID, Hours: hours}
	}
	return out, nil
}

func valueAt(s []float64, i int) float64 {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// decodeEither tries to decode into a slice first (the common multi-location
// case), falling back to a single object. Returns 1 if it decoded into
// `single`, 2 if into `multi`.
func decodeEither(dec *json.Decoder, multi *[]forecastResponse, single *forecastResponse) (int, error) {
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, multi); err != nil {
			return 0, err
		}
		return 2, nil
	}
	if err := json.Unmarshal(raw, single); err != nil {
		return 0, err
	}
	return 1, nil
}
