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
  askRows,
  askText,
  type CleanAsk,
  cleanedRows,
  cleaners,
  cleanGroups,
  type CleanRow,
  cleanRows,
  cleanText,
  doneText,
  dropping,
  firstPicked,
  keptOver,
  keptText,
  olderText,
  pickedText,
  pickOf,
  recordMeta,
  recordNotes,
  rowMeta,
  rowNotes,
  pickedAfter,
  stillPicked,
} from '../../shared/cleanup';
import type { CleanList, CleanOutcome } from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { Segmented, SettingRow } from './SettingRow';

type Got = { own: OwnDevice; list: CleanList; drops: boolean };
// Batch is what the user has cleaned, as it was when they said so.
type Batch = { rows: CleanRow[]; drop: boolean };

const SIZES_MS = 5000;

// Cleanup is the window in which the user cleans up what a boss's tasks are done with, on all of their devices, and brings
// back what was cleaned (decision 0222). With onTurnOn it also has Rift do so by itself from now on, and with ask by one
// rule more, once they saw what that would let go (decision 0241).
export function Cleanup(props: {
  id: string;
  name: string;
  own: OwnDevice[];
  categories: DeviceCategories;
  now: Date;
  // Resolves with why it did not work, or ''.
  onTurnOn?: () => Promise<string>;
  // onAgree puts the rule in force, on those devices at once.
  ask?: { rule: CleanAsk; onAgree: (on: OwnDevice[]) => Promise<string> };
  onOpenTask: (device: string, id: string) => void;
  onClose: () => void;
}) {
  const { id, own, categories, now, onTurnOn } = props;
  const rule = props.ask?.rule;
  const said = rule && askText(rule);
  const match = !!rule && 'match' in rule;
  const titled = useId();
  const [tab, setTab] = useState<'todo' | 'done'>('todo');
  const [got, setGot] = useState<Got[]>();
  const [failed, setFailed] = useState<string[]>([]);
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [asking, setAsking] = useState<Batch>();
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [came, setCame] = useState<CleanOutcome[]>([]);
  // What is not merged keeps its branch unless the user says otherwise, each time anew.
  const [drop, setDrop] = useState(false);
  const { ask: all, more, away } = cleaners(own, categories, id);
  const ask = rule ? more : all;
  const devices = useRef({ ask, more });
  devices.current = { ask, more };
  const names = JSON.stringify(ask.map((o) => o.at));
  const known = useRef<ReadonlyMap<string, CleanRow>>(new Map());
  // Only the last of several looks counts; loaded is what devices the list on show is of.
  const looks = useRef(0);
  const loaded = useRef('');

  // load reads the list; anew also forgets what the user picked besides what is safe.
  const load = useCallback(
    async (anew: boolean) => {
      const look = ++looks.current;
      const of = JSON.stringify(devices.current.ask.map((o) => o.at));
      const all = await Promise.all(
        devices.current.ask.map(async (o) => ({
          own: o,
          r: await window.rift.cleanable(o.at, id, match),
        })),
      );
      if (look !== looks.current) return;
      loaded.current = of;
      const list = all.flatMap(({ own, r }) =>
        r.ok
          ? [
              {
                own,
                list: r.data,
                // By its address: what stands for a device is made anew all the time.
                drops: devices.current.more.some((o) => o.at === own.at),
              },
            ]
          : [],
      );
      setFailed(
        all.flatMap(({ own, r }) =>
          r.ok ? [] : [`${own.name} 没有回应：${r.error}`],
        ),
      );
      setGot(list);
      const rows = cleanRows(list);
      // What a rule would let go is for the user to pick.
      const first = rule ? new Set<string>() : firstPicked(rows);
      const before = known.current;
      const now = rows.map((r) => [r.key, r] as const);
      known.current = new Map(anew ? now : [...before, ...now]);
      if (anew) setDrop(false);
      setPicked((p) =>
        anew
          ? pickedAfter(before, p, first)
          : stillPicked(before, p, rows, first),
      );
    },
    [id, match, !!rule],
  );
  // Devices come and go: the list follows, but not while the user is asked about it or it is being cleaned.
  const held = !!asking || !!busy;
  useEffect(() => {
    if (!held && loaded.current !== names) void load(false);
  }, [held, names, load]);

  // How much space the folders take is not always known at first: the list is read again until it is.
  const sizing = !!got?.some((g) => g.list.items.some((i) => i.sizing));
  useEffect(() => {
    if (held || !sizing) return;
    const again = setTimeout(() => void load(false), SIZES_MS);
    return () => clearTimeout(again);
  }, [got, held, sizing, load]);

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

  const rows = useMemo(() => {
    const all = cleanRows(got ?? []);
    return rule ? askRows(rule, all) : all;
  }, [got, rule]);
  const cleaned = useMemo(() => cleanedRows(got ?? []), [got]);
  const chosen = rows.filter((r) => picked.has(r.key));
  const careful = chosen.filter((r) => r.item.state === 'careful');
  const several = ask.length > 1;

  // hold has a look that is still under way not change what the user is looking at.
  const hold = () => {
    looks.current++;
  };
  const run = async ({ rows: chosen, drop }: Batch) => {
    hold();
    setAsking(undefined);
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
    if (props.ask) {
      setBusy('正在改…');
      const said = await props.ask.onAgree([
        ...new Set(chosen.map((r) => r.own)),
      ]);
      if (said) {
        setBusy('');
        setError(said);
        return;
      }
    }
    // One at a time: a folder may take a while to delete.
    for (const [i, r] of chosen.entries()) {
      setBusy(`正在清理 ${i + 1} / ${chosen.length}…`);
      const a = await window.rift.cleanTasks(r.own.at, id, [pickOf(r, drop)]);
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
    if ((onTurnOn || rule) && out.every((o) => o.done)) {
      setBusy('');
      props.onClose();
      return;
    }
    setCame(out);
    await load(true);
    setBusy('');
  };
  const restore = async (at: string, record: string) => {
    setBusy('正在找回…');
    setError('');
    const r = await window.rift.restoreCleaned(at, id, record);
    if (r.ok) props.onOpenTask(at, r.data.id);
    else setError(r.error);
    await load(false);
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

  const label =
    onTurnOn || said
      ? `${said?.ok ?? '打开'}${chosen.length ? `，并清理 ${chosen.length} 个` : ''}`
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
              {said?.title ??
                (onTurnOn ? '打开自动清理' : `清理${props.name}派出去的任务`)}
            </div>
            {!onTurnOn && !rule && (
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
              <p className="clean-p">
                {said?.text ?? cleanText(props.name, !!onTurnOn)}
              </p>
            )}
            {said?.warn && <p className="clean-warn">{said.warn}</p>}
            {came.length > 0 && tab === 'todo' && <Came list={came} />}
            {!got && (
              <div className="clean-none" role="status">
                正在逐个核对有没有落下的改动…
              </div>
            )}
            {got && tab === 'todo' && (
              <>
                {rows.length === 0 && (
                  <div className="clean-none">
                    {said?.none ?? '没有已结束、等着清的任务。'}
                  </div>
                )}
                {said && (
                  <Group
                    name={said.group}
                    note={said.note}
                    rows={rows}
                    fixed={!!busy}
                    busy={!!busy}
                    all
                    picked={picked}
                    several={several}
                    now={now}
                    onPick={pick}
                    onOpenTask={props.onOpenTask}
                  />
                )}
                {(said ? [] : cleanGroups).map((g) => (
                  <Group
                    key={g.state}
                    name={g.name}
                    note={g.note}
                    rows={rows.filter((r) => r.item.state === g.state)}
                    fixed={g.state === 'busy' || !!busy}
                    busy={!!busy}
                    // What may be lost is agreed to one by one.
                    all={g.state === 'ready' || g.state === 'open'}
                    picked={picked}
                    several={several}
                    now={now}
                    drop={g.state === 'careful' ? drop : undefined}
                    onDrop={setDrop}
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
                          {recordNotes(r, now).map((n) => (
                            <div key={n} className="gr-d">
                              {n}
                            </div>
                          ))}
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
                            {keptOver(r, now) ? '只找回会话' : '找回'}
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
            {[
              ...failed,
              ...away,
              ...(rule ? [olderText(own, categories, id)] : []),
            ]
              .filter(Boolean)
              .map((s) => (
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
                    {came.length ? '完成' : rule ? '不改了' : '取消'}
                  </button>
                  <button
                    className="btn primary"
                    disabled={
                      !!busy ||
                      !got ||
                      (!onTurnOn && !rule && chosen.length === 0)
                    }
                    onClick={() => {
                      const batch = { rows: chosen, drop };
                      if (!careful.length) return void run(batch);
                      hold();
                      setAsking(batch);
                    }}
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
          rows={asking.rows.filter((r) => r.item.state === 'careful')}
          drop={asking.drop}
          now={now}
          onConfirm={() => void run(asking)}
          onCancel={() => setAsking(undefined)}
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
  // Something is being cleaned: what comes of it is told here.
  busy: boolean;
  all: boolean;
  picked: ReadonlySet<string>;
  several: boolean;
  now: Date;
  // Whether branches that are not merged go as well; missing where there are none to ask about.
  drop?: boolean;
  onDrop?: (on: boolean) => void;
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
        {props.drop !== undefined && rows.some((r) => dropping(r, true)) && (
          <SettingRow
            label="没合并的分支"
            desc={
              props.drop
                ? '只管这一次。删掉的留底 30 天，这期间能找回。'
                : '只删文件夹，里面的提交不会丢。'
            }
          >
            <Segmented
              label="没合并的分支"
              value={props.drop ? 'drop' : 'keep'}
              options={[
                ['keep', '留下'],
                ['drop', '一起删'],
              ]}
              disabled={props.fixed}
              onPick={(v) => props.onDrop?.(v === 'drop')}
            />
          </SettingRow>
        )}
        {rows.map((r) => (
          <Row
            key={r.key}
            row={r}
            meta={rowMeta(r, props.several, props.now)}
            notes={rowNotes(r.item, props.now, dropping(r, !!props.drop))}
            checked={picked.has(r.key)}
            fixed={props.fixed}
            busy={props.busy}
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
  notes: ReturnType<typeof rowNotes>;
  checked: boolean;
  fixed: boolean;
  busy: boolean;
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
          {props.notes.map((n) => (
            <small key={n.text} className={n.lost ? 'lost' : 'why'}>
              {n.text}
            </small>
          ))}
        </span>
      </label>
      <button
        className="btn ghost sm"
        aria-label={`打开${item.title}`}
        disabled={props.busy}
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
export function Sure(props: {
  rows: CleanRow[];
  // Branches that are not merged go as well.
  drop: boolean;
  now: Date;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const lost = props.rows.filter((r) => r.item.loses.length);
  const dropped = props.rows.filter((r) => dropping(r, props.drop));
  let body: ReactNode = '它们的代码还没合并。文件夹会删掉，分支和提交留着。';
  let title = `有 ${props.rows.length} 个任务还没合并，还要清吗？`;
  if (dropped.length) {
    title = `${dropped.length} 个任务的分支会一起删，还要清吗？`;
    body = (
      <>
        <div className="clean-lost">
          <b>留底 30 天，{keptText(props.now)}前能找回</b>
          {dropped.map((r) => (
            <span key={r.key}>
              {r.item.title}：{r.item.unmerged.join('；')}
            </span>
          ))}
        </div>
        {lost.length > 0 && (
          <div className="clean-lost red">
            <b>删掉就找不回来</b>
            {lost.map((r) => (
              <span key={r.key}>
                {r.item.title}：{r.item.loses.join('；')}
              </span>
            ))}
          </div>
        )}
        <div className="dialog-note">推到远程的分支不动。</div>
      </>
    );
  } else if (lost.length) {
    title = `有 ${lost.length} 个任务会丢东西，还要清吗？`;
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
  }
  return (
    <ConfirmDialog
      danger
      title={title}
      body={body}
      confirmLabel={
        lost.length
          ? '清理，丢了也没关系'
          : dropped.length
            ? '清理，分支也删'
            : '清理'
      }
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    />
  );
}
