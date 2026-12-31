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
  checked,
  checkingText,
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
  waitingText,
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

const without = <T,>(of: Record<string, T>, ...keys: string[]) =>
  Object.fromEntries(Object.entries(of).filter(([k]) => !keys.includes(k)));

// Batch is what the user has cleaned, as it was when they said so.
type Batch = { rows: CleanRow[]; drop: boolean };

// How soon a device is asked again while it is still at it: for what is in the folders, for how large they are, and after
// it did not answer.
const CHECKING_MS = 700;
const SIZING_MS = 3000;
const RETRY_MS = 3000;
const RETRIES = 5;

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
  // By the address of the device.
  const [got, setGot] = useState<Record<string, Got>>({});
  const [failed, setFailed] = useState<Record<string, string>>({});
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
  // What each device said to ask with the next time.
  const since = useRef(new Map<string, number>());
  // Only the last of several looks counts; loaded is what devices the list on show is of.
  const looks = useRef(0);
  const loaded = useRef('');

  // take has the list show what one device answered; anew also forgets what the user picked there besides what is safe.
  const take = useCallback(
    (own: OwnDevice, list: CleanList, anew: boolean) => {
      // By its address: what stands for a device is made anew all the time.
      const drops = devices.current.more.some((o) => o.at === own.at);
      setGot((g) => ({ ...g, [own.at]: { own, list, drops } }));
      setFailed((f) => without(f, own.at));
      const rows = checked(cleanRows([{ own, list, drops }]));
      // What a rule would let go is for the user to pick.
      const first = rule ? new Set<string>() : firstPicked(rows);
      const before = known.current;
      const others = (key: string) => !key.startsWith(`${own.at}/`);
      known.current = new Map([
        ...[...before].filter(([key]) => !anew || others(key)),
        ...rows.map((r) => [r.key, r] as const),
      ]);
      setPicked((p) =>
        anew
          ? new Set([
              ...[...p].filter(others),
              ...pickedAfter(before, p, first),
            ])
          : stillPicked(before, p, rows, first),
      );
    },
    [!!rule],
  );
  // load asks every device what there is, and goes on asking while one is still at it. It resolves once all have answered,
  // and goes on from what the window had before.
  const load = useCallback(
    async (anew: boolean) => {
      const look = ++looks.current;
      const asked = devices.current.ask;
      loaded.current = JSON.stringify(asked.map((o) => o.at));
      const gone = (at: string) => !asked.some((o) => o.at === at);
      setGot((g) => without(g, ...Object.keys(g).filter(gone)));
      setFailed({});
      if (anew) setDrop(false);
      const ask = async (o: OwnDevice, first: boolean, tries: number) => {
        if (look !== looks.current) return;
        const r = await window.rift.cleanable(
          o.at,
          id,
          match,
          since.current.get(o.at),
        );
        if (look !== looks.current) return;
        const again = (ms: number, tries: number) =>
          setTimeout(() => void ask(o, false, tries), ms);
        if (!r.ok) {
          if (!first && tries < RETRIES) return void again(RETRY_MS, tries + 1);
          setFailed((f) => ({
            ...f,
            [o.at]: `${o.name} 没有回应：${r.error}`,
          }));
          setGot((g) => without(g, o.at));
          return;
        }
        take(o, r.data, anew && first);
        // One from before answers once, when all is looked into.
        if (!r.data.since) return;
        since.current.set(o.at, r.data.since);
        const items = r.data.items;
        if (items.some((i) => i.state === 'checking')) again(CHECKING_MS, 0);
        else if (items.some((i) => i.sizing)) again(SIZING_MS, 0);
      };
      await Promise.all(asked.map((o) => ask(o, true, 0)));
    },
    [id, match, take],
  );
  // hold has what is still under way not change what the user is looking at. It goes on once they are through.
  const hold = () => {
    looks.current++;
    loaded.current = '';
  };
  useEffect(() => hold, []);
  // Devices come and go: the list follows, but not while the user is asked about it or it is being cleaned.
  const held = !!asking || !!busy;
  useEffect(() => {
    if (!held && loaded.current !== names) void load(false);
  }, [held, names, load]);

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

  const listed = useMemo(() => cleanRows(Object.values(got)), [got]);
  const rows = useMemo(
    () => (rule ? askRows(rule, listed) : listed),
    [listed, rule],
  );
  const cleaned = useMemo(() => cleanedRows(Object.values(got)), [got]);
  const waiting = ask.filter((o) => !got[o.at] && !failed[o.at]);
  // Some have answered, or there is nobody to ask.
  const some = !ask.length || waiting.length < ask.length;
  const left = listed.length - checked(listed).length;
  const whole = !waiting.length && !left;
  const chosen = checked(rows).filter((r) => picked.has(r.key));
  const careful = chosen.filter((r) => r.item.state === 'careful');
  const several = ask.length > 1;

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
            {some && left > 0 && tab === 'todo' && (
              <div className="clean-bar" role="status">
                <span className="spin" />
                <span>
                  <b>还在核对 {left} 个</b>
                  {checkingText(left, listed.length - left)}
                </span>
              </div>
            )}
            {!some && (
              <div className="clean-none" role="status">
                正在逐个核对有没有落下的改动…
              </div>
            )}
            {some && tab === 'todo' && (
              <>
                {rows.length === 0 && whole && (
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
                    fixed={
                      g.state === 'busy' || g.state === 'checking' || !!busy
                    }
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
            {some && tab === 'done' && (
              <>
                {cleaned.length === 0 && !waiting.length && (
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
              ...Object.values(failed),
              ...(some ? waiting.map(waitingText) : []),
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
                {busy || (tab === 'todo' && some ? pickedText(chosen) : '')}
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
                      // What is agreed to for the time to come is seen as a whole first.
                      (onTurnOn || rule ? !whole : chosen.length === 0)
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
          checked={props.checked && item.state !== 'checking'}
          disabled={props.fixed}
          onChange={(e) => props.onPick(e.target.checked)}
        />
        <span className="grow">
          <b>{item.title}</b>
          <small>{props.meta}</small>
          {item.state === 'checking' && (
            <small className="why at-it">
              <span className="spin" />
              正在看有没有落下的改动
            </small>
          )}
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
