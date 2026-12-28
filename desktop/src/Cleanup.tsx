import {
  type ReactNode,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from 'react';
import type { DeviceCategories } from '../../shared/bosses';
import type { OwnDevice } from '../../shared/bosspage';
import {
  cleanedRows,
  cleaners,
  cleanGroups,
  type CleanRow,
  cleanRows,
  cleanText,
  doneText,
  firstPicked,
  pickedText,
  pickOf,
  recordMeta,
  rowMeta,
  rowNotes,
} from '../../shared/cleanup';
import type { CleanList, CleanOutcome } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { Segmented } from './SettingRow';

type Got = { own: OwnDevice; list: CleanList };

// Cleanup is the window in which the user cleans up what a boss's tasks are done with, on all of their devices, and brings
// back what was cleaned (decision 0222). With onTurnOn it also has Rift do so by itself from now on.
export function Cleanup(props: {
  id: string;
  name: string;
  own: OwnDevice[];
  categories: DeviceCategories;
  now: Date;
  // Resolves with why it did not work, or ''.
  onTurnOn?: () => Promise<string>;
  onOpenTask: (device: string, id: string) => void;
  onClose: () => void;
}) {
  const { id, own, categories, now, onTurnOn } = props;
  const titled = useId();
  const [tab, setTab] = useState<'todo' | 'done'>('todo');
  const [got, setGot] = useState<Got[]>();
  const [failed, setFailed] = useState<string[]>([]);
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [came, setCame] = useState<CleanOutcome[]>([]);
  const { ask, away } = cleaners(own, categories, id);
  const devices = useRef(ask);
  devices.current = ask;
  const names = ask.map((o) => o.at).join('\n');

  const load = useCallback(async () => {
    const all = await Promise.all(
      devices.current.map(async (o) => ({
        own: o,
        r: await window.rift.cleanable(o.at, id),
      })),
    );
    const list = all.flatMap(({ own, r }) =>
      r.ok ? [{ own, list: r.data }] : [],
    );
    setFailed(
      all.flatMap(({ own, r }) =>
        r.ok ? [] : [`${own.name} 没有回应：${r.error}`],
      ),
    );
    setGot(list);
    setPicked(firstPicked(cleanRows(list)));
  }, [id]);
  useEffect(() => {
    if (names || devices.current.length) void load();
    else setGot([]);
  }, [names, load]);

  const close = useRef(props.onClose);
  close.current = () => {
    // The question over it closes itself; what is under way goes on to its end.
    if (!asking && !busy) props.onClose();
  };
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    box.current?.focus();
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
    };
    window.addEventListener('keydown', key, true);
    return () => {
      window.removeEventListener('keydown', key, true);
      opener?.focus();
    };
  }, []);

  const rows = useMemo(() => cleanRows(got ?? []), [got]);
  const cleaned = useMemo(() => cleanedRows(got ?? []), [got]);
  const chosen = rows.filter((r) => picked.has(r.key));
  const careful = chosen.filter((r) => r.item.state === 'careful');
  const several = ask.length > 1;

  const run = async () => {
    setAsking(false);
    setError('');
    const out: CleanOutcome[] = [];
    if (onTurnOn) {
      setBusy('正在打开…');
      const said = await onTurnOn();
      if (said) {
        setBusy('');
        setError(said);
        return;
      }
    }
    // One at a time: a folder may take a while to delete.
    for (const [i, r] of chosen.entries()) {
      setBusy(`正在清理 ${i + 1} / ${chosen.length}…`);
      const a = await window.rift.cleanTasks(r.own.at, id, [pickOf(r)]);
      out.push(
        a.ok && a.data.outcomes[0]
          ? { ...a.data.outcomes[0], title: r.item.title }
          : {
              task_id: r.item.task_id,
              title: r.item.title,
              done: false,
              why: a.ok ? '没有回应' : a.error,
            },
      );
    }
    if (onTurnOn && out.every((o) => o.done)) {
      setBusy('');
      props.onClose();
      return;
    }
    setCame(out);
    await load();
    setBusy('');
  };
  const restore = async (at: string, record: string) => {
    setBusy('正在找回…');
    setError('');
    const r = await window.rift.restoreCleaned(at, id, record);
    if (r.ok) props.onOpenTask(at, r.data.id);
    else setError(r.error);
    await load();
    setBusy('');
  };
  const pick = (keys: string[], on: boolean) =>
    setPicked((p) => {
      const next = new Set(p);
      for (const k of keys)
        if (on) next.add(k);
        else next.delete(k);
      return next;
    });

  const label = onTurnOn
    ? chosen.length
      ? `打开，并清理 ${chosen.length} 个`
      : '打开'
    : `清理${chosen.length ? ` ${chosen.length} 个` : ''}`;
  return (
    <>
      <div className="dialog-scrim" onMouseDown={() => close.current()}>
        <div
          ref={box}
          className="dialog clean"
          role="dialog"
          aria-modal="true"
          aria-labelledby={titled}
          tabIndex={-1}
          onMouseDown={(e) => e.stopPropagation()}
        >
          <header className="clean-h">
            <div className="dialog-title grow" id={titled}>
              {onTurnOn ? '打开自动清理' : `清理${props.name}派出去的任务`}
            </div>
            {!onTurnOn && (
              <Segmented
                label="看哪些"
                value={tab}
                options={[
                  ['todo', '已结束的'],
                  ['done', '清理记录'],
                ]}
                onPick={setTab}
              />
            )}
            <button
              className="ibtn icon"
              aria-label="关闭"
              disabled={!!busy}
              onClick={() => close.current()}
            >
              <Icon name="close" size={16} />
            </button>
          </header>
          <div className="clean-b">
            {tab === 'todo' && (
              <p className="clean-p">{cleanText(props.name, !!onTurnOn)}</p>
            )}
            {came.length > 0 && tab === 'todo' && <Came list={came} />}
            {!got && (
              <div className="clean-none" role="status">
                正在逐个核对有没有落下的改动…
              </div>
            )}
            {got && tab === 'todo' && (
              <>
                {rows.length === 0 && (
                  <div className="clean-none">没有已结束、等着清的任务。</div>
                )}
                {cleanGroups.map((g) => (
                  <Group
                    key={g.state}
                    name={g.name}
                    note={g.note}
                    rows={rows.filter((r) => r.item.state === g.state)}
                    fixed={g.state === 'busy' || !!busy}
                    // What may be lost is agreed to one by one.
                    all={g.state === 'ready' || g.state === 'open'}
                    picked={picked}
                    several={several}
                    now={now}
                    onPick={pick}
                    onOpenTask={props.onOpenTask}
                  />
                ))}
              </>
            )}
            {got && tab === 'done' && (
              <>
                {cleaned.length === 0 && (
                  <div className="clean-none">还没有清理过。</div>
                )}
                {cleaned.length > 0 && (
                  <div className="grp">
                    {cleaned.map(({ key, own, record: r }) => (
                      <div
                        key={key}
                        className="gr"
                        role="group"
                        aria-label={r.title}
                      >
                        <div className="gr-l grow">
                          {r.title}
                          <div className="gr-d">
                            {recordMeta({ key, own, record: r }, several, now)}
                          </div>
                          {!!r.lost?.length && (
                            <div className="gr-d">
                              没留下：{r.lost.join('；')}
                            </div>
                          )}
                        </div>
                        {r.restored_at ? (
                          <span className="boss-how">已找回</span>
                        ) : (
                          <button
                            className="btn secondary sm"
                            aria-label={`找回${r.title}`}
                            disabled={!!busy}
                            onClick={() => void restore(own.at, r.id)}
                          >
                            找回
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}
                {cleaned.length > 0 && (
                  <div className="gh-note">
                    找回后会话回到左边的列表，文件夹和分支也恢复到清理前的提交。
                  </div>
                )}
              </>
            )}
            {[...failed, ...away].map((s) => (
              <div key={s} className="gh-note">
                {s}
              </div>
            ))}
          </div>
          {(tab === 'todo' || error || busy) && (
            <footer className="clean-f">
              <span className="grow" role="status">
                {busy || (tab === 'todo' && got ? pickedText(chosen) : '')}
              </span>
              {error && (
                <span className="form-err" role="alert">
                  {error}
                </span>
              )}
              {tab === 'todo' && (
                <>
                  <button
                    className="btn ghost"
                    disabled={!!busy}
                    onClick={() => close.current()}
                  >
                    {came.length ? '完成' : '取消'}
                  </button>
                  <button
                    className="btn primary"
                    disabled={
                      !!busy || !got || (!onTurnOn && chosen.length === 0)
                    }
                    onClick={() =>
                      careful.length ? setAsking(true) : void run()
                    }
                  >
                    {label}
                  </button>
                </>
              )}
            </footer>
          )}
        </div>
      </div>
      {asking && (
        <Sure
          rows={careful}
          onConfirm={() => void run()}
          onCancel={() => setAsking(false)}
        />
      )}
    </>
  );
}

function Group(props: {
  name: string;
  note: string;
  rows: CleanRow[];
  fixed: boolean;
  all: boolean;
  picked: ReadonlySet<string>;
  several: boolean;
  now: Date;
  onPick: (keys: string[], on: boolean) => void;
  onOpenTask: (device: string, id: string) => void;
}) {
  const { rows, picked } = props;
  if (rows.length === 0) return null;
  const keys = rows.map((r) => r.key);
  const every = keys.every((k) => picked.has(k));
  return (
    <section aria-label={props.name}>
      <div className="gh">
        {props.name} <small>{rows.length} 个</small>
        {props.note && <span className="gh-v">{props.note}</span>}
        {props.all && rows.length > 1 && (
          <button
            className="clean-all"
            disabled={props.fixed}
            onClick={() => props.onPick(keys, !every)}
          >
            {every ? '都不选' : '全选'}
          </button>
        )}
      </div>
      <div className="grp">
        {rows.map((r) => (
          <Row
            key={r.key}
            row={r}
            meta={rowMeta(r, props.several, props.now)}
            checked={picked.has(r.key)}
            fixed={props.fixed}
            onPick={(on) => props.onPick([r.key], on)}
            onOpen={() => props.onOpenTask(r.own.at, r.item.task_id)}
          />
        ))}
      </div>
    </section>
  );
}

function Row(props: {
  row: CleanRow;
  meta: string;
  checked: boolean;
  fixed: boolean;
  onPick: (on: boolean) => void;
  onOpen: () => void;
}) {
  const { item } = props.row;
  return (
    <div className="gr clean-r" role="group" aria-label={item.title}>
      <label>
        <input
          type="checkbox"
          aria-label={`清理${item.title}`}
          checked={props.checked}
          disabled={props.fixed}
          onChange={(e) => props.onPick(e.target.checked)}
        />
        <span className="grow">
          <b>{item.title}</b>
          <small>{props.meta}</small>
          {rowNotes(item).map((n) => (
            <small key={n.text} className={n.lost ? 'lost' : 'why'}>
              {n.text}
            </small>
          ))}
        </span>
      </label>
      <button
        className="btn ghost sm"
        aria-label={`打开${item.title}`}
        onClick={props.onOpen}
      >
        看会话
      </button>
    </div>
  );
}

// Came is what has just been cleaned, and why some were not.
function Came({ list }: { list: CleanOutcome[] }) {
  const left = list.filter((o) => !o.done);
  return (
    <div className="clean-came" role="status">
      {doneText(list)}
      {left.length > 0 && (
        <ul>
          {left.map((o) => (
            <li key={o.task_id}>
              「{o.title}」没清：{o.why}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// Sure names, once more and one by one, what the user is about to lose.
function Sure(props: {
  rows: CleanRow[];
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const lost = props.rows.filter((r) => r.item.loses.length);
  let body: ReactNode = '它们的代码还没合并。文件夹会删掉，分支和提交留着。';
  if (lost.length)
    body = (
      <>
        下面这些只在它们的文件夹里，删掉就找不回来了：
        <ul>
          {lost.map((r) => (
            <li key={r.key}>
              <b>{r.item.title}</b>：{r.item.loses.join('；')}
            </li>
          ))}
        </ul>
      </>
    );
  return (
    <ConfirmDialog
      danger
      title={
        lost.length
          ? `有 ${lost.length} 个任务会丢东西，还要清吗？`
          : `有 ${props.rows.length} 个任务还没合并，还要清吗？`
      }
      body={body}
      confirmLabel={lost.length ? '清理，丢了也没关系' : '清理'}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    />
  );
}
