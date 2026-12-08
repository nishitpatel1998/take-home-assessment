// Package citytime is the operating city's wall clock. The trip data, the
// forecast and the 4-hour blocks are all in Chicago time, whatever zone the
// machine running the server is set to.
package citytime

import (
	"time"
	_ "time/tzdata" // embed the zone database: Windows has none Go can read
)

// Location is America/Chicago.
var Location = mustLoad("America/Chicago")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Now is the current time in Chicago.
func Now() time.Time { return time.Now().In(Location) }
