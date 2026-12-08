package recommend

import (
	"testing"

	"opsroom/internal/weather"
)

func TestEligible(t *testing.T) {
	area := func(id, days int, avg float64) Candidate {
		return Candidate{AreaID: id, SampleDays: days, AvgTripsPerDay: avg}
	}
	got := eligible([]Candidate{
		area(99, 1, 20), // too little history: ignored, and doesn't set the cutoff
		area(1, 10, 10), area(2, 10, 9), area(3, 10, 8), area(4, 10, 8), area(5, 10, 7),
		area(6, 10, 7), // sixth, but 7 x 1.6 beats 10
		area(7, 10, 6), // 6 x 1.6 = 9.6 can never beat 10
	})
	if len(got) != 6 || got[0].AreaID != 1 || got[5].AreaID != 6 {
		t.Fatalf("expected areas 1-6, got %+v", got)
	}

	if thin := eligible([]Candidate{area(1, 1, 3)}); len(thin) != 1 {
		t.Fatalf("with no well-sampled area, keep what there is: got %+v", thin)
	}
}

func TestDecide_AreaOutsideBaselineTopFiveCanWinOnWeather(t *testing.T) {
	now := mondayNow()
	w := window{Date: now, HourStart: 8, HourEnd: 11}

	var candidates []Candidate
	for id, avg := range []float64{10, 9.5, 9, 8.5, 8, 7.5} {
		candidates = append(candidates, Candidate{AreaID: id + 1, SampleDays: 10, AvgTripsPerDay: avg})
	}
	forecasts := map[int]weather.LocationForecast{}
	for id := 1; id <= 5; id++ {
		forecasts[id] = weather.LocationForecast{Hours: []weather.HourlyPoint{clearHour(id, now, 9)}}
	}
	forecasts[6] = weather.LocationForecast{Hours: []weather.HourlyPoint{rainyHour(now, 9)}}

	rec := decide(now, w, candidates, forecasts, nil)

	if rec.Action != ActionDeployDrivers || rec.Area.AreaID != 6 {
		t.Fatalf("expected deploy to area 6 (7.5 x 1.4 > 10), got %s %+v", rec.Action, rec.Area)
	}
	if len(rec.TopCandidates) != evidenceRows || rec.TopCandidates[0].AreaID != 6 {
		t.Fatalf("expected %d evidence rows led by the chosen area, got %+v", evidenceRows, rec.TopCandidates)
	}
}
