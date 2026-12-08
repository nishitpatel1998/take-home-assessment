# OpsRoom: Operations Control Room (prototype)

A decision tool for a ride-share operator. It answers one question: **should we send more drivers
somewhere, where, and why?** It combines historical Chicago trip data with the Open-Meteo weather
forecast.

## What it does

All times are Chicago time. The day is split into six 4-hour blocks, starting at midnight.

| View | Content |
|---|---|
| **Right now** | One card: **Deploy additional drivers to `<area>`** or **No reallocation needed**, with the reason, the forecast, the top 5 areas as evidence, and what could make the call wrong. |
| **Later today / Tomorrow** | One line per block: action and headline. |
| **Check a specific date** | The same card for any date and block. Weather applies from today to 15 days ahead; other dates use trip history only and say so. |

## Product Features

### For the operator

| Feature | Why it matters |
|---|---|
| **One clear recommendation** | Deploy drivers to a named area, or no reallocation needed. |
| **History combined with live weather** | Usual demand for that weekday and time, adjusted by the forecast. |
| **Weather-aware ranking** | Any area that rain or snow could push to first place is considered. |
| **Evidence and reasoning** | Shows why, with the top 5 areas and how many days of history back them. |
| **"What could make this wrong"** | States the uncertainty instead of hiding it. |
| **Look-ahead** | Later today, tomorrow, or any chosen date and time block. |

### Stability and system design

| Feature | What it protects against |
|---|---|
| **Background weather refresh** | Requests waiting on the weather service, and API calls growing with users. |
| **Fallback when weather fails** | An outage stopping the app: the last forecast is used for up to 2 hours, then history only, and the app says so. |
| **Dashboard caching** | Recalculating the same answer for every user. |
| **Block-aware cache expiry** | Showing a past time block as "right now", or keeping a failed result too long. |
| **History logging with a goroutine and channel** | Database writes delaying responses. |
| **SQLite WAL mode and busy timeout** | Reads and writes blocking or failing each other (limited benefit while the app uses one connection). |
| **Chicago time handling** | Wrong time blocks when the server is in another time zone. |
| **Input validation and error handling** | Bad requests or internal failures producing confusing results. |
| **Automated tests** | Regressions in decision rules, caching, weather fallback and time handling. |

## How a recommendation is made

1. **Baseline:** for the block's weekday and hours, average trips per day for each area.
2. **Shortlist:** areas with at least 3 days of history (all areas if none has that). Keep every
   area that could still come first under the largest weather boost, and at least 5.
3. **Weather boost,** from the worst forecast hour in the block:

   | Forecast | Boost |
   |---|---|
   | Any snow | 1.60 |
   | Rain chance 60%+ or 1.0 mm+ | 1.40 |
   | Rain chance 30%+ or 0.2 mm+ | 1.15 |
   | Dry or unavailable | 1.00 |

4. **Rank** by baseline x boost.
5. **Decide:** deploy only if the top area has a boost of at least 1.15 and 3 or more days of history.

## Run it

Needs Go 1.26 (Go 1.21+ downloads it automatically) and Node 20.19+ or 22.12+.

```bash
go run . -seed                       # load the CSV into data/ops.db (once)
cd frontend && npm install && npm run build && cd ..
go run .                             # http://localhost:8080
```

For front-end work, run `npm run dev` in `frontend/` alongside `go run .` and open
`http://localhost:5173`. Server flags: `-addr`, `-db`, `-csv`.

## Architecture

```
CSV ── seed ──▶ SQLite ──▶ recommendation engine ──▶ HTTP API ──▶ React page
                                    ▲
Open-Meteo ──▶ forecast store ──────┘   (refreshed in the background)
```

One Go program serves the API and the built front end (`web/dist`).

| Path | Responsibility |
|---|---|
| `internal/seed` | Load and validate the CSV |
| `internal/db` | SQLite setup and schema |
| `internal/weather` | Open-Meteo client |
| `internal/recommend` | Ranking, decision, cache, forecast store, history log |
| `internal/api` | HTTP handlers |
| `internal/citytime` | Chicago clock |
| `frontend` | React + TypeScript (Vite) |

### API

| Endpoint | Returns |
|---|---|
| `GET /api/outlook` | Right now, later today, tomorrow |
| `GET /api/outlook/date?date=YYYY-MM-DD&hour=H` | One block; `H` is 0, 4, 8, 12, 16 or 20 |

Invalid parameters return 400; internal failures return 500.

### Runtime behaviour

- **Weather:** one batched Open-Meteo call at startup and every 15 minutes covers every area that
  can be shortlisted. Requests never wait on it. A failed refresh keeps the last forecast for up to
  2 hours; after that, recommendations use history only and state why.
- **Cache:** `/api/outlook` is reused for up to 10 minutes and never past the current block.
  Errors and weather-less results are kept for 30 seconds. Date checks are not cached.
- **History:** each recalculation of `/api/outlook` records the "right now" decision in the
  background. SQLite runs in WAL mode with a 5-second busy timeout.

## Database

