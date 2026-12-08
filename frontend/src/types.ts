export interface Candidate {
  area_name: string;
  avg_trips_per_day: number;
  sample_days: number;
  weather_multiplier: number;
}

export interface Weather {
  condition: string;
  max_precip_mm: number;
  max_precip_prob: number;
  max_snow_cm: number;
  multiplier: number;
}

export type Action = 'deploy_drivers' | 'no_action';

export interface Recommendation {
  window_label: string;
  is_now: boolean;
  action: Action;
  headline: string;
  reasoning: string;
  area_name?: string;
  weather?: Weather;
  confidence_note: string;
  top_candidates: Candidate[];
}

export interface Outlook {
  generated_at: string;
  now: Recommendation;
  upcoming_today: Recommendation[];
  tomorrow: Recommendation[];
}

export const BLOCKS: { value: number; label: string }[] = [
  { value: 0, label: 'Late night (12-4am)' },
  { value: 4, label: 'Early morning (4-8am)' },
  { value: 8, label: 'Morning (8am-12pm)' },
  { value: 12, label: 'Midday (12-4pm)' },
  { value: 16, label: 'Afternoon (4-8pm)' },
  { value: 20, label: 'Evening (8pm-12am)' },
];
