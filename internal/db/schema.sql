-- Historical trips, trimmed to the columns the recommendation engine needs.
CREATE TABLE IF NOT EXISTS trips (
    trip_id                TEXT PRIMARY KEY,
    pickup_community_area  INTEGER NOT NULL,
    trip_start_timestamp   DATETIME NOT NULL,
    trip_total             REAL,
    pickup_lat             REAL,
    pickup_lon             REAL
);

CREATE INDEX IF NOT EXISTS idx_trips_area_time
    ON trips (pickup_community_area, trip_start_timestamp);

-- One row per community area that actually appears in the trip data,
-- with its centroid derived from the trips themselves (see seed step).
CREATE TABLE IF NOT EXISTS community_areas (
    id            INTEGER PRIMARY KEY,
    name          TEXT NOT NULL,
    centroid_lat  REAL NOT NULL,
    centroid_lon  REAL NOT NULL
);

-- Audit log of every recommendation the engine has produced, so the
-- operator (or a future webhook/notifier) can see what was said and when.
CREATE TABLE IF NOT EXISTS recommendations (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    generated_at           DATETIME NOT NULL,
    target_date            DATE NOT NULL,
    action                 TEXT NOT NULL,      -- 'deploy_drivers' | 'no_action'
    community_area_id      INTEGER,
    headline               TEXT NOT NULL,
    reasoning              TEXT NOT NULL,
    baseline_trips_per_day REAL,
    weather_summary        TEXT,
    confidence_caveats     TEXT NOT NULL
);