| Table | Contents |
|---|---|
| `trips` | Cleaned trips: id, pickup area, start time, trip total, pickup coordinates |
| `community_areas` | Area number, name, and centre point averaged from its trips |
| `recommendations` | History of "right now" decisions |

The core ranking query (`topCandidates` in `internal/recommend/engine.go`):

```sql
SELECT t.pickup_community_area, ca.name, ca.centroid_lat, ca.centroid_lon,
       COUNT(DISTINCT date(t.trip_start_timestamp)) AS sample_days,
       CAST(COUNT(*) AS REAL) / COUNT(DISTINCT date(t.trip_start_timestamp)) AS avg_trips_per_day,
       AVG(t.trip_total) AS avg_fare
FROM trips t
JOIN community_areas ca ON ca.id = t.pickup_community_area
WHERE CAST(strftime('%w', t.trip_start_timestamp) AS INTEGER) = ?          -- weekday
  AND CAST(strftime('%H', t.trip_start_timestamp) AS INTEGER) BETWEEN ? AND ?
GROUP BY t.pickup_community_area, ca.name, ca.centroid_lat, ca.centroid_lon
ORDER BY avg_trips_per_day DESC, t.pickup_community_area;
```

Dividing by distinct days compares areas by trips per day rather than raw totals. Shortlisting and
weather ranking happen in Go.

## Data

`chicago_mobility_raw.csv` has 100,000 rows in the shape of Chicago's ride-hail trip data. The
loader keeps rows with an area from 1 to 77, a valid start time and coordinates inside Chicago.

## Assumptions and limitations

- The data is a sample from 2018-2022. Compare areas by it; do not read trip counts as current demand.
- Trips per day counts only days on which the area had a trip, which flatters quiet areas.
- The weather boosts are assumptions, not fitted to the data.
- Holidays, events and driver supply are not considered, and the advice has not been backtested.
- Rain on a lower-ranked area does not trigger a deployment unless it overtakes the top area.
- Prototype scope: one process, no authentication, server timeouts, monitoring or history cleanup.
- The Weather Predictions and forecasts are subjective hence can hamper the results.

## Tests

```bash
go test ./...
```

No network or seeded database is needed. The tests cover the decision rules (including weather
failure, thin history and database failure), shortlisting, cache expiry, forecast fallback, Chicago
time handling and the weather client. The HTTP handlers, CSV loader and front end are not tested.

## Future Scope

Running several servers would raise these problems:

| Problem | Solution |
|---|---|
| Each server has its own SQLite file | Move to one shared Postgres database. |
| Each server has its own cache | Share one cache, such as Redis. |
| Each server fetches weather separately | Run a single weather collector that writes to the shared cache. |
| Each server records its own decisions | Let one scheduled job calculate and record the dashboard, with a unique key per time window to block duplicates. |

## AI Usage

### Which AI tools did you use, and what for?

- **Claude Code:** writing code and brainstorming.
- **ChatGPT:** brainstorming.

I treated this as a collaboration. I worked out with both the tools together at some point if felt like a new perspective is required on a particular topic/issue.I started with a basic version and then grew it towards the statement of work.

### Which important suggestions or outputs did you accept?

- **Fetching weather in the background.** This was a very good suggestion. No request has to wait
  for the weather service now, and more users don't mean more calls to it.
- **Recording history with a goroutine and a channel.** The response goes out without waiting for
  the database write.

Both came out of our discussion about what would happen as the number of users grew.

### What did you reject or substantially change, and why?

- **Ranking only the top 5 areas.** The first version picked the 5 historically busiest areas and
  only then applied the weather. An area just outside that list never got a chance, even if rain or
  snow would have put it first. I asked for the weather multiplier to be applied before the final
  ranking. It now covers every area that could still come out on top, which gives the same result as
  checking them all, without looking up weather for areas that cannot win.

### How did you review and validate the AI-generated code?

- Ran the application and used it, rather than relying on the code looking right.
- Asked for explanations of the parts that drive the result (the recommendation logic, the weather
  percentage, the SQL, the schema and the error handling) and questioned what didn't make sense.
- Checked behaviour with `go build`, `go vet`, `go test` and live server runs, including tests for
  failure cases such as a weather outage, too little history and an unavailable database.

### What incorrect assumptions or risks did the tools introduce?

- **Top 5 before weather,** described above. Fixed.
- **Time zone.** The code treated the computer's clock as Chicago time, so on a machine in India
  "right now" pointed to the wrong time block. Fixed.
- **Messy data.** The first explanation of the rejected CSV rows was wrong. About 45,600 of them are
  valid trips with their columns in a different order, and the loader still skips them.
- **Overconfident wording.** A deploy card says rain or snow is "historically associated" with higher
  demand. The percentage is an assumption, not something measured from this data. Still to be fixed.

The lesson for me: code can build, pass its tests and still rest on a wrong assumption, so I need to
question the reasoning and the data, not just the output.

### What did you find most technically challenging?

Optimising the system. I had to think hard about where it could break down or waste resources if the
number of operators grew significantly: the same answer being recalculated for everyone, requests
waiting on the weather service, and database writes holding up responses. Caching, the background
forecast and background logging address these. Running more than one server is still open (see
Future Scope).
