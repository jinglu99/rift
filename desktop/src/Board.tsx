import './board.css';
import {
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  actsOf,
  ALL,
  autosOf,
  type BoardAct,
  type BoardChoice,
  awayToEnd,
  cardText,
  type Boards,
  changeFor,
  columnNote,
  columns,
  columnsOf,
  counted,
  doneDay,
  type EndAct,
  endActOf,
  endActs,
  endedText,
  type EndFilter,
  endOf,
  ends,
  endsAs,
  finishedText,
  GO_ON,
  headline,
  kindOf,
  movingText,
  needsSetup,
  noteOf,
  notEnded,
  openColumns,
  originOf,
  partsOf,
  type Place,
  placeOf,
  quickAsks,
  tabsOf,
  type Thing,
  thingAt,
  things,
  waitOf,
} from '../../shared/board';
import type { DeviceCategories } from '../../shared/bosses';
import {
  askAway,
  awayHead,
  awayNotes,
  type LongAway,
  longAway,
  offBar,
  offPlace,
  offRow,
  reachable,
  seenAt,
  talkAway,
  wasText,
  wentAway,
  whereOf,
} from '../../shared/boardaway';
import { type Ended, endedSince, inPlace, isEnded } from '../../shared/ended';
import { relativeTime } from '../../shared/format';
import {
  askedBy,
  columnHead,
  type Extra,
  handsIn,
  lineActs,
  lineSum,
  offBoard,
} from '../../shared/line';
import { backNote, readLong } from '../../shared/settled';
import { type ListedProject, projectLabels } from '../../shared/projects';
import type {
  Category,
  HandTask,
  TaskWait,
  TodoChange,
  TodoTalk,
  Todo,
} from '../../shared/types';
import { waitNow, waitOn } from '../../shared/waits';
import type { Reply } from './rift';
import { ConfirmDialog } from './ConfirmDialog';
import { useDraft } from './drafts';
import { Icon } from './Icon';
import {
  Asked,
  type Line,
  LinedCard,
  lineSays,
  LineSteps,
  StopCards,
  useLine,
} from './Line';
import { Markdown } from './Markdown';
import { Menu } from './Menu';
import { OtherTasks } from './Bosses';
import { PlaceButton } from './Workplace';
import { bossy } from '../../shared/bosses';
import { knownGit } from '../../shared/workplace';
import { Waited, WaitIcon } from './Waits';
import { LongRead, TakenPart } from './Took';
import { Works } from './Works';
import {
  asWorks,
  type CardAct,
  type HereWork,
  markOfWork,
  pieceRows,
  shortOf,
  workCard,
} from '../../shared/workview';
import { LookIcon } from './panels/BossPanel';

const VIEW = 'rift.board.view';
const TAB = 'rift.board.tab';
// The thing open on the board, which is there again on the way back to it.
export const BOARD_AT = 'board';

const remembered = (key: string) => {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
};
const remember = (key: string, v: string) => {
  try {
    window.localStorage.setItem(key, v);
  } catch {
    // It starts the usual way next time.
  }
};

type Asking = {
  thing: Thing;
  act: 'later' | 'drop' | 'back' | 'delete' | 'edit';
};

