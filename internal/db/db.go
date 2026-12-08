package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// TimeToSQLite formats t the way SQLite's date/time functions (strftime,
// date, ...) reliably parse across SQLite versions: "YYYY-MM-DD HH:MM:SS",
// UTC, no "T" separator and no trailing zone suffix. The modernc.org/sqlite
// driver otherwise binds time.Time as RFC3339 (with "T"/"Z"), which older
// SQLite builds' strftime silently fails to parse.
func TimeToSQLite(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05")
}

//go:embed schema.sql
var schemaSQL string

// Open opens (creating if needed) the SQLite database at path and applies
// the schema. Safe to call every time the server starts: CREATE TABLE IF
// NOT EXISTS makes it idempotent. Pass ":memory:" for an ephemeral DB, e.g.
// in tests.
func Open(path string) (*sql.DB, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	// journal_mode=WAL lets readers keep running while a writer is active,
	// instead of a writer blocking every concurrent read (SQLite's default
	// rollback journal). busy_timeout makes a write that does collide with
	// another in-flight write retry for up to 5s instead of failing
	// immediately with SQLITE_BUSY - relevant mainly under concurrent load.
	dsn := path + sep + "_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	conn.SetMaxOpenConns(1) // SQLite: keep it simple, avoid writer-lock contention
	if _, err := conn.Exec(schemaSQL); err != nil {
		conn.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return conn, nil
}
