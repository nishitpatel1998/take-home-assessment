import { useEffect, useState } from 'react';
import { fetchOutlook } from './api';
import type { Outlook } from './types';
import RecommendationCard from './components/RecommendationCard';
import Timeline from './components/Timeline';
import CustomDateCheck from './components/CustomDateCheck';

export default function App() {
  const [outlook, setOutlook] = useState<Outlook | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true);
    setError(null);
    try {
      const result = await fetchOutlook();
      setOutlook(result);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    load();
  }, []);

  return (
    <>
      <header>
        <h1>Ops Control Room</h1>
        <span className="muted">
          {outlook
            ? `Generated ${new Date(outlook.generated_at).toLocaleString(undefined, {
                timeZone: 'America/Chicago',
              })} Chicago time`
            : ''}
        </span>
      </header>

      <main>
        {loading && <p className="muted">Loading recommendation...</p>}
        {error && (
          <div className="card card-deploy">
            <p className="error">Could not load recommendation: {error}</p>
          </div>
        )}
        {outlook && !loading && (
          <>
            <RecommendationCard rec={outlook.now} />
            <Timeline title="Later today" recs={outlook.upcoming_today} />
            <Timeline title="Tomorrow" recs={outlook.tomorrow} />
            <button onClick={load}>Refresh</button>
          </>
        )}
      </main>

      <CustomDateCheck />
    </>
  );
}
