import type { Recommendation } from '../types';

export default function RecommendationCard({ rec }: { rec: Recommendation }) {
  const isDeploy = rec.action === 'deploy_drivers';

  return (
    <div className={`card ${isDeploy ? 'card-deploy' : 'card-ok'}`}>
      <p className="muted window-label">{rec.window_label}</p>
      <p className="headline">{rec.headline}</p>
      <p className="reasoning">{rec.reasoning}</p>

      <div className="evidence">
        <h3>Supporting evidence</h3>
        <p className="muted weather-line">
          {rec.weather ? (
            <>
              Forecast for this window: <strong>{rec.weather.condition}</strong>{' '}
              (precip {rec.weather.max_precip_mm.toFixed(1)}mm, prob{' '}
              {rec.weather.max_precip_prob.toFixed(0)}%, snow {rec.weather.max_snow_cm.toFixed(1)}cm)
              &mdash; demand multiplier {rec.weather.multiplier.toFixed(2)}x
            </>
          ) : (
            'No weather data available for this window.'
          )}
        </p>
        <table>
          <thead>
            <tr>
              <th>Area (ranked by weather-adjusted demand)</th>
              <th>Avg trips/day</th>
              <th>Weather</th>
              <th>Days sampled</th>
            </tr>
          </thead>
          <tbody>
            {rec.top_candidates.length === 0 ? (
              <tr>
                <td colSpan={4}>No candidates found.</td>
              </tr>
            ) : (
              rec.top_candidates.map((c) => (
                <tr key={c.area_name}>
                  <td>{c.area_name}</td>
                  <td>{c.avg_trips_per_day.toFixed(1)}</td>
                  <td>{c.weather_multiplier.toFixed(2)}x</td>
                  <td>{c.sample_days}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      <p className="caveat">&#9888; What could make this wrong: {rec.confidence_note}</p>
    </div>
  );
}
