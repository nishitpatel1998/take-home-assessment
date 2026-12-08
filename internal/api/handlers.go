// Package api exposes the recommendation engine over HTTP.
package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"opsroom/internal/recommend"
)

type Server struct {
	Engine *recommend.Engine
}

func NewServer(engine *recommend.Engine) *Server {
	return &Server{Engine: engine}
}

type candidateDTO struct {
	AreaName          string  `json:"area_name"`
	AvgTripsPerDay    float64 `json:"avg_trips_per_day"`
	SampleDays        int     `json:"sample_days"`
	WeatherMultiplier float64 `json:"weather_multiplier"`
}

type weatherDTO struct {
	Condition     string  `json:"condition"`
	MaxPrecipMM   float64 `json:"max_precip_mm"`
	MaxPrecipProb float64 `json:"max_precip_prob"`
	MaxSnowCM     float64 `json:"max_snow_cm"`
	Multiplier    float64 `json:"multiplier"`
}

type recommendationDTO struct {
	WindowLabel    string         `json:"window_label"`
	IsNow          bool           `json:"is_now"`
	Action         string         `json:"action"`
	Headline       string         `json:"headline"`
	Reasoning      string         `json:"reasoning"`
	AreaName       string         `json:"area_name,omitempty"`
	Weather        *weatherDTO    `json:"weather,omitempty"`
	ConfidenceNote string         `json:"confidence_note"`
	TopCandidates  []candidateDTO `json:"top_candidates"`
}

type outlookDTO struct {
	GeneratedAt   time.Time           `json:"generated_at"`
	Now           recommendationDTO   `json:"now"`
	UpcomingToday []recommendationDTO `json:"upcoming_today"`
	Tomorrow      []recommendationDTO `json:"tomorrow"`
}

// HandleOutlook returns the current recommendation plus the outlook for the
// rest of today and tomorrow. The engine caches this for a short TTL and
// logs the current recommendation to the audit table once per actual
// recompute (see Engine.CachedOutlook), not once per request - so this
// handler itself stays a thin wrapper with no caching or logging logic of
// its own.
func (s *Server) HandleOutlook(w http.ResponseWriter, r *http.Request) {
	outlook, err := s.Engine.CachedOutlook()
	if err != nil {
		http.Error(w, "failed to generate recommendation", http.StatusInternalServerError)
		log.Printf("generate outlook: %v", err)
		return
	}

	dto := outlookDTO{
		GeneratedAt:   outlook.GeneratedAt,
		Now:           toDTO(outlook.Now),
		UpcomingToday: toDTOs(outlook.UpcomingToday),
		Tomorrow:      toDTOs(outlook.Tomorrow),
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(dto); err != nil {
		log.Printf("encode response: %v", err)
	}
}

// HandleOutlookForDate computes a recommendation for an arbitrary date and
// time-of-day block, e.g. /api/outlook/date?date=2026-12-25&hour=16. It is
// not logged to the recommendations audit table - that table is reserved
// for the actual "right now" decision from HandleOutlook, not exploratory
// what-if queries.
func (s *Server) HandleOutlookForDate(w http.ResponseWriter, r *http.Request) {
	dateStr := r.URL.Query().Get("date")
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		http.Error(w, "invalid or missing 'date' query param, expected YYYY-MM-DD", http.StatusBadRequest)
		return
	}

	hourStart, err := strconv.Atoi(r.URL.Query().Get("hour"))
	if err != nil || !recommend.IsValidBlockStart(hourStart) {
		http.Error(w, "invalid or missing 'hour' query param, expected one of 0,4,8,12,16,20", http.StatusBadRequest)
		return
	}

	rec, err := s.Engine.GenerateForDate(date, hourStart)
	if err != nil {
		http.Error(w, "failed to generate recommendation", http.StatusInternalServerError)
		log.Printf("generate for date: %v", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(toDTO(rec)); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func toDTOs(recs []recommend.Recommendation) []recommendationDTO {
	out := make([]recommendationDTO, len(recs))
	for i, r := range recs {
		out[i] = toDTO(r)
	}
	return out
}

func toDTO(rec recommend.Recommendation) recommendationDTO {
	dto := recommendationDTO{
		WindowLabel:    rec.WindowLabel,
		IsNow:          rec.IsNow,
		Action:         string(rec.Action),
		Headline:       rec.Headline,
		Reasoning:      rec.Reasoning,
		ConfidenceNote: rec.ConfidenceNote,
	}
	if rec.Area != nil {
		dto.AreaName = rec.Area.AreaName
	}
	if rec.Weather != nil {
		dto.Weather = &weatherDTO{
			Condition:     rec.Weather.Condition,
			MaxPrecipMM:   rec.Weather.MaxPrecipMM,
			MaxPrecipProb: rec.Weather.MaxPrecipProb,
			MaxSnowCM:     rec.Weather.MaxSnowCM,
			Multiplier:    rec.Weather.Multiplier,
		}
	}
	for _, c := range rec.TopCandidates {
		dto.TopCandidates = append(dto.TopCandidates, candidateDTO{
			AreaName:          c.AreaName,
			AvgTripsPerDay:    c.AvgTripsPerDay,
			SampleDays:        c.SampleDays,
			WeatherMultiplier: c.WeatherMultiplier,
		})
	}
	return dto
}
