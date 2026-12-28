import { useContext } from 'react';
import { useCopied } from './Addresses';
import {
  copySide,
  type DiffLine,
  type DiffSide,
  otherView,
  sideBySide,
  viewSwitch,
} from '../../shared/diffblock';
import { DiffViews } from './diffview';

// SideBySide shows a change with what was there on the left and what is there now on the right.
export function SideBySide(props: { lines: DiffLine[] }) {
  return (
    <div className="sbs">
      {sideBySide(props.lines).map((r, i) =>
        r.left?.mark === '@' ? (
          <div key={i} className="sbs-at">
            {r.left.text}
          </div>
        ) : (
          <div key={i} className="row">
            <Half line={r.left} />
            <Half line={r.right} />
          </div>
        ),
      )}
    </div>
  );
}

const halfClass = { '+': ' d-add', '-': ' d-del', ' ': '', '@': '' } as const;

function Half({ line }: { line?: DiffLine }) {
  if (!line) return <span className="half none" />;
  return (
    <span className={`half${halfClass[line.mark]}`}>
      <i>{line.mark === '-' ? '−' : line.mark}</i>
      <span>{line.text}</span>
    </span>
  );
}

// ViewSwitch changes how every change on this computer is shown.
export function ViewSwitch(props: { className?: string }) {
  const { view, setView } = useContext(DiffViews);
  return (
    <button
      type="button"
      className={props.className}
      onClick={() => setView(otherView(view))}
    >
      {viewSwitch[view]}
    </button>
  );
}

// SideCopies copies what a change found, or what it leaves, without the marks; a side with nothing on it has no button.
export function SideCopies(props: { text: (side: DiffSide) => string }) {
  const [copied, copy] = useCopied();
  return copySide.map(([side, label]) => {
    const text = props.text(side);
    if (!text.trim()) return null;
    const done = copied === text;
    return (
      <button
        key={side}
        type="button"
        className={done ? 'done' : ''}
        title="不带加减号"
        onClick={() => copy(text)}
      >
        {done ? '已复制' : label}
      </button>
    );
  });
}
