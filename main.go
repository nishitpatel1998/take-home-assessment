package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"opsroom/internal/api"
	"opsroom/internal/db"
	"opsroom/internal/recommend"
	"opsroom/internal/seed"
	"opsroom/internal/weather"
)

func main() {
	dbPath := flag.String("db", "data/ops.db", "path to the SQLite database file")
	csvPath := flag.String("csv", "chicago_mobility_raw.csv", "path to the raw trips CSV, used with -seed")
	doSeed := flag.Bool("seed", false, "load the CSV into the database and exit")
	addr := flag.String("addr", ":8080", "address to listen on")
	flag.Parse()

	if dir := filepath.Dir(*dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatalf("create db directory: %v", err)
		}
	}

	database, err := db.Open(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	if *doSeed {
		_, err := seed.FromCSV(database, *csvPath)
		if err != nil {
			log.Fatalf("seed: %v", err)
		}
		log.Printf("Seeding Successful")
		return
	}

	locations, err := recommend.CandidateLocations(database)
	if err != nil {
		log.Fatalf("collect candidate areas: %v", err)
	}
	forecasts := recommend.NewForecastStore(weather.NewClient(), locations)
	go forecasts.Run()
	log.Printf("refreshing weather in the background for %d candidate areas", len(locations))

	engine := recommend.New(database, forecasts)
	server := api.NewServer(engine)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/outlook", server.HandleOutlook)
	mux.HandleFunc("GET /api/outlook/date", server.HandleOutlookForDate)
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))

	log.Printf("OpsRoom listening on %s", *addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatal(err)
	}
}
