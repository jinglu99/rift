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
  decided,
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
import {
  batchOf,
  freedText,
  type JobAt,
  jobAt,
  jobGoing,
  jobMeta,
  jobResult,
  jobRows,
  stepText,
} from '../../shared/cleanjob';
import type { CleanJob, CleanJobItem, CleanList } from '../../shared/types';
import { loadOut, saveOut } from './cleanout';
import { cleansLater, setTold, useCleanJobs, wasTold } from './cleanjobs';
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
  // It was opened to see what came of the last cleaning, also when that was told before.
  result?: boolean;
  onOpenTask: (device: string, id: string) => void;
  onClose: () => void;
}) {
  const { id, own, categories, now } = props;
  // Once something is being cleaned from here, it is a window like any other.
  const [began, setBegan] = useState(false);
  const onTurnOn = began ? undefined : props.onTurnOn;
  const rule = began ? undefined : props.ask?.rule;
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
  const [stopping, setStopping] = useState(false);
  // What devices from before clean goes on in this window alone.
  const [here, setHere] = useState<Record<string, JobAt>>({});
  const stop = useRef(false);
  // What is not merged keeps its branch unless the user says otherwise, each time anew.
  const [drop, setDrop] = useState(false);
  const { ask: all, more, away } = cleaners(own, categories, id);
  const ask = rule ? more : all;
  const devices = useRef({ ask, more });
  devices.current = { ask, more };
  // The user opened it to clean up, rather than to turn on something for the time to come.
  const plain = !props.onTurnOn && !props.ask;
  const jobs = useCleanJobs(id, ask);
  const batch = batchOf([...jobs.batch, ...Object.values(here)]);
  const working = jobGoing(batch) && (plain || began);
  const told =
    !working &&
    batch.length > 0 &&
    !jobGoing(batch) &&
    (plain || began) &&
    (props.result || began || !wasTold(window.localStorage, batch));
  const out = useRef<Set<string>>(undefined);
  out.current ??= plain ? loadOut(window.localStorage, id) : new Set();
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
      const all = cleanRows([{ own, list, drops }]);
      const rows = checked(plain ? decided(all) : all);
      const before = known.current;
      const others = (key: string) => !key.startsWith(`${own.at}/`);
      for (const key of out.current!)
        if (!others(key) && !all.some((r) => r.key === key))
          out.current!.delete(key);
      // What a rule would let go is for the user to pick, and so is what they took out before.
      const first = new Set(
        rule ? [] : [...firstPicked(rows)].filter((k) => !out.current!.has(k)),
      );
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
    [plain, !!rule],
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
  const held = !!asking || !!busy || working;
  useEffect(() => {
    if (!held && loaded.current !== names) void load(false);
  }, [held, names, load]);

  // While it cleans that is what the window shows; after that the list is another one.
  const wasWorking = useRef(false);
  useEffect(() => {
    if (working) hold();
    else if (wasWorking.current) {
      setStopping(false);
      void load(true);
      if (!plain && jobRows(batch).every((r) => r.item.state === 'cleaned'))
        props.onClose();
    }
    wasWorking.current = working;
  }, [working]);

  const close = useRef(props.onClose);
  close.current = () => {
    // The question over it closes itself; what this window does by itself goes on to its end.
    if (asking || busy) return;
    if (told) setTold(window.localStorage, batch);
    props.onClose();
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

  const listed = useMemo(() => {
    const all = cleanRows(Object.values(got));
    return plain ? decided(all) : all;
  }, [got, plain]);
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
    if (!chosen.length) {
      setBusy('');
      props.onClose();
      return;
    }
    setTold(window.localStorage, batch);
    setBusy('正在开始…');
    const errors: string[] = [];
    const older: { own: OwnDevice; rows: CleanRow[] }[] = [];
    // All at once: one that takes long to answer keeps none of the others, nor the window open.
    await Promise.all(
      [...new Set(chosen.map((r) => r.own.at))].map(async (at) => {
        const rows = chosen.filter((r) => r.own.at === at);
        const own = rows[0]!.own;
        if (!cleansLater(own)) return void older.push({ own, rows });
        const r = await window.rift.cleanLater(
          at,
          id,
          rows.map((x) => pickOf(x, drop)),
        );
        if (r.ok && r.data.job) {
          setBegan(true);
          jobs.put(own, r.data.job);
          setBusy('');
        } else
          errors.push(`${own.name} 没有开始清：${r.ok ? '没有回应' : r.error}`);
      }),
    );
    setError(errors.join('；'));
    for (const { own, rows } of older) await cleanHere(own, rows, drop);
    setBusy('');
  };
  // cleanHere has a device from before clean one after the other, each for as long as its answer takes.
  const cleanHere = async (own: OwnDevice, rows: CleanRow[], drop: boolean) => {
    setBegan(true);
    stop.current = false;
    setBusy(`${own.name} 的 Rift 版本旧，清它上面的要开着这个窗口。`);
    let job: CleanJob = {
      id: `here_${own.at}_${Date.now()}`,
      at: new Date().toISOString(),
      items: rows.map((r) => ({
        task_id: r.item.task_id,
        title: r.item.title,
        project: r.item.project,
        state: 'waiting',
      })),
    };
    const show = (n: number, over: Partial<CleanJobItem>) => {
      job = {
        ...job,
        items: job.items.map((x, i) => (i === n ? { ...x, ...over } : x)),
      };
      setHere((h) => ({ ...h, [own.at]: { own, job } }));
    };
    for (const [n, r] of rows.entries()) {
      if (stop.current) {
        show(n, { state: 'untouched' });
        continue;
      }
      show(n, { state: 'cleaning' });
      const a = await window.rift.cleanTasks(own.at, id, [pickOf(r, drop)]);
      const o = a.ok ? a.data.outcomes[0] : undefined;
      show(
        n,
        o?.done
          ? { state: 'cleaned', bytes: o.bytes }
          : { state: 'left', why: a.ok ? o?.why || '没有回应' : a.error },
      );
    }
    job = {
      ...job,
      ended: stop.current ? 'stopped' : 'done',
      ended_at: new Date().toISOString(),
    };
    setHere((h) => ({ ...h, [own.at]: { own, job } }));
  };
  const stopAll = async () => {
    setStopping(true);
    stop.current = true;
    await Promise.all(
      batch
        .filter((j) => !j.job.ended && !here[j.own.at])
        .map(async ({ own }) => {
          const r = await window.rift.stopCleaning(own.at, id);
          if (r.ok && r.data.job) jobs.put(own, r.data.job);
          else if (!r.ok) {
            setStopping(false);
            setError(`${own.name} 没能停下：${r.error}`);
          }
        }),
    );
  };
  const restore = async (at: string, record: string) => {
    setBusy('正在找回…');
    setError('');
    const r = await window.rift.restoreCleaned(at, id, record);
    if (r.ok) props.onOpenTask(at, r.data.id);
    else setError(r.error);
    void load(false);
    setBusy('');
  };
  const pick = (keys: string[], on: boolean) => {
    for (const k of keys)
      if (on) out.current!.delete(k);
      else if (rows.some((r) => r.key === k && r.item.state === 'ready'))
        out.current!.add(k);
    if (plain) saveOut(window.localStorage, id, out.current!);
    setPicked((p) => {
      const next = new Set(p);
      for (const k of keys)
        if (on) next.add(k);
        else next.delete(k);
      return next;
    });
  };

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
            {tab === 'todo' && !working && (
              <p className="clean-p">
                {said?.text ?? cleanText(props.name, !!onTurnOn)}
              </p>
            )}
            {said?.warn && <p className="clean-warn">{said.warn}</p>}
            {tab === 'todo' && told && <Came batch={batch} />}
            {tab === 'todo' && working && (
              <Job
                batch={batch}
                several={several}
                stopping={stopping}
                onStop={() => void stopAll()}
              />
            )}
            {some && left > 0 && tab === 'todo' && !working && (
              <div className="clean-bar" role="status">
                <span className="spin" />
                <span>
                  <b>还在核对 {left} 个</b>
                  {checkingText(left, listed.length - left)}
                </span>
              </div>
            )}
            {!some && !working && (
              <div className="clean-none" role="status">
                正在逐个核对有没有落下的改动…
              </div>
            )}
            {some && tab === 'todo' && !working && (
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
                {batch.length > 0 && !jobGoing(batch) && (
                  <Came batch={batch} last />
                )}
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
                {busy ||
                  (tab !== 'todo'
                    ? ''
                    : working
                      ? '每个动手前都会再核对一遍，和你看到的不一样就留下。'
                      : some
                        ? pickedText(chosen)
                        : '')}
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
                    {working
                      ? '关闭'
                      : told
                        ? '完成'
                        : rule
                          ? '不改了'
                          : '取消'}
                  </button>
                  {!working && (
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
                  )}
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

// Came is what was cleaned last, and why some were not.
function Came({ batch, last }: { batch: JobAt[]; last?: boolean }) {
  const { title, left, next } = jobResult(batch);
  return (
    <div className="clean-came" role="status">
      <b>
        {last && '最近一次：'}
        {title}
      </b>
      {left.length > 0 && (
        <ul>
          {left.map((l) => (
            <li key={l.key}>{l.text}</li>
          ))}
        </ul>
      )}
      {next && !last && <p>{next}</p>}
    </div>
  );
}

// Job is what is being cleaned. Of those that wait only the next one is named.
function Job(props: {
  batch: JobAt[];
  several: boolean;
  stopping: boolean;
  onStop: () => void;
}) {
  const { batch } = props;
  const rows = jobRows(batch);
  const waits = rows.filter((r) => r.item.state === 'waiting');
  const shown = rows.filter(
    (r) => r.item.state !== 'waiting' || r === waits[0],
  );
  const { at, of } = jobAt(batch);
  return (
    <>
      <div className="clean-bar job">
        <span className="spin" />
        <span className="grow" role="status">
          <b>
            正在清理 {at} / {of}
          </b>
          {freedText(batch)}。关掉窗口也会接着清。
        </span>
        <button
          className="btn secondary sm"
          disabled={props.stopping}
          onClick={props.onStop}
        >
          {props.stopping ? '清完手上这个就停' : '停下'}
        </button>
        <span className="clean-prog">
          <i style={{ width: `${((at - 1) / of) * 100}%` }} />
        </span>
      </div>
      <section aria-label="这次清的">
        <div className="gh">
          这次清的 <small>{of} 个</small>
        </div>
        <div className="grp">
          {shown.map((r) => (
            <div
              key={r.key}
              className="gr clean-j"
              role="group"
              aria-label={r.item.title}
            >
              <span className="grow">
                <b>{r.item.title}</b>
                <small>{jobMeta(r, props.several)}</small>
                {r.item.why && <small className="why">{r.item.why}</small>}
              </span>
              <span className="clean-step">
                {r.item.state === 'cleaning' && <span className="spin" />}
                {stepText(r.item)}
              </span>
            </div>
          ))}
          {waits.length > 1 && (
            <div className="gr clean-rest">
              还有 {waits.length - 1} 个等着清
            </div>
          )}
        </div>
      </section>
    </>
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