export function BoardPage(props: {
  boards: Boards;
  // Those of one work are one thing here (decision 0296).
  works: HereWork[];
  // What the user ended unchecked since the app began.
  justEnded: Ended;
  online: (device: string) => boolean;
  // Whether this computer is one of those with a board, how many there are, and whether none of them is there.
  self: boolean;
  computers: number;
  allAway: boolean;
  categories: DeviceCategories;
  // The devices a thing can be put on, that are online.
  devices: string[];
  deviceName: (device: string) => string;
  // What cannot be seen of these boards; failed says why one could not be read just now, without it as last read.
  notes: (boards: Boards, failed?: Record<string, string>) => string[];
  projects: Record<string, ListedProject[] | undefined>;
  // Counts up with each change of a device's board.
  moved: Record<string, number>;
  // A device answered a change with how the thing is now; was is how it stood on the page.
  onTodo: (device: string, t: Todo, was?: Thing) => void;
  now: Date;
  // Begins at what is over.
  ended?: boolean;
  lead?: ReactNode;
  onOpenTask: (device: string, id: string) => void;
  // Tells the rest of the app how the categories of a device are now.
  onCategories: (device: string, list: Category[]) => void;
  // Opens the settings of the bosses, where a category is told to begin by itself.
  onSettings: () => void;
  // Opens the new-task page to have a task do it as the user picks.
  onSetup: (t: Thing) => void;
}) {
  const { boards, categories, now } = props;
  const single = useMemo(() => things(boards), [boards]);
  const all = useMemo(
    () => asWorks(single, props.works),
    [single, props.works],
  );
  const { open: openWork } = useContext(Works);
  const tabs = tabsOf(all, categories);
  const [tab, setTab] = useState(() => remembered(TAB) ?? ALL);
  const at = tabs.some((t) => t.name === tab) ? tab : ALL;
  const [view, setView] = useState(() =>
    remembered(VIEW) === 'cards' ? 'cards' : 'list',
  );
  const [picked, setPicked] = useDraft<string | null>(BOARD_AT, null);
  const [history, setHistory] = useState(!!props.ended);
  const [adding, setAdding] = useState(false);
  const [asking, setAsking] = useState<Asking | null>(null);
  const [error, setError] = useState('');
  const shown = useMemo(
    () => (at === ALL ? all : all.filter((t) => kindOf(t, categories) === at)),
    [all, at, categories],
  );
  // What was ended before the user came here is where it belongs; the rest stays in its place until they leave.
  const [before, setBefore] = useState(props.justEnded);
  const here = useMemo(
    () => endedSince(props.justEnded, before),
    [props.justEnded, before],
  );
  const cols = useMemo(() => columnsOf(inPlace(shown, here)), [shown, here]);
  const notes = props.notes(boards);
  const hands = handsIn({ boards, categories, online: props.online, tab: at });
  // What takes a place and is no thing on the board.
  const extra = offBoard(hands, boards, props.deviceName);
  const line: Line = {
    // Each waits for a place of its own, also those of one work.
    lined: counted(columnsOf(single).lined).filter(
      (t) => at === ALL || kindOf(t, categories) === at,
    ),
    hands,
    online: props.online,
    deviceName: props.deviceName,
    onTodo: props.onTodo,
    now,
  };
  const { deviceName: name } = props;
  const greys = props.allAway ? [] : awayNotes({ boards, shown, name, now });
  const head = props.allAway
    ? awayHead({ boards, shown, known: true })
    : headline(
        columnsOf(shown),
        at,
        now,
        notes.length + greys.length > 0,
        lineSum(hands),
      );
  const longs = longAway(shown, name, now);
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  const whereIs = (t: Thing) => whereOf(t.device, { ...props, name });
  const inOrder = (
    ['you', 'now', 'finished', 'lined', 'next'] as const
  ).flatMap((c) => cols[c]);
  const alone = inOrder.filter((t) => !t.whole);
  const first = alone.find((t) => !t.off) ?? alone[0];
  const byKey = (key?: string | null) =>
    thingAt(all, key) ?? thingAt(single, key);
  // On the web nothing is kept of a device that went, not even of what is on screen.
  const from = picked?.includes('/')
    ? picked.slice(0, picked.lastIndexOf('/'))
    : '';
  const lost = !!picked && !byKey(picked) && !props.online(from) ? from : '';
  const current =
    byKey(picked) ?? (view === 'list' && !lost ? byKey(first?.key) : undefined);
  // What the user is about to confirm was asked while the device was there.
  const goneSince = (t: Thing) =>
    byKey(t.key)?.off || !props.online(t.device) ? wentAway : '';

  const autos = autosOf(categories, props.devices, at);
  // How many were begun today changes with the board.
  const { onCategories } = props;
  const beat = autos.on
    .map((x) => `${x.device} ${props.moved[x.device] ?? 0}`)
    .join('\n');
  useEffect(() => {
    for (const line of new Set(beat ? beat.split('\n') : [])) {
      const device = line.slice(0, line.indexOf(' '));
      void window.rift
        .categories(device)
        .then((r) => r.ok && onCategories(device, r.data));
    }
  }, [beat, onCategories]);
  const pause = async () => {
    for (const { device, category: c } of autos.on) {
      const r = await window.rift.updateCategory(device, c.id, {
        auto: { on: false, per_day: c.auto?.per_day ?? 5 },
      });
      if (!r.ok) return setError(r.error);
      const list = await window.rift.categories(device);
      if (list.ok) onCategories(device, list.data);
    }
  };

  const { onTodo } = props;
  // took says what a change came to, and has the board show it.
  const took = useCallback(
    (device: string, r: Reply<Todo>) => {
      if (r.ok) onTodo(device, r.data);
      return r.ok ? '' : r.error;
    },
    [onTodo],
  );
  const change = useCallback(
    async (t: Thing, req: TodoChange) => {
      const r = await window.rift.changeTodo(t.device, t.id, req);
      setError(took(t.device, r));
      return r.ok;
    },
    [took],
  );
  // end ends what is finished or takes that back, and says why it could not.
  const end = async (t: Thing, a: EndAct) => {
    const req = changeFor(t, a);
    const r = req && (await window.rift.changeTodo(t.device, t.id, req));
    if (r?.ok) onTodo(t.device, r.data, t);
    return !r || r.ok ? '' : notEnded(a, r.error);
  };
  const starting = useRef(new Set<string>());
  const start = async (t: Thing) => {
    if (needsSetup(t)) return props.onSetup(t);
    if (starting.current.has(t.key)) return;
    starting.current.add(t.key);
    const r = await window.rift.startTodo(t.device, t.id, t.version);
    starting.current.delete(t.key);
    if (!r.ok && needsSetup(t, r.status)) return props.onSetup(t);
    setError(took(t.device, r));
  };
  const act = (t: Thing, a: BoardAct) => {
    if (t.off) return;
    setError('');
    const req = changeFor(t, a);
    if (req) return void change(t, req);
    switch (a) {
      case 'open':
        return t.task_id && props.onOpenTask(t.device, t.task_id);
      case 'setup':
        return props.onSetup(t);
      case 'line':
        return void window.rift
          .moveTodo(t.device, t.id, { version: t.version, move: 'on' })
          .then((r) => setError(took(t.device, r)));
      case 'start':
        return void start(t);
      case 'resume':
        return void window.rift
          .todoBack(t.device, t.id, GO_ON)
          .then((r) => setError(took(t.device, r)));
      case 'later':
      case 'drop':
      case 'back':
      case 'delete':
        return setAsking({ thing: t, act: a });
    }
  };

  const headOf = (c: Place) => {
    const { count, note } = columnHead(c, cols, hands, autos.on.length > 0);
    return { count, note: note ?? columnNote[c] };
  };
  const openHand = (t: HandTask, device: string) =>
    props.onOpenTask(t.device_id || device, t.task_id);

  const seg = (
    <div className="bd-view" role="radiogroup" aria-label="样子">
      {(['list', 'cards'] as const).map((v) => (
        <button
          key={v}
          role="radio"
          aria-checked={view === v}
          aria-label={v === 'list' ? '列表' : '卡片'}
          title={v === 'list' ? '列表' : '卡片'}
          onClick={() => {
            setView(v);
            remember(VIEW, v);
          }}
        >
          <Icon name={v} size={14} />
        </button>
      ))}
    </div>
  );
  const top = (
    <>
      {tabs.length > 0 && (
        <div className="bd-tabs" role="tablist" aria-label="看哪一类">
          {tabs.map((t) => (
            <button
              key={t.name}
              role="tab"
              aria-selected={t.name === at}
              onClick={() => {
                setTab(t.name);
                remember(TAB, t.name);
              }}
            >
              {t.label}
              {t.waiting > 0 && <i>{t.waiting}</i>}
            </button>
          ))}
        </div>
      )}
      <div className="bd-head">
        <div className="grow">
          <h1>{head.title}</h1>
          {head.sub && <p>{head.sub}</p>}
        </div>
        <button
          className="hbtn icon"
          aria-label="加一件事"
          title="加一件事"
          onClick={() => setAdding(true)}
        >
          <Icon name="plus" />
        </button>
        {seg}
      </div>
      {greys.length + notes.length > 0 && (
        <div className="bd-notes">
          {greys.map((n) => (
            <p key={n} role="note" className="bd-off">
              <i className="nd hollow" />
              <span>{n}</span>
            </p>
          ))}
          {notes.map((n) => (
            <p key={n} role="note">
              {n}
            </p>
          ))}
        </div>
      )}
      <StopCards
        hands={hands}
        lined={line.lined}
        now={now}
        onOpenTask={openHand}
      />
      {autos.on.length > 0 ? (
        <div className="bd-auto on">
          <span>{autos.text}</span>
          <button onClick={() => void pause()}>暂停</button>
        </div>
      ) : (
        autos.able &&
        counted(cols.next).length > 0 && (
          <div className="bd-auto">
            <span>可以让设备空闲时自己做“接下来”里普通的事</span>
            <button onClick={props.onSettings}>去打开</button>
          </div>
        )
      )}
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
    </>
  );
  const long = readLong(cols.you, props.online);
  const { find } = useContext(OtherTasks);
  const waitOf = (t: Thing) =>
    waitOn(t, t.task_id ? find(t.device, t.task_id) : undefined, props.online);
  const handWait = (x: Extra) =>
    waitNow(find(x.device, x.task_id), props.online);
  const row = (t: Thing) => {
    if (t.whole)
      return (
        <WorkRow
          key={t.key}
          w={t.whole}
          where={whereIs({ ...t, device: t.whole.device })}
          online={props.online}
          onOpen={() => openWork(t.whole!)}
        />
      );
    const lined = !t.off && placeOf(t) === 'lined' && lineSays(t, line);
    const where = whereIs(t);
    const wait = waitOf(t);
    // That it is stuck goes before what it waits for.
    const says = wait && !t.card?.blocked;
    return (
      <button
        key={t.key}
        className={`bd-row${t.key === current?.key ? ' on' : ''}${t.off ? ' off' : ''}`}
        onClick={() => setPicked(t.key)}
      >
        <Mark t={t} wait={!!wait} />
        <span>
          <b>{t.title}</b>
          <small
            title={says ? t.card?.doing : undefined}
            className={
              lined ? `all${lined.bad ? ' bad' : ''}` : says ? 'all' : undefined
            }
          >
            {says ? (
              <>
                {where && `在「${where}」上，`}
                <Waited wait={wait} />
              </>
            ) : t.off ? (
              t.off.long ? (
                wasText(t)
              ) : (
                offRow(t, name)
              )
            ) : (
              [where && `在「${where}」上`, lined ? lined.text : noteOf(t, now)]
                .filter(Boolean)
                .join('，')
            )}
          </small>
        </span>
      </button>
    );
  };
  const card = (t: Thing) =>
    t.whole ? (
      <WorkCard
        key={t.key}
        w={t.whole}
        where={whereIs({ ...t, device: t.whole.device })}
        now={now}
        online={props.online}
        onGoOn={(x) => act(x, 'resume')}
        onOpenTask={props.onOpenTask}
        onThing={(x) => setPicked(x.key)}
        onError={setError}
      />
    ) : t.off && !t.ended ? (
      <OffCard
        key={t.key}
        t={t}
        on={t.key === picked}
        name={name}
        now={now}
        onOpen={() => setPicked(t.key)}
      />
    ) : placeOf(t) === 'lined' ? (
      <LinedCard
        key={t.key}
        t={t}
        line={line}
        on={t.key === picked}
        onOpen={() => setPicked(t.key)}
      />
    ) : (
      <Card
        key={t.key}
        t={t}
        on={t.key === picked}
        kind={at === ALL ? kindOf(t, categories) : ''}
        where={whereIs(t)}
        wait={waitOf(t)}
        now={now}
        online={reachable(t, props.online)}
        onOpen={() => setPicked(t.key)}
        onAct={(a) => act(t, a)}
        onEnd={(a) => end(t, a)}
      />
    );
  const doneLine = cols.done.length > 0 && (
    <button
      className="bd-done"
      onClick={() => {
        setBefore(props.justEnded);
        setHistory(true);
      }}
    >
      <span className="ic done">
        <Icon name="check" />
      </span>
      <b>{columns.done}</b>
      <span className="grow">
        {cols.done
          .slice(0, 2)
          .map((t) => t.title)
          .join('　')}
      </span>
      <Icon name="chevron" size={14} />
    </button>
  );
  const detail = current && (
    <ThingDetail
      key={current.key}
      thing={current}
      deviceName={
        props.devices.length > 1 || current.off ? name(current.device) : ''
      }
      name={name}
      moved={props.moved[current.device] ?? 0}
      wait={waitOf(current)}
      now={now}
      line={line}
      online={reachable(current, props.online)}
      ended={isEnded(props.justEnded, current)}
      onAct={(a) => act(current, a)}
      onEnd={(a) =>
        // It keeps the place it has in the list.
        end(cols.finished.find((t) => t.key === current.key) ?? current, a)
      }
      onEdit={() => setAsking({ thing: current, act: 'edit' })}
      onOpenTask={(id) => props.onOpenTask(current.device, id)}
      onClose={view === 'cards' ? () => setPicked(null) : undefined}
    />
  );

  const longLines = longs.map((l) => (
    <LongLine
      key={l.device}
      l={l}
      open={opened.has(l.device)}
      onFlip={() =>
        setOpened((o) => {
          const next = new Set(o);
          if (!next.delete(l.device)) next.add(l.device);
          return next;
        })
      }
    >
      {l.things.map(row)}
    </LongLine>
  ));
  const side = lost ? (
    <section className="bd-detail">
      {view === 'cards' && (
        <button
          className="hbtn icon plain bd-close"
          aria-label="关上"
          onClick={() => setPicked(null)}
        >
          <Icon name="close" />
        </button>
      )}
      <div className="bd-in">
        <p className="bd-lost" role="status">
          「{name(lost)}」离线了，连上后才能看这件事
        </p>
      </div>
    </section>
  ) : (
    detail
  );

  return (
    <main className={`main board ${view}`} aria-label="任务板">
      <div className="head bare">{props.lead}</div>
      {history ? (
        <History
          devices={props.devices}
          notes={props.notes}
          keep={(t) => at === ALL || kindOf(t, categories) === at}
          now={now}
          onBack={() => setHistory(false)}
          onPick={(t) => {
            setHistory(false);
            setPicked(t.key);
          }}
          onError={setError}
        />
      ) : view === 'list' ? (
        <div className="bd-list">
          <nav className="bd-side" aria-label="任务板上的事">
            {top}
            <div className="bd-rows">
              {openColumns.map((c) => {
                const { count, note } = headOf(c);
                const more = c === 'now' ? extra : [];
                return (
                  cols[c].length + more.length > 0 && (
                    <section key={c} aria-label={columns[c]}>
                      {c !== 'you' && (
                        <h2>
                          {columns[c]}
                          {c === 'later' && ` ${count}`}
                          {(note || (c === 'now' && hands.length > 0)) && (
                            <em>
                              {[c === 'now' && count, note]
                                .filter(Boolean)
                                .join('，')}
                            </em>
                          )}
                        </h2>
                      )}
                      {cols[c].filter((t) => !long.includes(t)).map(row)}
                      {c === 'you' && (
                        <LongRead list={long}>{long.map(row)}</LongRead>
                      )}
                      {more.map((x) => {
                        const wait = handWait(x);
                        return (
                          <button
                            key={x.task_id}
                            className="bd-row"
                            onClick={() => openHand(x, x.device)}
                          >
                            <span className={wait ? 'ic muted' : 'ic'}>
                              {wait ? <WaitIcon /> : <span className="spin" />}
                            </span>
                            <span>
                              <b>{x.title}</b>
                              <small>
                                <ExtraNote x={x} wait={wait} />
                              </small>
                            </span>
                          </button>
                        );
                      })}
                    </section>
                  )
                );
              })}
              {longLines}
              {shown.length === 0 && !props.allAway && (
                <p className="bd-none">
                  想到什么要做的，点上面的加号记下来。Agent
                  发现该做的事，也会加到这里。
                </p>
              )}
            </div>
            {doneLine}
          </nav>
          <div className="bd-main">{side}</div>
        </div>
      ) : (
        <div className="bd-cards">
          <div className="bd-top">{top}</div>
          <div className={`bd-cols${cols.finished.length ? ' four' : ''}`}>
            {inCards(cols).map((under) => (
              <div key={under[0]} className={`bd-col in-${under.at(-1)}`}>
                {under.map((c) => (
                  <section key={c} aria-label={columns[c]}>
                    <h2>
                      {columns[c]} <small>{headOf(c).count}</small>
                      {headOf(c).note && <em>{headOf(c).note}</em>}
                    </h2>
                    {c === 'you' && (
                      <LongRead list={long}>{long.map(card)}</LongRead>
                    )}
                    {cols[c].filter((t) => !long.includes(t)).map(card)}
                    {c === 'now' &&
                      extra.map((x) => (
                        <ExtraCard
                          key={x.task_id}
                          x={x}
                          wait={handWait(x)}
                          onOpen={() => openHand(x, x.device)}
                        />
                      ))}
                    {c === 'next' && cols.later.length > 0 && (
                      <>
                        <h2 className="bd-later">
                          {columns.later} <small>{headOf('later').count}</small>
                        </h2>
                        {cols.later.map(row)}
                      </>
                    )}
                  </section>
                ))}
              </div>
            ))}
          </div>
          {longs.length > 0 && <div className="bd-longs">{longLines}</div>}
          {doneLine}
          {side && <div className="bd-drawer">{side}</div>}
        </div>
      )}
      {adding && (
        <ThingForm
          title="加一件事"
          devices={props.devices}
          deviceName={props.deviceName}
          projects={props.projects}
          onCancel={() => setAdding(false)}
          onSave={async (device, req) => {
            const r = await window.rift.addTodo(device, req);
            if (!r.ok) return r.error;
            took(device, r);
            setAdding(false);
            setPicked(device ? `${device}/${r.data.id}` : r.data.id);
            return '';
          }}
        />
      )}
      {asking?.act === 'edit' && (
        <ThingForm
          title="改这件事"
          thing={asking.thing}
          devices={[asking.thing.device]}
          deviceName={props.deviceName}
          projects={props.projects}
          onCancel={() => setAsking(null)}
          onSave={async (device, req) => {
            const gone = goneSince(asking.thing);
            if (gone) return gone;
            const r = await window.rift.changeTodo(device, asking.thing.id, {
              ...req,
              version: asking.thing.version,
            });
            if (!r.ok) return r.error;
            took(device, r);
            setAsking(null);
            return '';
          }}
        />
      )}
      {asking && asking.act !== 'edit' && (
        <AskThing
          asking={asking}
          onCancel={() => setAsking(null)}
          onDone={async (text, day) => {
            const { thing: t, act: a } = asking;
            const gone = goneSince(t);
            if (gone) return gone;
            if (a === 'delete') {
              const r = await window.rift.deleteTodo(t.device, t.id);
              if (r.ok) setAsking(null);
              return r.ok ? '' : r.error;
            }
            const r =
              a === 'back'
                ? await window.rift.todoBack(t.device, t.id, text)
                : await window.rift.changeTodo(t.device, t.id, {
                    version: t.version,
                    note: text,
                    ...(a === 'later'
                      ? { state: 'later', remind_at: day }
                      : { state: 'dropped' }),
                  });
            if (r.ok) setAsking(null);
            return took(t.device, r);
          }}
        />
      )}
    </main>
  );
}

