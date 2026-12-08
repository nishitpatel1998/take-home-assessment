// Package recommend turns historical trip patterns plus a live weather
// forecast into a single actionable recommendation for an ops operator,
// along with a short outlook for the rest of today and tomorrow.
package recommend

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"time"

	"opsroom/internal/citytime"
	opsdb "opsroom/internal/db"
	"opsroom/internal/weather"
)

// WeatherFetcher is the subset of weather.Client used here, so tests can
// substitute a fake and exercise failure handling.
type WeatherFetcher interface {
	FetchForecast(locations []weather.Location, days int) ([]weather.LocationForecast, error)
}

// evidenceRows is how many ranked areas are shown as supporting evidence.
const evidenceRows = 5

// Demand multipliers per forecast condition (a heuristic, not fitted to the data).
const (
	clearMultiplier     = 1.0
	lightRainMultiplier = 1.15
	heavyRainMultiplier = 1.4
	snowMultiplier      = 1.6

	// maxWeatherMultiplier must stay the largest of the above: eligible uses
	// it to decide which areas could still win once weather is applied.
	maxWeatherMultiplier = snowMultiplier
)

// Engine computes recommendations from the trips table and live weather.
type Engine struct {
	DB        *sql.DB
	Forecasts ForecastSource
	Now       func() time.Time // overridable clock for tests

	cache *outlookCache
	logCh chan Recommendation // audit rows, drained off the request path by runLogger
}

func New(sqlDB *sql.DB, forecasts ForecastSource) *Engine {
	e := &Engine{DB: sqlDB, Forecasts: forecasts, Now: citytime.Now}
	e.cache = &outlookCache{}
	e.logCh = make(chan Recommendation, 16)
	go e.runLogger()
	return e
}

// Action is the decision for a given time window.
type Action string

const (
	ActionDeployDrivers Action = "deploy_drivers"
	ActionNoAction      Action = "no_action"
)

// Candidate is one area's historical baseline for the matching window.
type Candidate struct {
	AreaID            int
	AreaName          string
	Lat, Lon          float64
	SampleDays        int
	AvgTripsPerDay    float64
	AvgFare           float64
	WeatherMultiplier float64 // set by decide for the window being ranked
}

// WeatherOutlook summarizes the forecast for a candidate's window.
type WeatherOutlook struct {
	Condition       string // "clear/dry", "light rain", "heavy rain", "snow", "unknown"
	MaxPrecipMM     float64
	MaxPrecipProb   float64
	MaxSnowCM       float64
	Multiplier      float64
	ForecastMissing bool
}

// Recommendation is the decision for one time window.
type Recommendation struct {
	GeneratedAt    time.Time
	TargetDate     time.Time
	WindowLabel    string
	IsNow          bool
	Action         Action
	Headline       string
	Reasoning      string
	Area           *Candidate
	Weather        *WeatherOutlook
	ConfidenceNote string
	TopCandidates  []Candidate
}

// Outlook is the full picture: the single recommendation for right now,
// plus a lighter-weight look at the rest of today and all of tomorrow.
type Outlook struct {
	GeneratedAt     time.Time
	Now             Recommendation
	UpcomingToday   []Recommendation
	Tomorrow        []Recommendation
	WeatherDegraded bool // weather was unavailable, so every window is baseline-only
}

const (
	minSampleDaysForAction = 3
	deployMultiplierFloor  = 1.15
)

// BlockStarts divides a day into fixed 4-hour windows. Fixed (rather than
// rolling from "now") so today's later blocks and tomorrow's blocks line up
// and can be scanned as a simple timeline. Exported so callers (e.g. the
// HTTP layer) can validate a requested block without duplicating the grid.
var BlockStarts = []int{0, 4, 8, 12, 16, 20}

// IsValidBlockStart reports whether h is one of BlockStarts.
func IsValidBlockStart(h int) bool {
	for _, b := range BlockStarts {
		if b == h {
			return true
		}
	}
	return false
}

// maxForecastDaysAhead is Open-Meteo's practical hourly forecast horizon:
// forecast_days=16 returns today plus the next 15 days.
const maxForecastDaysAhead = 15

