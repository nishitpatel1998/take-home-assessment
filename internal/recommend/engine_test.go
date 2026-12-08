package recommend

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	opsdb "opsroom/internal/db"
	"opsroom/internal/weather"
)

// fakeWeather lets tests control forecast conditions and simulate API failure.
type fakeWeather struct {
	forecasts map[int]weather.LocationForecast
	err       error
}

func (f fakeWeather) Forecasts() (map[int]weather.LocationForecast, error) {
	return f.forecasts, f.err
}

func clearHour(id int, baseDate time.Time, hour int) weather.HourlyPoint {
	return weather.HourlyPoint{Time: time.Date(baseDate.Year(), baseDate.Month(), baseDate.Day(), hour, 0, 0, 0, time.Local)}
}

func rainyHour(baseDate time.Time, hour int) weather.HourlyPoint {
	return weather.HourlyPoint{
		Time:              time.Date(baseDate.Year(), baseDate.Month(), baseDate.Day(), hour, 0, 0, 0, time.Local),
		PrecipitationMM:   2.0,
		PrecipitationProb: 80,
	}
}

// setupTestDB creates an in-memory SQLite DB, seeds two areas with distinct
// baseline demand for Monday 09:00-12:00, so the ranking query has a clear
// winner to find.
func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := opsdb.Open(":memory:")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	exec := func(q string, args ...any) {
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}

	exec(`INSERT INTO community_areas (id, name, centroid_lat, centroid_lon) VALUES (1, 'Loop', 41.88, -87.63)`)
	exec(`INSERT INTO community_areas (id, name, centroid_lat, centroid_lon) VALUES (2, 'Austin', 41.89, -87.76)`)

	// Distinct historical Mondays (none the same date as mondayNow, 2024-01-15),
	// enough days to clear the engine's minimum-sample-size floor.
	historicalMondays := []int{1, 8, 22}

	// Area 1 (Loop): 10 trips/day across 3 Mondays in the 09-12 window = high baseline.
	for _, day := range historicalMondays {
		for i := 0; i < 10; i++ {
			exec(`INSERT INTO trips (trip_id, pickup_community_area, trip_start_timestamp, trip_total, pickup_lat, pickup_lon)
			      VALUES (?, 1, ?, 10.0, 41.88, -87.63)`,
				idFor(1, day, i), opsdb.TimeToSQLite(fixedMonday(day, 10)))
		}
	}
	// Area 2 (Austin): 2 trips/day across the same 3 Mondays = low baseline.
	for _, day := range historicalMondays {
		for i := 0; i < 2; i++ {
			exec(`INSERT INTO trips (trip_id, pickup_community_area, trip_start_timestamp, trip_total, pickup_lat, pickup_lon)
			      VALUES (?, 2, ?, 10.0, 41.89, -87.76)`,
				idFor(2, day, i), opsdb.TimeToSQLite(fixedMonday(day, 10)))
		}
	}

	return database
}

func idFor(area, day, i int) string {
	return time.Date(2024, 1, day, 0, 0, 0, i, time.UTC).Format("20060102-150405.000000000") + "-a" + string(rune('0'+area))
}

// fixedMonday returns 2024-01-<day> (a Monday) at the given hour.
func fixedMonday(day, hour int) time.Time {
	return time.Date(2024, 1, day, hour, 0, 0, 0, time.UTC)
}

func mondayNow() time.Time {
	// 2024-01-15 is a Monday.
	return time.Date(2024, 1, 15, 9, 30, 0, 0, time.UTC)
}

func TestEngine_DeploysWhenBaselineHighAndWeatherBad(t *testing.T) {
	database := setupTestDB(t)
	wx := fakeWeather{forecasts: map[int]weather.LocationForecast{
		1: {LocationID: 1, Hours: []weather.HourlyPoint{rainyHour(mondayNow(), 9), rainyHour(mondayNow(), 10)}},
		2: {LocationID: 2, Hours: []weather.HourlyPoint{clearHour(2, mondayNow(), 9), clearHour(2, mondayNow(), 10)}},
	}}

	eng := &Engine{DB: database, Forecasts: wx, Now: mondayNow}
	rec, err := eng.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if rec.Action != ActionDeployDrivers {
		t.Fatalf("expected deploy_drivers, got %s", rec.Action)
	}
	if rec.Area == nil || rec.Area.AreaName != "Loop" {
		t.Fatalf("expected Loop (highest baseline + bad weather) to be picked, got %+v", rec.Area)
	}
}

func TestEngine_NoActionWhenWeatherClear(t *testing.T) {
	database := setupTestDB(t)
	wx := fakeWeather{forecasts: map[int]weather.LocationForecast{
		1: {LocationID: 1, Hours: []weather.HourlyPoint{clearHour(1, mondayNow(), 9), clearHour(1, mondayNow(), 10)}},
		2: {LocationID: 2, Hours: []weather.HourlyPoint{clearHour(2, mondayNow(), 9), clearHour(2, mondayNow(), 10)}},
	}}

	eng := &Engine{DB: database, Forecasts: wx, Now: mondayNow}
	rec, err := eng.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if rec.Action != ActionNoAction {
		t.Fatalf("expected no_action with clear weather, got %s", rec.Action)
	}
	if rec.Area == nil || rec.Area.AreaName != "Loop" {
		t.Fatalf("expected Loop to still be cited as the top baseline area, got %+v", rec.Area)
	}
}

func TestEngine_FallsBackWhenWeatherAPIFails(t *testing.T) {
	database := setupTestDB(t)
	wx := fakeWeather{err: errors.New("connection refused")}

	eng := &Engine{DB: database, Forecasts: wx, Now: mondayNow}
	rec, err := eng.Generate()
	if err != nil {
		t.Fatalf("Generate should not error on weather failure, got: %v", err)
	}

	if rec.Area == nil || rec.Area.AreaName != "Loop" {
		t.Fatalf("expected baseline-only fallback to still pick Loop, got %+v", rec.Area)
	}
	if rec.ConfidenceNote == "" {
		t.Fatal("expected confidence note to explain the degraded weather fetch")
	}
}

func TestEngine_DoesNotDeployOnTooLittleHistory(t *testing.T) {
	database := setupTestDB(t)
	// Leaves 2 matching Mondays, one short of the minimum.
	if _, err := database.Exec(`DELETE FROM trips WHERE date(trip_start_timestamp) = '2024-01-22'`); err != nil {
		t.Fatalf("delete trips: %v", err)
	}
	wx := fakeWeather{forecasts: map[int]weather.LocationForecast{
		1: {LocationID: 1, Hours: []weather.HourlyPoint{rainyHour(mondayNow(), 9)}},
		2: {LocationID: 2, Hours: []weather.HourlyPoint{rainyHour(mondayNow(), 9)}},
	}}

	eng := &Engine{DB: database, Forecasts: wx, Now: mondayNow}
	rec, err := eng.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if rec.Action != ActionNoAction {
		t.Fatalf("expected no_action despite rain, got %s", rec.Action)
	}
}

func TestEngine_ReturnsErrorWhenDatabaseFails(t *testing.T) {
	database := setupTestDB(t)
	database.Close()

	eng := &Engine{DB: database, Forecasts: fakeWeather{}, Now: mondayNow}
	if _, err := eng.Generate(); err == nil {
		t.Fatal("expected an error when the database is unavailable, got nil")
	}
}