// inCards are the columns of cards, some with two kinds below each other. What is finished has one only while there is
// something: most of the time there is not.
const inCards = (cols: Record<Place, Thing[]>): Place[][] => [
  ['you'],
  ['now'],
  ...(cols.finished.length ? [['finished' as const]] : []),
  cols.lined.length ? ['lined', 'next'] : ['next'],
];

// ExtraCard is a task that takes a place and has nothing on the board, such as one that merges.
function ExtraCard({
  x,
  wait,
  onOpen,
}: {
  x: Extra;
  wait?: TaskWait;
  onOpen: () => void;
}) {
  return (
    <article className="bd-card slim">
      <button className="bd-card-open" onClick={onOpen}>
        <b>{x.title}</b>
        <small>
          {wait ? <WaitIcon /> : <span className="spin" />}
          <span>
            <ExtraNote x={x} wait={wait} />
          </span>
        </small>
      </button>
    </article>
  );
}

const ExtraNote = ({ x, wait }: { x: Extra; wait?: TaskWait }) =>
  wait ? (
    <>
      {x.where && `${x.where}，`}
      <Waited wait={wait} />
    </>
  ) : (
    x.note
  );

const endIcons = {
  done: 'check',
  dropped: 'close',
  replaced: 'forward',
} as const;

