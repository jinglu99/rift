import { planNote, planRows } from '../../shared/hub';
import type { ProjectPlan } from '../../shared/types';

// NewProjectPlan is what the user agrees to when a boss wants to make a project; it is changed by saying so.
export function NewProjectPlan({ plan }: { plan: ProjectPlan }) {
  return (
    <>
      <dl className="np">
        {planRows(plan).map((r) => (
          <div key={r.label}>
            <dt>{r.label}</dt>
            <dd>
              {r.text}
              {r.more && (
                <small className={r.place ? 'path' : undefined}>{r.more}</small>
              )}
            </dd>
          </div>
        ))}
      </dl>
      <p className="np-note">{planNote}</p>
    </>
  );
}
