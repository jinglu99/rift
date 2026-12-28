import { useContext } from 'react';
import { hunkSide, type ReviewFile } from '../../../shared/review';
import { DiffViews } from '../diffview';
import { Icon } from '../Icon';
import { SideBySide, SideCopies, ViewSwitch } from '../SideBySide';

const hunkName: Record<string, string> = {
  Write: '写入',
  NotebookEdit: '编辑笔记本',
};

// ReviewPanel lists the files the task changed; a file opens to show each edit as a diff.
export function ReviewPanel(props: {
  files: ReviewFile[];
  open: ReadonlySet<string>;
  onToggle: (path: string) => void;
}) {
  const { view } = useContext(DiffViews);
  if (props.files.length === 0)
    return <div className="insp-empty">这个任务还没有改动文件</div>;
  return (
    <div className="pbody">
      {props.open.size > 0 && (
        <div className="rview">
          <ViewSwitch className="hbtn" />
        </div>
      )}
      {props.files.map((f) => {
        const open = props.open.has(f.path);
        return (
          <div key={f.path} className="rfile">
            <button
              className={`f${open ? ' on' : ''}`}
              aria-expanded={open}
              onClick={() => props.onToggle(f.path)}
            >
              <Icon name="pen" size={13} />
              <span className="p">{f.path}</span>
              <span className="add tnum">+{f.added}</span>
              {f.removed > 0 && <span className="del tnum">−{f.removed}</span>}
              <Icon name={open ? 'down' : 'chevron'} size={13} />
            </button>
            {open && (
              <div className="diff" aria-label={`${f.path} 的差异`}>
                {f.hunks.map((h) => (
                  <div key={h.key} className="hunk">
                    <div className="hh">
                      <span>{hunkName[h.tool] ?? '编辑'}</span>
                      <SideCopies text={(side) => hunkSide(h, side)} />
                    </div>
                    {h.lines.length === 0 && (
                      <div className="hl">（没有内容）</div>
                    )}
                    {view === 'two' ? (
                      <SideBySide
                        lines={h.lines.map((l) => ({
                          mark: l.sign,
                          text: l.text,
                        }))}
                      />
                    ) : (
                      h.lines.map((l, i) => (
                        <div
                          key={i}
                          className={`hl${l.sign === '+' ? ' p' : l.sign === '-' ? ' m' : ''}`}
                        >
                          <span className={l.sign === '+' ? 'add' : 'del'}>
                            {l.sign === '-' ? '−' : l.sign}
                          </span>
                          <span>{l.text}</span>
                        </div>
                      ))
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