// LongLine is a device that was not there for a week, with its things behind it.
function LongLine(props: {
  l: LongAway;
  open: boolean;
  onFlip: () => void;
  children: ReactNode;
}) {
  const { l, open } = props;
  return (
    <section aria-label={l.title}>
      <button
        className="bd-longoff"
        aria-expanded={open}
        onClick={props.onFlip}
      >
        <i className="nd hollow" />
        <span className="grow">
          {l.title}
          <small>{l.note}</small>
        </span>
        <span className={`chev${open ? ' open' : ''}`}>
          <Icon name="chevron" size={14} />
        </span>
      </button>
      {open && props.children}
    </section>
  );
}

// OffCard is how something was when its device was last there (decision 0279).
function OffCard(props: {
  t: Thing;
  on: boolean;
  name: (device: string) => string;
  now: Date;
  onOpen: () => void;
}) {
  const { t } = props;
  return (
    <article className={`bd-card off${props.on ? ' on' : ''}`}>
      <button className="bd-card-open" onClick={props.onOpen}>
        <b>{t.title}</b>
        <span>{wasText(t)}</span>
      </button>
      <footer>
        <span className="dv">
          <i className="nd hollow" />
          {offPlace(t, props.name)}
        </span>
        <span className="grow" />
        {t.off && <time>{seenAt(t.off, props.now)} 看到的</time>}
      </footer>
    </article>
  );
}

