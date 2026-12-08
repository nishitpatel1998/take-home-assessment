import type { Outlook, Recommendation } from './types';

async function asJson<T>(resp: Response): Promise<T> {
  if (!resp.ok) {
    const text = await resp.text();
    throw new Error(text || `server returned ${resp.status}`);
  }
  return resp.json() as Promise<T>;
}

export function fetchOutlook(): Promise<Outlook> {
  return fetch('/api/outlook').then(asJson<Outlook>);
}

export function fetchOutlookForDate(date: string, hour: number): Promise<Recommendation> {
  const url = `/api/outlook/date?date=${encodeURIComponent(date)}&hour=${hour}`;
  return fetch(url).then(asJson<Recommendation>);
}