func blockLabel(start int) string {
	switch start {
	case 0:
		return "Late night (12-4am)"
	case 4:
		return "Early morning (4-8am)"
	case 8:
		return "Morning (8am-12pm)"
	case 12:
		return "Midday (12-4pm)"
	case 16:
		return "Afternoon (4-8pm)"
	case 20:
		return "Evening (8pm-12am)"
	default:
		return fmt.Sprintf("%02d:00-%02d:00", start, start+4)
	}
}

// window is one weekday+hour bucket on a specific calendar date.
type window struct {
	Date      time.Time
	Weekday   int
	HourStart int
	HourEnd   int
	Label     string
	IsNow     bool
}

// buildWindows lays out the remaining 4-hour blocks of today (the one
// containing the current hour marked IsNow) and all of tomorrow's blocks.
// Dates and hours are read in now's own zone, which New sets to Chicago.
func buildWindows(now time.Time) (today []window, tomorrow []window) {
	todayDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	currentBlock := now.Hour() / 4

	for i, start := range BlockStarts {
		if i < currentBlock {
			continue
		}
		w := window{
			Date:      todayDate,
			Weekday:   int(todayDate.Weekday()),
			HourStart: start,
			HourEnd:   start + 3,
			Label:     blockLabel(start) + " · today",
		}
		if i == currentBlock {
			w.IsNow = true
			w.Label = blockLabel(start) + " · right now"
		}
		today = append(today, w)
	}

	tomorrowDate := todayDate.AddDate(0, 0, 1)
	for _, start := range BlockStarts {
		tomorrow = append(tomorrow, window{
			Date:      tomorrowDate,
			Weekday:   int(tomorrowDate.Weekday()),
			HourStart: start,
			HourEnd:   start + 3,
			Label:     blockLabel(start) + " · tomorrow",
		})
	}
	return today, tomorrow
}

// Generate computes just the current (right-now) recommendation.
func (e *Engine) Generate() (Recommendation, error) {
	outlook, err := e.GenerateOutlook()
	if err != nil {
		return Recommendation{}, err
	}
	return outlook.Now, nil
}

// CachedOutlook returns GenerateOutlook's result, memoized until
// cacheExpiry. This is what the HTTP layer should call: requests landing in
// the same cache window share one computation instead of each re-running
// the SQL ranking queries. The "now" recommendation is logged to the
// recommendations table once per actual recompute (not once per request),
// asynchronously, so a burst of concurrent callers never waits on that write.
func (e *Engine) CachedOutlook() (Outlook, error) {
	outlook, err, refreshed := e.cache.get(e.Now(), func() (Outlook, time.Time, error) {
		o, err := e.GenerateOutlook()
		return o, cacheExpiry(e.Now(), o, err), err
	})
	if refreshed && err == nil {
		select {
		case e.logCh <- outlook.Now:
		default:
			log.Printf("recommendation audit log is backed up; dropping one entry rather than blocking")
		}
	}
	return outlook, err
}

// runLogger drains logCh sequentially in the background for the lifetime of
// the engine, so writing the audit row never sits on an HTTP response's
// critical path, and concurrent refreshes still serialize into one writer
// against SQLite instead of racing.
func (e *Engine) runLogger() {
	for rec := range e.logCh {
		if err := e.logRecommendation(rec); err != nil {
			log.Printf("log recommendation: %v", err)
		}
	}
}

