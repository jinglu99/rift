import './cutoff.css';
import { useLayoutEffect, useRef, useState } from 'react';
import {
  cutDock,
  cutHead,
  cutLine,
  isCut,
  waitingForNet,
} from '../../shared/cutoff';
import type { Row } from '../../shared/sessionlist';
import type { DeviceTask } from '../../shared/state';
import type { RowContext } from './SessionList';

// How many show before the user asks for the others.
const FIRST = 4;

// Each resolves with why it was not done, or null.
export type CutActions = {
  goOn: (t: DeviceTask) => Promise<string | null>;
  later: (t: DeviceTask) => Promise<string | null>;
};

// CutOffCard is on top of the sidebar while tasks that were cut off wait for the user to have them go on (decision 0223).
export function CutOffCard(props: CardProps) {
  const rows = props.rows.filter((r) => isCut(r.task));
  return rows.length > 0 ? <Card {...props} rows={rows} /> : null;
}

type CardProps = { rows: Row[]; c: RowContext; actions: CutActions };

function Card({ rows, c, actions }: CardProps) {
  // It comes above whatever the list was scrolled to, where nobody would see it.
  const top = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    // Newer browsers return a promise, which React would take for a cleanup.
    top.current?.scrollIntoView({ block: 'nearest' });
  }, []);
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());
  const [failed, setFailed] = useState<Record<string, string>>({});
  const run = async (
    list: Row[],
    act: (t: DeviceTask) => Promise<string | null>,
  ) => {
    const keys = list.map((r) => r.task.key);
    setBusy((b) => new Set([...b, ...keys]));
    await Promise.all(
      list.map(async ({ task }) => {
        const why = (await act(task)) ?? '';
        setFailed((f) => ({ ...f, [task.key]: why }));
      }),
    );
    setBusy((b) => new Set([...b].filter((k) => !keys.includes(k))));
  };
  // Those the user has not decided on yet.
  const idle = rows.filter(
    (r) => !busy.has(r.task.key) && !r.task.cut_off?.going,
  );
  const [only] = rows.length === 1 ? rows : [];
  const more = all ? 0 : rows.length - FIRST;
  return (
    <section ref={top} aria-label="上次没做完">
      <div className="sec top wait-head">
        <i className="aw" />
        <span className="name">{cutHead(rows.length)}</span>
      </div>
      <div className="cut-card">
        {(more > 1 ? rows.slice(0, FIRST) : rows).map((r) => {
          const t = r.task;
          const own = failed[t.key];
          const line = own
            ? { text: own, bad: true }
            : cutLine(
                t.cut_off!,
                [
                  r.project,
                  r.device === undefined ? undefined : c.deviceName(r.device),
                ],
                r.boss,
              );
          const waits = busy.has(t.key) || !!t.cut_off?.going;
          return (
            <div key={t.key} className="cut-row">
              <button
                className="cut-open"
                title={t.title}
                onClick={() => c.onSelect(t.key)}
                onContextMenu={(e) => {
                  e.preventDefault();
                  c.onMenu(t, e.clientX, e.clientY);
                }}
              >
                <span className="t">{t.title}</span>
                <span
                  className={`s${line.bad ? ' bad' : ''}`}
                  title={line.text}
                  role={line.bad ? 'alert' : undefined}
                >
                  {line.text}
                </span>
              </button>
              {waits ? (
                <span className="spin" role="img" aria-label={waitingForNet} />
              ) : only ? null : (
                <button
                  className="btn sm secondary"
                  aria-label={`${line.bad ? '再试一次' : '继续'}：${t.title}`}
                  onClick={() => void run([r], actions.goOn)}
                >
                  {line.bad ? '再试一次' : '继续'}
                </button>
              )}
            </div>
          );
        })}
        {more > 1 && (
          <button className="cut-more" onClick={() => setAll(true)}>
            还有 {more} 个
          </button>
        )}
        <div className="wait-acts">
          <button
            className="btn sm secondary"
            disabled={idle.length === 0}
            onClick={() => void run(idle, actions.later)}
          >
            先不管
          </button>
          <button
            className="btn sm primary"
            disabled={idle.length === 0}
            onClick={() => void run(idle, actions.goOn)}
          >
            {!only
              ? '全部继续'
              : only.task.cut_off?.failed || failed[only.task.key]
                ? '再试一次'
                : '继续'}
          </button>
        </div>
      </div>
    </section>
  );
}

// CutOffDock says so in the conversation itself, above the message box, also after the user put it off.
export function CutOffDock(props: {
  task: DeviceTask;
  disabled: boolean;
  onContinue: () => void;
}) {
  const { task } = props;
  if (!isCut(task)) return null;
  const { going } = task.cut_off;
  const d = cutDock(task.cut_off);
  return (
    <div className="cut-dock" role="region" aria-label="上次没做完">
      <i className="aw" />
      <span className="w">
        <b>{d.title}</b>
        <small
          className={d.bad ? 'bad' : undefined}
          role={d.bad ? 'alert' : undefined}
        >
          {d.text}
        </small>
      </span>
      {going ? (
        <span className="spin" />
      ) : (
        <button
          className="btn primary"
          disabled={props.disabled}
          onClick={props.onContinue}
        >
          {d.button}
        </button>
      )}
    </div>
  );
}