function Mark({ t, wait }: { t: Thing; wait?: boolean }) {
  if (t.off && !t.ended)
    return (
      <span className="ic">
        <i className="bd-hol" />
      </span>
    );
  switch (placeOf(t)) {
    case 'you':
      return (
        <span className="ic">
          <i className="aw" />
        </span>
      );
    case 'now':
      return wait ? (
        <span className="ic muted">
          <WaitIcon />
        </span>
      ) : (
        <span className="ic">
          <span className="spin" />
        </span>
      );
    case 'finished':
      return (
        <span className="ic settled">
          <Icon name={t.ended ? 'check' : 'check-ring'} />
        </span>
      );
    case 'lined':
    case 'next':
      return (
        <span className="ic">
          <i className={t.moving ? 'bd-ring' : 'bd-dash'} />
        </span>
      );
    case 'later':
      return (
        <span className="ic">
          <i className="bd-sq" />
        </span>
      );
    default: {
      const { how } = endOf(t);
      return (
        <span className={`ic ${how === 'done' ? 'done' : 'settled'}`}>
          <Icon name={endIcons[how]} />
        </span>
      );
    }
  }
}

// EndButton ends what is finished without waiting for the check, or takes that back. The second click of two in a row was
// meant for what stood there before.
function EndButton(props: {
  act: EndAct;
  name: string;
  small?: boolean;
  onEnd: (a: EndAct) => Promise<string>;
  onError: (e: string) => void;
}) {
  const { act } = props;
  const { label } = endActs[act];
  const [busy, setBusy] = useState(false);
  return (
    <button
      className={`btn${props.small ? ' sm' : ''} ${act === 'next' ? 'back' : 'secondary'}`}
      aria-label={`${label}：${props.name}`}
      aria-disabled={busy}
      onClick={(e) => {
        if (busy || e.detail > 1) return;
        setBusy(true);
        void props.onEnd(act).then((err) => {
          props.onError(err);
          setBusy(false);
        });
      }}
    >
      {label}
    </button>
  );
}

// FinishedCard is what has yet to be checked, or was until the user ended it. Nothing is asked of them about it, so it
// takes less room.
function FinishedCard(props: {
  t: Thing;
  on: boolean;
  now: Date;
  online: boolean;
  onOpen: () => void;
  onEnd: (a: EndAct) => Promise<string>;
}) {
  const { t, now } = props;
  const [error, setError] = useState('');
  const act = endActOf(t);
  const says = props.online ? noteOf(t, now) : awayToEnd(act);
  return (
    <article
      className={`bd-card slim${props.on ? ' on' : ''}${t.ended ? ' ended' : ''}`}
    >
      <button className="bd-card-open" onClick={props.onOpen}>
        <b>{t.title}</b>
        <small
          className={error ? 'bad' : undefined}
          role={error ? 'alert' : undefined}
          title={error || says}
        >
          <Icon name={t.ended ? 'check' : 'check-ring'} size={13} />
          <span>{error || says}</span>
          {!error && !t.ended && props.online && (
            <time>· {relativeTime(t.updated_at, now)}</time>
          )}
        </small>
      </button>
      {props.online && (
        <EndButton
          act={act}
          name={t.title}
          small
          onEnd={props.onEnd}
          onError={setError}
        />
      )}
    </article>
  );
}

function Card(props: {
  t: Thing;
  on: boolean;
  kind: string;
  where: string;
  wait?: TaskWait;
  now: Date;
  online: boolean;
  onOpen: () => void;
  onAct: (a: BoardAct) => void;
  onEnd: (a: EndAct) => Promise<string>;
}) {
  const { t, now } = props;
  const place = placeOf(t);
  const wait = place === 'you' ? waitOf(t) : undefined;
  const says = cardText(t, now);
  const bad = wait === 'stopped' && t.halt?.why === 'error';
  const moving = movingText(t);
  if (moving)
    return (
      <article className={`bd-card slim${props.on ? ' on' : ''}`}>
        <button className="bd-card-open" onClick={props.onOpen}>
          <b>{t.title}</b>
          <small>
            <i className="bd-ring" />
            {moving.now}
          </small>
          {t.moving?.unsure && <span>{moving.why}</span>}
        </button>
      </article>
    );
  if (place === 'finished') return <FinishedCard {...props} />;
  return (
    <article className={`bd-card${props.on ? ' on' : ''}`}>
      <button className="bd-card-open" onClick={props.onOpen}>
        <b>{t.title}</b>
        {/* That it is being done is all there would be to say. */}
        {!(props.wait && !t.card?.doing && !t.card?.blocked) && (
          <span className={bad ? 'bad' : undefined}>{says}</span>
        )}
      </button>
      {props.wait && (
        <div className="bd-wait tnum">
          <WaitIcon size={12} />
          <Waited wait={props.wait} />
        </div>
      )}
      {place !== 'now' && <Acts list={actsOf(t).main} onAct={props.onAct} />}
      <footer>
        <span className="grow">
          {[props.where, props.kind, originOf(t)].filter(Boolean).join(' · ')}
        </span>
        <time>{relativeTime(t.updated_at, now)}</time>
      </footer>
    </article>
  );
}

// WorkRow and WorkCard are a whole work among the things on the board; they lead to its conversation.
function WorkRow(props: {
  w: HereWork;
  where: string;
  online: (device: string) => boolean;
  onOpen: () => void;
}) {
  const { w, where } = props;
  const mark = markOfWork(w);
  return (
    <button className={`bd-row${w.away ? ' off' : ''}`} onClick={props.onOpen}>
      <span className="ic">
        {mark === 'you' ? (
          <i className="aw" />
        ) : mark === 'goes' ? (
          <span className="spin" />
        ) : (
          <Icon name="flag" size={14} />
        )}
      </span>
      <span>
        <b>{w.title}</b>
        <small>
          {[
            where && `在「${where}」上`,
            `工作，${shortOf(w, pieceRows(w, props.online))}`,
          ]
            .filter(Boolean)
            .join('，')}
        </small>
      </span>
    </button>
  );
}

