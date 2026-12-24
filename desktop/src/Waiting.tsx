import { useLayoutEffect, useRef, useState } from 'react';
import { askTool, planTool } from '../../shared/ask';
import { relativeTime } from '../../shared/format';
import type { Row } from '../../shared/sessionlist';
import { askText, type DeviceTask, requestDetail } from '../../shared/state';
import type { Decision, Event } from '../../shared/types';
import { type RowContext, RowNotes, SessionRow } from './SessionList';

// What a task waits for the user to answer; without the request, problem is why it is not there, or ''.
export type Asked = { request?: Event; problem: string };

// Resolves with why it was not taken, or null.
export type Decide = (
  task: DeviceTask,
  requestId: string,
  decision: Decision,
) => Promise<string | null>;

// Longer than the clicks of a double click are apart.
const MOMENT = 500;

const noteOf = (a: Asked | undefined) =>
  a?.problem ? `没能加载：${a.problem}` : askText(a?.request);

// Waiting is what needs the user (decision 0161): the first can be answered here, the others are one click away. The
// one on screen is answered on its page.
export function Waiting(props: {
  rows: Row[];
  // By task key.
  asked: ReadonlyMap<string, Asked>;
  c: RowContext;
  onDecide: Decide;
}) {
  const { rows, asked, c } = props;
  if (rows.length === 0) return null;
  const card = rows.find(
    ({ task }) => task.key !== c.selected && task.key !== c.editing,
  );
  const request = card && asked.get(card.task.key)?.request;
  return (
    <section aria-label="等你处理">
      <div className="sec top wait-head">
        <i className="aw" />
        <span className="name">{rows.length} 件事等你</span>
      </div>
      {card && (
        <Card
          // Another request starts anew, with no error from the last one.
          key={`${card.task.key} ${request?.request_id}`}
          row={card}
          asked={asked.get(card.task.key)}
          c={c}
          onDecide={props.onDecide}
        />
      )}
      {rows
        .filter((r) => r !== card)
        .map((r) => (
          <SessionRow
            key={r.task.key}
            row={r}
            note={noteOf(asked.get(r.task.key))}
            c={c}
          />
        ))}
    </section>
  );
}

function Card(props: {
  row: Row;
  asked: Asked | undefined;
  c: RowContext;
  onDecide: Decide;
}) {
  const { row, c } = props;
  const { task } = row;
  const request = props.asked?.request;
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState('');
  // A click right after another request took this place was meant for the one before.
  const since = useRef(Infinity);
  useLayoutEffect(() => {
    since.current = performance.now();
  }, []);
  const decide = async (d: Decision) => {
    if (!request?.request_id || performance.now() - since.current < MOMENT)
      return;
    setBusy(true);
    setFailed('');
    const why = await props.onDecide(task, request.request_id, d);
    setBusy(false);
    if (why) setFailed(why);
  };
  // Questions and plans need the whole card on the task's page to answer.
  const talk =
    request?.tool === askTool
      ? '去回答'
      : request?.tool === planTool
        ? '去确认'
        : '';
  const open = () => c.onSelect(task.key);
  return (
    <div
      className="wait-card"
      onContextMenu={(e) => {
        e.preventDefault();
        c.onMenu(task, e.clientX, e.clientY);
      }}
    >
      <button className="wait-open" onClick={open}>
        <span className="t">{task.title}</span>
        <span className="time">{relativeTime(row.time, c.now)}</span>
        <RowNotes row={row} note={noteOf(props.asked)} c={c} />
      </button>
      {request && !talk && (
        <div className="wait-code">{requestDetail(request, task.workdir)}</div>
      )}
      {request && (
        <div className="wait-acts">
          {talk ? (
            <button className="btn sm primary" onClick={open}>
              {talk}
            </button>
          ) : (
            <>
              <button
                className="btn sm secondary"
                disabled={busy}
                onClick={() => void decide('deny')}
              >
                拒绝
              </button>
              <button
                className="btn sm primary"
                disabled={busy}
                onClick={() => void decide('allow')}
              >
                批准
              </button>
            </>
          )}
        </div>
      )}
      {failed && (
        <div className="wait-err" role="alert">
          {failed}
        </div>
      )}
    </div>
  );
}
