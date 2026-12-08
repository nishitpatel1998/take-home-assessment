package recommend

import (
	"testing"
	"time"

	"opsroom/internal/citytime"
)

func TestNew_UsesChicagoClock(t *testing.T) {
	if got := New(nil, nil).Now().Location().String(); got != "America/Chicago" {
		t.Fatalf("engine clock is in %s, want America/Chicago", got)
	}
}

func TestBuildWindows_InstantIsReadAsChicagoTime(t *testing.T) {
	// 02:30 on the 16th in UTC (08:00 in India) is 20:30 on the 15th in Chicago.
	now := time.Date(2024, 1, 16, 2, 30, 0, 0, time.UTC).In(citytime.Location)

	today, _ := buildWindows(now)

	if len(today) != 1 || !today[0].IsNow || today[0].HourStart != 20 || today[0].Date.Day() != 15 {
		t.Fatalf("expected only the 8pm block of the 15th, got %+v", today)
	}
}

func TestCalendarDays_AcrossSpringClockChange(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, citytime.Location) }

	if got := calendarDays(day(7), day(9)); got != 2 {
		t.Fatalf("calendarDays = %d, want 2", got)
	}
}