function WorkCard(props: {
  w: HereWork;
  where: string;
  now: Date;
  online: (device: string) => boolean;
  // Has what stopped go on.
  onGoOn: (t: Thing) => void;
  onOpenTask: (device: string, id: string) => void;
  // Opens one thing of it in full.
  onThing: (t: Thing) => void;
  // Says on the page why something was not done: read again, the card may stand in another place.
  onError: (why: string) => void;
}) {
  const { w, onError } = props;
  const { open, end, bossOf } = useContext(Works);
  const [busy, setBusy] = useState(false);
  const card = workCard(w, { online: props.online });
  const run = async (a: CardAct) => {
    onError('');
    switch (a.act) {
      case 'fine': {
        setBusy(true);
        onError((await end(w)) ?? '');
        return setBusy(false);
      }
      case 'back':
        return open(w, true);
      case 'open':
        return open(w);
      case 'goOn':
        return a.piece.thing && props.onGoOn(a.piece.thing);
      case 'thing':
        return a.piece.thing && props.onThing(a.piece.thing);
      case 'see':
        return (
          a.piece.task && props.onOpenTask(a.piece.task.device, a.piece.task.id)
        );
    }
  };
  return (
    <article className={`bd-card wk-card${w.away ? ' off' : ''}`}>
      <button className="bd-card-open" onClick={() => open(w)}>
        <b>{w.title}</b>
        {card.text && <span>{card.text}</span>}
      </button>
      {card.rows.length > 0 && (
        <ul className="bd-parts">
          {card.rows.map((r) => (
            <li key={r.key}>
              {r.look === 'lined' ? (
                <span className="ic">
                  <i className="bd-dash" />
                </span>
              ) : (
                <LookIcon look={r.look} />
              )}
              <b title={r.name}>{r.name}</b>
              <small className={r.bad ? 'bad' : undefined} title={r.note}>
                {r.note}
              </small>
            </li>
          ))}
        </ul>
      )}
      {card.more && (
        <p className="bd-rest">
          {card.more.yours && (
            <i className="aw" role="img" aria-label="有等你的" />
          )}
          <span>
            {card.more.text}
            {card.more.bad && <span className="bad">{card.more.bad}</span>}
            {card.more.bad && card.more.rest && '，'}
            {card.more.rest}
          </span>
        </p>
      )}
      {card.acts.length > 0 && !bossOf(w).off && (
        <div className="bd-acts">
          {card.acts.map((a, i) => (
            <button
              key={a.act}
              className={`btn ${i === 0 ? 'primary' : 'secondary'}`}
              disabled={busy}
              onClick={() => void run(a)}
            >
              {a.label}
            </button>
          ))}
        </div>
      )}
      <footer>
        <span className="grow">
          {[card.foot, props.where, w.away && '离线']
            .filter(Boolean)
            .join(' · ')}
        </span>
        <time>{relativeTime(w.active_at, props.now)}</time>
      </footer>
    </article>
  );
}

function Acts(props: {
  list: BoardChoice[];
  onAct: (a: BoardAct) => void;
  children?: ReactNode;
}) {
  return (
    <div className="bd-acts">
      {props.list.map((c, i) => (
        <button
          key={c.act}
          className={`btn ${i === 0 ? 'primary' : 'secondary'}`}
          onClick={() => props.onAct(c.act)}
        >
          {c.label}
        </button>
      ))}
      {props.children}
    </div>
  );
}

// ThingDetail is one thing in full, and the talk about it.
function ThingDetail(props: {
  thing: Thing;
  deviceName: string;
  name: (device: string) => string;
  moved: number;
  wait?: TaskWait;
  now: Date;
  line: Line;
  online: boolean;
  // The user ended it unchecked since the app began.
  ended: boolean;
  onAct: (a: BoardAct) => void;
  onEnd: (a: EndAct) => Promise<string>;
  onEdit: () => void;
  onOpenTask: (id: string) => void;
  onClose?: () => void;
}) {
  const { thing: t } = props;
  const [talk, setTalk] = useState<TodoTalk[]>([]);
  const [text, setText] = useDraft(`thing ${t.key}`, '');
  const [error, setError] = useState('');
  const [notDone, setNotDone] = useState('');
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const end = useRef<HTMLDivElement>(null);
  const { device, id } = t;
  const load = useCallback(
    () => window.rift.todoTalk(device, id).then((r) => r.ok && setTalk(r.data)),
    [device, id],
  );
  useEffect(() => void load(), [load, props.moved]);
  useEffect(() => {
    if (talk.length) end.current?.scrollIntoView({ block: 'end' });
  }, [talk]);
  const thinking = talk.length > 0 && !talk[talk.length - 1].answer;
  const ask = async (q: string) => {
    if (!q.trim() || thinking || t.off) return;
    const r = await window.rift.askTodo(device, id, q.trim());
    setError(r.ok ? '' : r.error);
    if (!r.ok) return;
    setText('');
    setTalk((l) => [...l, r.data]);
  };
  const { main, more } = actsOf(t);
  const place = placeOf(t);
  const task = useContext(OtherTasks).find(device, t.task_id ?? '');
  const waits = useLine(t, props.line.onTodo);
  const inLine =
    place === 'lined' && props.online
      ? lineActs(t, props.line.lined, props.line.hands)
      : [];
  const [begin] = inLine;
  const near = inLine.filter((a) => ['start', 'first', 'off'].includes(a.act));
  const bar = t.off && offBar(t, props.name, props.now);
  return (
    <section className="bd-detail" aria-label={t.title}>
      {props.onClose && (
        <button
          className="hbtn icon plain bd-close"
          aria-label="关上"
          onClick={props.onClose}
        >
          <Icon name="close" />
        </button>
      )}
      <div className="bd-scroll">
        <div className="bd-in">
          <p className="bd-from">
            {[originOf(t), props.deviceName].filter(Boolean).join(' · ')}
          </p>
          <h1>{t.title}</h1>
          {task && !bossy(task) && (
            <div className="bd-where">
              <PlaceButton key={task.key} task={task} git={knownGit(task)} />
            </div>
          )}
          {t.text && (
            <div className="md">
              <Markdown text={t.text} />
            </div>
          )}
          <TakenPart t={t} now={props.now} />
          {partsOf(t).map(([name, said]) => (
            <div key={name} className="bd-part">
              <b>{name}</b>
              <div className="md">
                <Markdown text={said} />
              </div>
            </div>
          ))}
          {place === 'now' && t.card && <Progress t={t} wait={props.wait} />}
          {place === 'finished' && <Finished t={t} />}
          {place === 'lined' && (
            <LineSteps t={t} line={props.line} says={waits.says} />
          )}
          {place !== 'lined' && t.queue && <Asked t={t} who={askedBy(t)} />}
          {t.clash?.map((c) => (
            <p key={c.file + c.task_id} className="bd-clash">
              <Icon name="alert" size={13} />
              <button onClick={() => props.onOpenTask(c.task_id)}>
                「{c.title}」
              </button>
              也在改 {c.file}，合在一起时可能冲突
            </p>
          ))}
          {props.ended && (
            <div className="bd-over">
              <span className="grow">
                {endedText.title}
                <small>
                  {props.online ? endedText.note : awayToEnd('next')}
                </small>
              </span>
              {props.online && (
                <EndButton
                  act="next"
                  name={t.title}
                  small
                  onEnd={props.onEnd}
                  onError={setNotDone}
                />
              )}
            </div>
          )}
          {bar && !props.ended && (
            <div className="bd-offbar" role="note">
              <b>
                <i className="nd hollow" />
                {bar.title}，{bar.until}
              </b>
              <span>{bar.text}</span>
            </div>
          )}
          {!bar && (
            <>
              {!t.moving && (
                <Acts
                  list={
                    t.settled
                      ? [...main, ...more.filter((c) => c.act === 'open')]
                      : main
                  }
                  onAct={props.onAct}
                >
                  {near.map((a, i) => (
                    <button
                      key={a.act}
                      className={`btn ${i === 0 ? 'primary' : 'secondary'}`}
                      disabled={waits.busy}
                      onClick={() => void waits.act(a.act)}
                    >
                      {a.label}
                    </button>
                  ))}
                  {place === 'finished' && props.online && (
                    <EndButton
                      act="done"
                      name={t.title}
                      onEnd={props.onEnd}
                      onError={setNotDone}
                    />
                  )}
                  <button
                    className="hbtn icon plain"
                    aria-label="更多"
                    aria-haspopup="menu"
                    onClick={(e) => {
                      const r = e.currentTarget.getBoundingClientRect();
                      setMenu({ x: r.left, y: r.bottom + 4 });
                    }}
                  >
                    <Icon name="more" />
                  </button>
                </Acts>
              )}
              {t.settled && <p className="bd-say">{backNote(t)}</p>}
              {place === 'finished' && (
                <p className="bd-say">
                  {props.online ? `${endedText.before}。` : awayToEnd('done')}
                </p>
              )}
            </>
          )}
          {begin && (
            <p
              className={`bd-say${waits.error ? ' bad' : ''}`}
              role={waits.error ? 'alert' : undefined}
            >
              {waits.error || `「${begin.label}」${begin.note}。`}
            </p>
          )}
          {waits.dialog}
          {notDone && (
            <p className="bd-say bad" role="alert">
              {notDone}
            </p>
          )}
          <hr />
          {talk.map((x) => (
            <div key={x.seq}>
              <div className="me">
                <div className="me-text">{x.question}</div>
              </div>
              <div className="answer">
                <p className="origin">
                  {x.from ? `「${x.from.title}」的 Agent` : 'Agent'}
                </p>
                {x.answer ? (
                  <div className={`md${x.failed ? ' bd-failed' : ''}`}>
                    <Markdown text={x.answer} />
                  </div>
                ) : (
                  <span className="spin" role="status" aria-label="正在回答" />
                )}
              </div>
            </div>
          ))}
          <div ref={end} />
        </div>
      </div>
      <div className="bd-ask">
        {error && (
          <div className="form-err" role="alert">
            {error}
          </div>
        )}
        {!t.off && (
          <div className="bd-quick">
            {quickAsks(t).map((q) => (
              <button key={q} disabled={thinking} onClick={() => void ask(q)}>
                {q}
              </button>
            ))}
          </div>
        )}
        <div className={`box${t.off ? ' no' : ''}`}>
          <input
            aria-label="接着聊这件事"
            placeholder={t.off ? askAway(t, props.name) : '接着聊这件事'}
            disabled={!!t.off}
            value={t.off ? '' : text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.nativeEvent.isComposing)
                void ask(text);
            }}
          />
          <button
            className="send"
            aria-label="问"
            disabled={!text.trim() || thinking || !!t.off}
            onClick={() => void ask(text)}
          >
            <Icon name="up" size={16} />
          </button>
        </div>
        {t.off ? (
          talk.length === 0 && <p>{talkAway}</p>
        ) : (
          <p>只是聊，不会开始做，也不改文件</p>
        )}
      </div>
      {menu && !t.off && (
        <Menu
          x={menu.x}
          y={menu.y}
          label="这件事"
          items={[
            ...inLine
              .filter((a) => !near.includes(a))
              .map((a) => ({
                label: a.label,
                onPick: () => void waits.act(a.act),
              })),
            { label: '改标题和说明', onPick: props.onEdit },
            ...more
              .filter((c) => !t.settled || c.act !== 'open')
              .map((c) => ({
                label: c.label,
                danger: c.act === 'delete',
                onPick: () => props.onAct(c.act),
              })),
          ]}
          onClose={() => setMenu(null)}
        />
      )}
    </section>
  );
}

