import { useState } from 'react';
import { fetchOutlookForDate } from '../api';
import { BLOCKS } from '../types';
import type { Recommendation } from '../types';
import RecommendationCard from './RecommendationCard';

export default function CustomDateCheck() {
  const [date, setDate] = useState('');
  const [hour, setHour] = useState(BLOCKS[0].value);
  const [rec, setRec] = useState<Recommendation | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  async function handleCheck() {
    if (!date) {
      setError('Pick a date first.');
      setRec(null);
      return;
    }
    setLoading(true);
    setError(null);
    setRec(null);
    try {
      const result = await fetchOutlookForDate(date, hour);
      setRec(result);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  return (
    <section className="custom-check">
      <h2 className="section-title">Check a specific date</h2>
      <div className="custom-form">
        <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
        <select value={hour} onChange={(e) => setHour(Number(e.target.value))}>
          {BLOCKS.map((b) => (
            <option key={b.value} value={b.value}>
              {b.label}
            </option>
          ))}
        </select>
        <button onClick={handleCheck}>Check</button>
      </div>
      <div className="custom-result">
        {loading && <p className="muted">Loading...</p>}
        {error && (
          <div className="card card-deploy">
            <p className="error">Could not load recommendation: {error}</p>
          </div>
        )}
        {rec && <RecommendationCard rec={rec} />}
      </div>
    </section>
  );
}