func (e *Engine) logRecommendation(rec Recommendation) error {
	var areaID sql.NullInt64
	var baseline sql.NullFloat64
	if rec.Area != nil {
		areaID = sql.NullInt64{Int64: int64(rec.Area.AreaID), Valid: true}
		baseline = sql.NullFloat64{Float64: rec.Area.AvgTripsPerDay, Valid: true}
	}
	weatherSummary := ""
	if rec.Weather != nil {
		weatherSummary = rec.Weather.Condition
	}

	_, err := e.DB.Exec(`
		INSERT INTO recommendations
			(generated_at, target_date, action, community_area_id, headline, reasoning, baseline_trips_per_day, weather_summary, confidence_caveats)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		opsdb.TimeToSQLite(rec.GeneratedAt), rec.TargetDate.Format("2006-01-02"), string(rec.Action), areaID, rec.Headline, rec.Reasoning, baseline, weatherSummary, rec.ConfidenceNote,
	)
	return err
}

// GenerateOutlook computes the current recommendation plus the rest of
// today and all of tomorrow's windows, using the shared background
// forecast. It never errors on unavailable weather - it falls back to
// baseline-only reasoning and says so, because an operator still benefits
// from the historical signal even if the live API is down.
func (e *Engine) GenerateOutlook() (Outlook, error) {
	now := e.Now()
	todayWindows, tomorrowWindows := buildWindows(now)
	allWindows := append(append([]window{}, todayWindows...), tomorrowWindows...)

	forecastsByLoc, wxErr := e.Forecasts.Forecasts()

	recs := make([]Recommendation, len(allWindows))
	for i, w := range allWindows {
		candidates, err := topCandidates(e.DB, w.Weekday, w.HourStart, w.HourEnd)
		if err != nil {
			return Outlook{}, fmt.Errorf("rank candidates for %s: %w", w.Label, err)
		}
		recs[i] = decide(now, w, candidates, forecastsByLoc, wxErr)
	}

	out := Outlook{GeneratedAt: now, WeatherDegraded: wxErr != nil}
	rest := recs[len(todayWindows):]
	out.Tomorrow = rest
	out.UpcomingToday = recs[:len(todayWindows)]
	if len(out.UpcomingToday) > 0 {
		out.Now = out.UpcomingToday[0]
		out.UpcomingToday = out.UpcomingToday[1:]
	}
	return out, nil
}

// GenerateForDate computes a recommendation for an arbitrary single
// weekday/hour window on any calendar date - past, today, or arbitrarily
// far in the future. hourStart must be one of BlockStarts; hourEnd is
// derived as hourStart+3.
//
// The historical baseline (SQL ranking) only depends on weekday and hour,
// so it works for any date. Live weather only works within Open-Meteo's
// forecast horizon (today .. today+maxForecastDaysAhead); outside that
// range - including any date in the past - the recommendation explicitly
// falls back to baseline-only and says why.
func (e *Engine) GenerateForDate(targetDate time.Time, hourStart int) (Recommendation, error) {
	now := e.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	date := time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), 0, 0, 0, 0, now.Location())
	daysAhead := calendarDays(today, date)

	w := window{
		Date:      date,
		Weekday:   int(date.Weekday()),
		HourStart: hourStart,
		HourEnd:   hourStart + 3,
		Label:     blockLabel(hourStart) + " · " + date.Format("Mon, Jan 2"),
		IsNow:     daysAhead == 0 && now.Hour() >= hourStart && now.Hour() <= hourStart+3,
	}

	candidates, err := topCandidates(e.DB, w.Weekday, w.HourStart, w.HourEnd)
	if err != nil {
		return Recommendation{}, fmt.Errorf("rank candidates for %s: %w", w.Label, err)
	}

	var forecastsByLoc map[int]weather.LocationForecast
	var wxErr error

	switch {
	case daysAhead < 0:
		wxErr = fmt.Errorf("%s is in the past", date.Format("2006-01-02"))
	case daysAhead > maxForecastDaysAhead:
		wxErr = fmt.Errorf("%s is %d days out; live forecasts only cover the next %d days",
			date.Format("2006-01-02"), daysAhead, maxForecastDaysAhead)
	default:
		forecastsByLoc, wxErr = e.Forecasts.Forecasts()
	}

	return decide(now, w, candidates, forecastsByLoc, wxErr), nil
}

// calendarDays counts the dates from one day to another. Subtracting local
// midnights would come up short across the spring clock change (a 23h day).
func calendarDays(from, to time.Time) int {
	utc := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	return int(utc(to).Sub(utc(from)).Hours() / 24)
}

// decide applies the deploy/no-action rule for a single window, given its
// historical candidates and a shared map of already-fetched forecasts.
func decide(now time.Time, w window, candidates []Candidate, forecastsByLoc map[int]weather.LocationForecast, wxErr error) Recommendation {
	rec := Recommendation{
		GeneratedAt: now,
		TargetDate:  w.Date,
		WindowLabel: w.Label,
		IsNow:       w.IsNow,
	}

	if len(candidates) == 0 {
		rec.Action = ActionNoAction
		rec.Headline = "No historical pattern for this window"
		rec.Reasoning = "There isn't enough historical trip data for this weekday/hour combination to make a confident call."
		rec.ConfidenceNote = "No matching historical rows were found; treat this as a cold-start gap, not a signal of low demand."
		return rec
	}

	outlooks := make(map[int]WeatherOutlook, len(candidates))
	for _, c := range candidates {
		outlooks[c.AreaID] = WeatherOutlook{Condition: "unknown", Multiplier: 1.0, ForecastMissing: true}
	}
	if wxErr == nil {
		for _, c := range candidates {
			if fc, ok := forecastsByLoc[c.AreaID]; ok {
				outlooks[c.AreaID] = summarizeWindow(fc, w.Date, w.HourStart, w.HourEnd)
			}
		}
	}

	// Rank by weather-adjusted demand. The sort is stable, so ties keep
	// baseline order.
	ranked := append([]Candidate(nil), candidates...)
	for i := range ranked {
		ranked[i].WeatherMultiplier = outlooks[ranked[i].AreaID].Multiplier
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].AvgTripsPerDay*ranked[i].WeatherMultiplier >
			ranked[j].AvgTripsPerDay*ranked[j].WeatherMultiplier
	})
	best := ranked[0]
	bestOutlook := outlooks[best.AreaID]
	rec.TopCandidates = ranked[:min(len(ranked), evidenceRows)]

	rec.Area = &best
	rec.Weather = &bestOutlook

	switch {
	case wxErr != nil:
		rec.ConfidenceNote = fmt.Sprintf(
			"Live weather lookup failed (%v); this recommendation uses the historical baseline only.", wxErr)
	case bestOutlook.ForecastMissing:
		rec.ConfidenceNote = "Weather forecast did not cover this window; falling back to the historical baseline only."
	default:
		rec.ConfidenceNote = fmt.Sprintf(
			"Based on %d historical days matching this weekday and %s window (dataset spans Nov 2018-Sept 2022, sampled, not continuous). "+
				"Weather multiplier is a heuristic, not fitted to this dataset. No holiday/event data considered.",
			best.SampleDays, w.Label)
	}

	if bestOutlook.Multiplier >= deployMultiplierFloor && best.SampleDays >= minSampleDaysForAction {
		uplift := (bestOutlook.Multiplier - 1.0) * 100
		rec.Action = ActionDeployDrivers
		rec.Headline = fmt.Sprintf("Deploy additional drivers to %s", best.AreaName)
		rec.Reasoning = fmt.Sprintf(
			"%s normally sees about %.1f trips/day in this window (%d historical matches). "+
				"Forecast shows %s in the same window, historically associated with roughly %.0f%% higher demand.",
			best.AreaName, best.AvgTripsPerDay, best.SampleDays, bestOutlook.Condition, uplift)
	} else {
		rec.Action = ActionNoAction
		rec.Headline = "No reallocation needed"
		rec.Reasoning = fmt.Sprintf(
			"%s is the highest-demand area for this weekday/window at ~%.1f trips/day (%d historical matches), "+
				"and the forecast (%s) is not expected to push demand materially above baseline.",
			best.AreaName, best.AvgTripsPerDay, best.SampleDays, bestOutlook.Condition)
	}

	return rec
}

// topCandidates runs the core ranking query: average historical trips/day
// for areas matching this weekday and hour window, normalized by the number
// of distinct days actually observed (so a 1-week sample isn't compared
// unfairly against a 50-week one). It returns only the areas eligible to be
// ranked against the forecast.
func topCandidates(db *sql.DB, weekday, hourStart, hourEnd int) ([]Candidate, error) {
	rows, err := db.Query(`
		SELECT
			t.pickup_community_area,
			ca.name,
			ca.centroid_lat,
			ca.centroid_lon,
			COUNT(DISTINCT date(t.trip_start_timestamp)) AS sample_days,
			CAST(COUNT(*) AS REAL) / COUNT(DISTINCT date(t.trip_start_timestamp)) AS avg_trips_per_day,
			AVG(t.trip_total) AS avg_fare
		FROM trips t
		JOIN community_areas ca ON ca.id = t.pickup_community_area
		WHERE CAST(strftime('%w', t.trip_start_timestamp) AS INTEGER) = ?
		  AND CAST(strftime('%H', t.trip_start_timestamp) AS INTEGER) BETWEEN ? AND ?
		GROUP BY t.pickup_community_area, ca.name, ca.centroid_lat, ca.centroid_lon
		ORDER BY avg_trips_per_day DESC, t.pickup_community_area`, weekday, hourStart, hourEnd)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Candidate
	for rows.Next() {
		var c Candidate
		var avgFare sql.NullFloat64
		if err := rows.Scan(&c.AreaID, &c.AreaName, &c.Lat, &c.Lon, &c.SampleDays, &c.AvgTripsPerDay, &avgFare); err != nil {
			return nil, err
		}
		c.AvgFare = avgFare.Float64
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return eligible(out), nil
}

// eligible trims areas (sorted by baseline, highest first) to those worth
// ranking against the forecast: every area that could still come out on top
// under the largest weather multiplier, and at least evidenceRows of them.
// Areas with too little history are left out so a one-off busy day can't
// displace a well-supported area, unless no area has enough history.
func eligible(all []Candidate) []Candidate {
	var pool []Candidate
	for _, c := range all {
		if c.SampleDays >= minSampleDaysForAction {
			pool = append(pool, c)
		}
	}
	if len(pool) == 0 {
		pool = all
	}

	n := 0
	for n < len(pool) && (n < evidenceRows || pool[n].AvgTripsPerDay*maxWeatherMultiplier > pool[0].AvgTripsPerDay) {
		n++
	}
	return pool[:n]
}

// summarizeWindow reduces an hourly forecast down to the worst conditions
// expected inside [hourStart, hourEnd] on the given date, and maps that to a
// demand multiplier. The thresholds are a reasonable heuristic (rideshare
// demand is well documented to rise in rain/snow), not derived from this
// dataset.
func summarizeWindow(fc weather.LocationForecast, date time.Time, hourStart, hourEnd int) WeatherOutlook {
	var o WeatherOutlook
	found := false
	for _, h := range fc.Hours {
		if h.Time.Year() != date.Year() || h.Time.Month() != date.Month() || h.Time.Day() != date.Day() {
			continue
		}
		if h.Time.Hour() < hourStart || h.Time.Hour() > hourEnd {
			continue
		}
		found = true
		if h.PrecipitationMM > o.MaxPrecipMM {
			o.MaxPrecipMM = h.PrecipitationMM
		}
		if h.PrecipitationProb > o.MaxPrecipProb {
			o.MaxPrecipProb = h.PrecipitationProb
		}
		if h.SnowfallCM > o.MaxSnowCM {
			o.MaxSnowCM = h.SnowfallCM
		}
	}
	if !found {
		o.ForecastMissing = true
		o.Condition = "unknown"
		o.Multiplier = 1.0
		return o
	}

	switch {
	case o.MaxSnowCM > 0:
		o.Condition = "snow"
		o.Multiplier = snowMultiplier
	case o.MaxPrecipProb >= 60 || o.MaxPrecipMM >= 1.0:
		o.Condition = "heavy rain"
		o.Multiplier = heavyRainMultiplier
	case o.MaxPrecipProb >= 30 || o.MaxPrecipMM >= 0.2:
		o.Condition = "light rain"
		o.Multiplier = lightRainMultiplier
	default:
		o.Condition = "clear/dry"
		o.Multiplier = clearMultiplier
	}
	return o
}