// Finished says what was done and what comes next; the words of the agent about it are full of what only a boss asks for.
function Finished({ t }: { t: Thing }) {
  return (
    <>
      <ul className="bd-steps" aria-label="进展">
        {t.card?.did?.map((d) => (
          <li key={d} className="done">
            <Icon name="check" size={13} />
            {d}
          </li>
        ))}
        <li className="on">
          <Icon name="check-ring" size={13} />
          {finishedText.now}
        </li>
        <li>
          <i className="bd-dash" />
          {finishedText.next}
        </li>
      </ul>
      {t.result && (
        <details className="bd-more">
          <summary>
            <Icon name="chevron" size={12} />
            {finishedText.words}
          </summary>
          <div className="md">
            <Markdown text={t.result} />
          </div>
        </details>
      )}
    </>
  );
}

// Progress is what the agent that does it says about its work.
function Progress({ t, wait }: { t: Thing; wait?: TaskWait }) {
  const { did = [], doing, next, blocked } = t.card ?? {};
  return (
    <ul className="bd-steps" aria-label="进展">
      {did.map((d) => (
        <li key={d} className="done">
          <Icon name="check" size={13} />
          {d}
        </li>
      ))}
      {doing && (
        <li className="on">
          {t.off ? (
            <i className="bd-hol" />
          ) : wait ? (
            <WaitIcon />
          ) : (
            <span className="spin" />
          )}
          {doing}
        </li>
      )}
      {wait && (
        <li>
          {doing ? <i /> : <WaitIcon />}
          <span>
            <Waited wait={wait} />
          </span>
        </li>
      )}
      {blocked && (
        <li className="bad">
          <Icon name="alert" size={13} />
          卡住了：{blocked}
        </li>
      )}
      {next && (
        <li>
          <i className="bd-dash" />
          {next}
        </li>
      )}
    </ul>
  );
}

// AskThing asks what is needed for something the user picked.
export function AskThing(props: {
  asking: Asking;
  title?: string;
  onCancel: () => void;
  // Resolves with why it did not work, or ''.
  onDone: (text: string, day: string) => Promise<string>;
}) {
  const { thing: t, act } = props.asking;
  const [text, setText] = useState(act === 'later' ? (t.note ?? '') : '');
  const [day, setDay] = useState(t.remind_at ?? '');
  const [error, setError] = useState('');
  const says = {
    later: {
      title: '暂时不做',
      body: '先放着，Agent 不会去做。',
      label: '为什么先不做（可以不写）',
      go: '放下',
    },
    drop: {
      title: '不做了',
      body: '放进「已结束」，能拿回来。以后 Agent 再提同样的事会被拦下。',
      label: '为什么不做（可以不写）',
      go: '不做了',
    },
    back: {
      title: '还有问题',
      body: '你写的话会直接发给做这件事的 Agent。',
      label: '哪里不对',
      go: '退回去改',
    },
    delete: {
      title: `删除「${t.title}」？`,
      body: '连同问过的话一起删掉，不能恢复。做它的会话不会删。',
      label: '',
      go: '删除',
    },
    edit: { title: '', body: '', label: '', go: '' },
  }[act];
  return (
    <ConfirmDialog
      title={props.title ?? says.title}
      body={says.body}
      confirmLabel={says.go}
      disabled={act === 'back' && !text.trim()}
      error={error}
      onCancel={props.onCancel}
      onConfirm={() =>
        void props.onDone(text.trim(), day).then((e) => setError(e))
      }
    >
      {says.label && (
        <textarea
          className="inp"
          autoFocus
          aria-label={says.label}
          placeholder={says.label}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
      )}
      {act === 'later' && (
        <label className="bd-day">
          哪天再问我
          <input
            type="date"
            className="inp"
            value={day}
            onChange={(e) => setDay(e.target.value)}
          />
        </label>
      )}
    </ConfirmDialog>
  );
}

