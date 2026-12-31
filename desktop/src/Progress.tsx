import './progress.css';
import { type ReactNode, useContext } from 'react';
import { clockTime, fullTime } from '../../shared/format';
import {
  type Passed,
  type ProgressBlock,
  progressLine,
} from '../../shared/progress';
import { OtherTasks, TaskButton } from './Bosses';
import { Icon } from './Icon';

// Progress is the line for what a boss did on its own that asks nothing of the user (decision 0290): how many turns that
// were and what the last came to, then each of them, and all of one on a click.
export function Progress(props: {
  block: ProgressBlock;
  device: string;
  now: Date;
  open: boolean;
  onToggle: () => void;
  // The turns shown in full, by the event that ended each.
  whole: ReadonlySet<number>;
  onWhole: (seq: number) => void;
  // all of a turn, as it was said.
  all: (t: Passed) => ReactNode;
}) {
  const { block, device, now, open, whole } = props;
  const { find } = useContext(OtherTasks);
  const last = block.turns[block.turns.length - 1];
  return (
    <section className="progress" data-key={block.key} aria-label="进展">
      <button
        className="progress-h"
        aria-expanded={open}
        onClick={props.onToggle}
      >
        <Icon name="activity" size={14} />
        <span className="grow">
          <b>进展</b>
          {progressLine(block)}
        </span>
        <time title={fullTime(last.at)}>{clockTime(last.at, now)}</time>
        <Icon name="chevron" size={12} />
      </button>
      {open && (
        <ol>
          {block.turns.map((t) => (
            <li key={t.seq}>
              <div className="progress-t">
                <time title={fullTime(t.at)}>{clockTime(t.at, now)}</time>
                <button
                  aria-expanded={whole.has(t.seq)}
                  title={whole.has(t.seq) ? '收起' : '看这一轮的原文'}
                  onClick={() => props.onWhole(t.seq)}
                >
                  {t.text}
                </button>
                <TaskButton
                  ids={t.tasks}
                  label="看任务"
                  find={(id) => find(device, id)}
                />
              </div>
              {whole.has(t.seq) && (
                <div className="progress-all">{props.all(t)}</div>
              )}
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
