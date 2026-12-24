import { useState } from 'react';
import { firstRows } from '../../shared/recent';
import type { Row } from '../../shared/sessionlist';
import type { DeviceTask } from '../../shared/state';
import { type RowContext, SessionRow, UnseenDot } from './SessionList';

// Recent leads to the tasks at hand and the pinned ones, which are in their groups as well (decision 0161).
export function Recent(props: {
  // From recentRows.
  rows: Row[];
  c: RowContext;
  // These need no looking at.
  onDismiss: (tasks: DeviceTask[]) => void;
}) {
  const { rows, c } = props;
  const [all, setAll] = useState(false);
  if (rows.length === 0) return null;
  const first = firstRows(rows, c.me);
  const more = rows.length - first.length;
  const unseen = rows.map((r) => r.task).filter(c.unseen);
  const newInMore = unseen.some((t) => !first.some((r) => r.task === t));
  return (
    <section aria-label="最近">
      <div className="sec top">
        <span className="name">最近</span>
        <span className="sec-links">
          {unseen.length > 1 && (
            <button onClick={() => props.onDismiss(unseen)}>全部看过</button>
          )}
          {more > 0 && (
            <button
              aria-expanded={all}
              aria-label={
                all
                  ? '收起'
                  : `更多，还有 ${more} 个${newInMore ? '，有没看过的' : ''}`
              }
              onClick={() => setAll(!all)}
            >
              {!all && newInMore && <UnseenDot />}
              {all ? '收起' : '更多'}
            </button>
          )}
        </span>
      </div>
      {(all ? rows : first).map((r) => (
        <SessionRow key={r.task.key} row={r} c={c} />
      ))}
    </section>
  );
}