function ThingForm(props: {
  title: string;
  thing?: Thing;
  devices: string[];
  deviceName: (device: string) => string;
  projects: Record<string, ListedProject[] | undefined>;
  onCancel: () => void;
  onSave: (device: string, req: TodoChange) => Promise<string>;
}) {
  const { thing: t, devices } = props;
  const [device, setDevice] = useState(t?.device ?? devices[0] ?? '');
  const [project, setProject] = useState(t?.project ?? '');
  const [title, setTitle] = useState(t?.title ?? '');
  const [text, setText] = useState(t?.text ?? '');
  const [major, setMajor] = useState(!!t?.major);
  const [later, setLater] = useState(false);
  const [error, setError] = useState('');
  const labels = projectLabels(props.projects[device] ?? []);
  return (
    <ConfirmDialog
      title={props.title}
      body=""
      confirmLabel={t ? '保存' : '加上'}
      disabled={!title.trim()}
      error={error}
      onCancel={props.onCancel}
      onConfirm={() =>
        void props
          .onSave(device, {
            title: title.trim(),
            text: text.trim(),
            project,
            ...(major !== !!t?.major
              ? { major: major ? '你标成了重大的' : '' }
              : {}),
            ...(later ? { state: 'later' as const } : {}),
          })
          .then(setError)
      }
    >
      <div className="bd-form">
        <input
          className="inp"
          autoFocus
          aria-label="什么事"
          placeholder="什么事，一句话"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />
        <textarea
          className="inp"
          aria-label="说明"
          placeholder="说得细一点（可以不写）"
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <div className="bd-pick">
          {devices.length > 1 && (
            <select
              className="pv-sel"
              aria-label="在哪台设备上"
              value={device}
              onChange={(e) => {
                setDevice(e.target.value);
                setProject('');
              }}
            >
              {devices.map((d) => (
                <option key={d} value={d}>
                  {props.deviceName(d)}
                </option>
              ))}
            </select>
          )}
          <select
            className="pv-sel"
            aria-label="哪个项目"
            value={project}
            onChange={(e) => setProject(e.target.value)}
          >
            <option value="">不属于哪个项目</option>
            {[...labels].map(([path, name]) => (
              <option key={path} value={path}>
                {name}
              </option>
            ))}
          </select>
        </div>
        <label>
          <input
            type="checkbox"
            checked={major}
            onChange={(e) => setMajor(e.target.checked)}
          />
          开始前要我同意
        </label>
        {!t && (
          <label>
            <input
              type="checkbox"
              checked={later}
              onChange={(e) => setLater(e.target.checked)}
            />
            先记着，暂时不做
          </label>
        )}
      </div>
    </ConfirmDialog>
  );
}

const PAGE = 50;

// History is all that is done, by day, and can be searched.
function History(props: {
  devices: string[];
  notes: (boards: Boards, failed?: Record<string, string>) => string[];
  keep: (t: Thing) => boolean;
  now: Date;
  onBack: () => void;
  onPick: (t: Thing) => void;
  onError: (e: string) => void;
}) {
  const { devices, onError } = props;
  const [words, setWords] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const [list, setList] = useState<Thing[]>([]);
  const [more, setMore] = useState(false);
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [which, setWhich] = useState<EndFilter>('all');
  const shown = list.filter((t) => props.keep(t) && endsAs(t, which));
  const names = devices.join();
  // Nothing is kept of what was over on a device that is off.
  const notes = props.notes({}, failed);
  useEffect(() => {
    let live = true;
    const timer = setTimeout(async () => {
      const got = await Promise.all(
        names.split(',').map((d) => window.rift.todos(d, words.trim(), limit)),
      );
      if (!live) return;
      const boards = Object.fromEntries(
        names
          .split(',')
          .map((d, i) => [d, got[i].ok ? got[i].data : undefined]),
      );
      onError(got.every((r) => !r.ok) ? '没能读到已结束的事' : '');
      setFailed(
        Object.fromEntries(
          names.split(',').flatMap((d, i) => {
            const r = got[i];
            return r.ok ? [] : [[d, r.error]];
          }),
        ),
      );
      setMore(got.some((r) => r.ok && !!r.data.more_done));
      setList(columnsOf(things(boards)).done);
    }, 200);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [names, words, limit, onError]);
  let day = '';
  return (
    <div className="bd-history">
      <button className="crumb" onClick={props.onBack}>
        <Icon name="back" size={15} />
        任务板
      </button>
      <h1>{columns.done}</h1>
      <input
        className="inp"
        aria-label="搜索已结束的事"
        placeholder="搜索已结束的事"
        value={words}
        onChange={(e) => setWords(e.target.value)}
      />
      <div className="bd-ends" role="radiogroup" aria-label="看哪些">
        {ends.map(([v, label]) => (
          <button
            key={v}
            role="radio"
            aria-checked={which === v}
            onClick={() => setWhich(v)}
          >
            {label}
          </button>
        ))}
      </div>
      {shown.map((t) => {
        const { how, tag, text } = endOf(t);
        const d = doneDay(t.done_at ?? '', props.now);
        const head = d !== day && <h2>{d}</h2>;
        day = d;
        return (
          <div key={t.key}>
            {head}
            <button
              className={`bd-row${how === 'done' ? '' : ' undone'}`}
              onClick={() => props.onPick(t)}
            >
              <Mark t={t} />
              <span>
                <b>{t.title}</b>
                <small>{text || originOf(t)}</small>
              </span>
              {tag && <em>{tag}</em>}
            </button>
          </div>
        );
      })}
      {shown.length === 0 && (
        <p className="bd-none">
          {notes.length ? '看得到的设备上没有找到' : '没有找到'}
        </p>
      )}
      {notes.map((n) => (
        <p key={n} className="bd-none" role="note">
          {n}
        </p>
      ))}
      {more && (
        <button className="rest" onClick={() => setLimit(limit + PAGE)}>
          更早的
        </button>
      )}
    </div>
  );
}
