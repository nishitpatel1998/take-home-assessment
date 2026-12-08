import type { Recommendation } from '../types';

export default function Timeline({ title, recs }: { title: string; recs: Recommendation[] }) {
  if (recs.length === 0) return null;

  return (
    <>
      <h2 className="section-title">{title}</h2>
      <ul className="timeline">
        {recs.map((r) => {
          const isDeploy = r.action === 'deploy_drivers';
          return (
            <li className="timeline-row" key={r.window_label}>
              <span className={`badge ${isDeploy ? 'badge-deploy' : 'badge-ok'}`}>
                {isDeploy ? 'Deploy' : 'No action'}
              </span>
              <span className="timeline-label">{r.window_label.replace(/\s*·\s*(today|tomorrow)$/, '')}</span>
              <span className="timeline-headline">{r.headline}</span>
            </li>
          );
        })}
      </ul>
    </>
  );
}
