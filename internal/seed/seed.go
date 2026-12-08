// Package seed loads the raw Chicago TNP-style trips CSV into the trips
// table, cleaning the rows that matter to the recommendation engine along
// the way.
package seed

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"opsroom/internal/areas"
	"opsroom/internal/db"
)

const timestampLayout = "2006-01-02T15:04:05.000"

// Result reports how a seed run went, for operator visibility.
type Result struct {
	RowsRead    int
	RowsLoaded  int
	RowsSkipped int
}

// chicago bounding box, used as a sanity check against corrupted rows.
const (
	minLat, maxLat = 41.6, 42.1
	minLon, maxLon = -87.95, -87.5
)

// FromCSV reads csvPath and inserts valid rows into the trips table, then
// (re)builds community_areas from the trips that were loaded.
func FromCSV(database *sql.DB, csvPath string) (Result, error) {
	f, err := os.Open(csvPath)
	if err != nil {
		return Result{}, fmt.Errorf("open csv: %w", err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1 // some rows in the source file are short; validate manually

	header, err := r.Read()
	if err != nil {
		return Result{}, fmt.Errorf("read header: %w", err)
	}
	col := indexHeader(header)

	tx, err := database.Begin()
	if err != nil {
		return Result{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM trips"); err != nil {
		return Result{}, fmt.Errorf("clear trips: %w", err)
	}

	stmt, err := tx.Prepare(`
		INSERT OR IGNORE INTO trips
			(trip_id, pickup_community_area, trip_start_timestamp, trip_total, pickup_lat, pickup_lon)
		VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return Result{}, fmt.Errorf("prepare insert: %w", err)
	}
	defer stmt.Close()

	var res Result
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// A handful of rows in this dataset are genuinely malformed
			// (unescaped quotes shift columns). Skip and keep going rather
			// than aborting the whole load.
			res.RowsSkipped++
			continue
		}
		res.RowsRead++

		trip, ok := parseRow(row, col)
		if !ok {
			res.RowsSkipped++
			continue
		}

		if _, err := stmt.Exec(trip.id, trip.area, db.TimeToSQLite(trip.start), trip.total, trip.lat, trip.lon); err != nil {
			return Result{}, fmt.Errorf("insert trip: %w", err)
		}
		res.RowsLoaded++
	}

	if err := rebuildCommunityAreas(tx); err != nil {
		return Result{}, err
	}

	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("commit: %w", err)
	}
	return res, nil
}

type parsedTrip struct {
	id    string
	area  int
	start time.Time
	total float64
	lat   float64
	lon   float64
}

func parseRow(row []string, col map[string]int) (parsedTrip, bool) {
	get := func(name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return ""
		}
		return row[i]
	}

	areaStr := get("pickup_community_area")
	area, err := strconv.Atoi(areaStr)
	if err != nil || area < 1 || area > 77 {
		return parsedTrip{}, false
	}

	start, err := time.Parse(timestampLayout, get("trip_start_timestamp"))
	if err != nil {
		return parsedTrip{}, false
	}

	lat, err1 := strconv.ParseFloat(get("pickup_centroid_latitude"), 64)
	lon, err2 := strconv.ParseFloat(get("pickup_centroid_longitude"), 64)
	if err1 != nil || err2 != nil || lat < minLat || lat > maxLat || lon < minLon || lon > maxLon {
		return parsedTrip{}, false
	}

	total, _ := strconv.ParseFloat(get("trip_total"), 64) // optional; 0 if missing/garbled

	id := get("trip_id")
	if id == "" {
		return parsedTrip{}, false
	}

	return parsedTrip{id: id, area: area, start: start, total: total, lat: lat, lon: lon}, true
}

func indexHeader(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, name := range header {
		m[name] = i
	}
	return m
}

// rebuildCommunityAreas derives each area's centroid from the trips just
// loaded (a real SQL aggregation, not a hardcoded coordinate) and attaches
// the known community area name.
func rebuildCommunityAreas(tx *sql.Tx) error {
	if _, err := tx.Exec("DELETE FROM community_areas"); err != nil {
		return fmt.Errorf("clear community_areas: %w", err)
	}

	rows, err := tx.Query(`
		SELECT pickup_community_area, AVG(pickup_lat), AVG(pickup_lon)
		FROM trips
		GROUP BY pickup_community_area`)
	if err != nil {
		return fmt.Errorf("aggregate centroids: %w", err)
	}
	defer rows.Close()

	insert, err := tx.Prepare(`
		INSERT INTO community_areas (id, name, centroid_lat, centroid_lon)
		VALUES (?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare community_areas insert: %w", err)
	}
	defer insert.Close()

	for rows.Next() {
		var id int
		var lat, lon float64
		if err := rows.Scan(&id, &lat, &lon); err != nil {
			return fmt.Errorf("scan centroid: %w", err)
		}
		if _, err := insert.Exec(id, areas.Name(id), lat, lon); err != nil {
			return fmt.Errorf("insert community_area: %w", err)
		}
	}
	return rows.Err()
}
