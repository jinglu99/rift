import './boss.css';
import {
  type ContextType,
  createContext,
  type ReactNode,
  useContext,
  useState,
} from 'react';
import { atItOf, type Boss, bossNote, bossy } from '../../shared/bosses';
import { lineNote } from '../../shared/line';
import { sentLine, sentRows } from '../../shared/bosspanel';
import { type Report, reportsOf, taskIn } from '../../shared/bossreply';
import {
  type BossRow,
  type BossWork,
  calledOn,
  moreText,
  olderText,
} from '../../shared/bosswork';
import { bossFolds, type Fold, isFolded } from '../../shared/foldall';
import { yourAsk } from '../../shared/sidepages';
import type { Place, Thing } from '../../shared/board';
import { fromBody, fromText, isAssignment, itsTurn } from '../../shared/hub';
import type { DeviceTask, LinedUp } from '../../shared/state';
import type { TakenNow } from '../../shared/settled';
import type {
  MessageFrom,
  SettledNote,
  TodoChange,
  TodoWords,
} from '../../shared/types';
import { ConfirmDialog } from './ConfirmDialog';
import { Face } from './Face';
import { Icon } from './Icon';
import { Markdown } from './Markdown';
import { ShowPorts } from './ports';
import { Places } from './Workplace';
import {
  DeviceTag,
  type RowContext,
  SessionRow,
  Unchecked,
  UnreadCount,
  UnseenDot,
} from './SessionList';

// A boss with what shows below it.
export type SideBoss = Boss & { finished?: number; shown: BossWork };

// withWork counts for a boss what its list has.
export const withWork = (b: Boss, w: BossWork) => ({
  ...b,
  waiting: w.waiting,
  running: w.running,
  finished: w.finished,
  stopped: w.stopped,
  lined: w.lined,
  shown: w,
});

// Bosses is the sidebar's way to each boss, with what goes on under it one level deep (decision 0204); the work is in
// its project as well.
export function Bosses(props: {
  bosses: SideBoss[];
  c: RowContext;
  folded: ReadonlySet<string>;
  onFold: (fold: Fold) => void;
  // Those of which the user wants to see all, by the first key of their fold.
  expanded: ReadonlySet<string>;
  onExpand: (key: string) => void;
  // Leads to what is over on the board.
  onOlder: () => void;
  // What the project of a task is called, and whether to name its device.
  project: (t: DeviceTask) => string;
  names: (device: string) => boolean;
}) {
  const { bosses, c, folded } = props;
  if (bosses.length === 0) return null;
  return (
    <section aria-label="总管" className="boss-list">
      {bosses.map((b) => {
        const fold = bossFolds(b);
        const open = !isFolded(folded, fold);
        const { first, rest, older, less } = b.shown;
        // A talk is not among its work, so one with something to read comes before that.
        const talks = b.talks.filter(
          (t) =>
            c.unread(t) > 0 && ![...first, ...rest].some((r) => r.task === t),
        );
        const some = first.length + talks.length > 0;
        const all = props.expanded.has(fold[0]);
        // The one on screen shows wherever it is.
        const mine = (rows: BossRow[]) =>
          rows.filter((r) => r.task.key === c.selected);
        const left = rest.length - mine(rest).length;
        const hidden = b.talks.filter(
          (t) => !open || (!all && rest.some((r) => r.task === t)),
        );
        const unread = [b.task, ...hidden].reduce((n, t) => n + c.unread(t), 0);
        const news = (rows: BossRow[]) => rows.some((r) => c.unseen(r.task));
        const offline = !c.deviceOnline(b.device);
        const twin = bosses.some((o) => o !== b && o.name === b.name);
        return (
          <div key={b.key} className="boss">
            <div
              className={`boss-row${!open && mine([...first, ...rest]).length ? ' here' : ''}`}
            >
              <button
                className={`item with-face${b.key === c.selected ? ' on' : ''}${offline ? ' off' : ''}`}
                title={offline ? '设备离线' : undefined}
                onClick={() => c.onSelect(b.key)}
                onContextMenu={(e) => {
                  e.preventDefault();
                  c.onMenu(b.task, e.clientX, e.clientY);
                }}
              >
                <span className="face-at">
                  <BossDot boss={b} offline={offline} />
                  <UnreadCount n={unread} />
                </span>
                <div style={{ minWidth: 0 }}>
                  <div className="t">
                    {b.name}
                    {b.title && <small>{b.title}</small>}
                  </div>
                  <span className="s">
                    {twin && (
                      <>
                        <DeviceTag
                          name={c.deviceName(b.device)}
                          online={!offline}
                        />
                        <span className="sep"> · </span>
                      </>
                    )}
                    {offline ? '离线' : bossNote(b)}
                  </span>
                </div>
              </button>
              {some && !open && news([...first, ...rest]) && (
                <span className="boss-new">
                  <UnseenDot />
                </span>
              )}
              {some && (
                <button
                  className={`boss-fold${open ? ' open' : ''}`}
                  aria-expanded={open}
                  aria-label={`${open ? '收起' : '展开'}${b.name}派出去的`}
                  onClick={() => props.onFold(fold)}
                >
                  <Icon name="chevron" size={12} />
                </button>
              )}
            </div>
            {open && some && (
              <div className="boss-under">
                {[
                  ...talks.map(
                    (task): BossRow => ({
                      task,
                      name: task.title,
                      yours: false,
                    }),
                  ),
                  ...first,
                  ...(all ? rest : mine(rest)),
                ].map(({ task: t, ...r }) => (
                  <SessionRow
                    key={t.key}
                    row={{
                      task: t,
                      ...(bossy(t) ? {} : { project: props.project(t) }),
                      ...(!bossy(t) && props.names(t.device)
                        ? { device: t.device }
                        : {}),
                      brief: true,
                      offline: !c.deviceOnline(t.device),
                      time: t.active_at || t.updated_at,
                    }}
                    yours={r.yours}
                    note={
                      bossy(t)
                        ? `和${b.name}单独聊的`
                        : r.yours
                          ? yourAsk({ task: t, ...r })
                          : undefined
                    }
                    c={c}
                  />
                ))}
                {all && older > 0 && (
                  <button className="rest" onClick={props.onOlder}>
                    {olderText}
                  </button>
                )}
                {(all ? rest.length > 0 : left > 0) && (
                  <button
                    className="rest"
                    aria-expanded={all}
                    onClick={() => props.onExpand(fold[0])}
                  >
                    {!all &&
                      (rest.some((r) => r.yours) ? (
                        <i className="aw" role="img" aria-label="有等你的" />
                      ) : (
                        news(rest) && <UnseenDot />
                      ))}
                    {all ? less : moreText(left, '件')}
                  </button>
                )}
              </div>
            )}
          </div>
        );
      })}
    </section>
  );
}

// BossDot is its face in the sidebar, with what is up with it at the corner.
function BossDot({ boss, offline }: { boss: Boss; offline: boolean }) {
  const badge = offline ? undefined : boss.waiting ? (
    <i className="aw" />
  ) : boss.task.status === 'running' ? (
    <i className="spin" />
  ) : undefined;
  return (
    <Face
      name={boss.name}
      avatar={boss.avatar}
      size={28}
      gone={offline}
      badge={badge}
    />
  );
}

// OtherTasks lets a conversation name the tasks it speaks of and lead to them.
export const OtherTasks = createContext<{
  find: (device: string, id: string) => DeviceTask | undefined;
  // What to say of one that is not there.
  missing?: (id: string) => string;
  deviceName: (device: string) => string;
  // What the agent of a task says it is at.
  doing?: (id: string) => string;
  // Where the board has what a task does.
  placeOf?: (id: string) => Place | undefined;
  // What the board calls what a task does.
  nameOf?: (id: string) => string | undefined;
  // What is on the board by an id of its own, how it stands in the line, and the way there.
  thing?: (device: string, id: string) => Thing | undefined;
  waits?: (t: Thing) => string;
  openThing?: (t: Thing) => void;
  // The way to what came of the last cleaning.
  openCleaned?: () => void;
  // How something stands now that was taken off the board in a conversation on device, and the way back for it; that
  // resolves with why it could not be, or null.
  taken?: (n: SettledNote, device: string) => TakenNow;
  takeBack?: (t: Thing) => Promise<string | null>;
  change?: (t: Thing, req: TodoChange) => Promise<string | null>;
  // toWords leads to where the user said that, for a thing that device keeps, or says why it cannot.
  toWords?: (w: TodoWords, device: string) => string;
  online: (device: string) => boolean;
  // asked leads to what the task waits for, when it does.
  open: (key: string, at?: 'asked') => void;
}>({
  find: () => undefined,
  deviceName: () => '',
  online: () => false,
  open: () => {},
});

// TaskFacts gives a window what its lists and conversations say about tasks other than their own, and the way to the
// list of ports.
export const TaskFacts = (props: {
  others: ContextType<typeof OtherTasks>;
  unchecked: ReadonlySet<string>;
  showPorts: () => void;
  places: ContextType<typeof Places>;
  children: ReactNode;
}) => (
  <OtherTasks.Provider value={props.others}>
    <Unchecked.Provider value={props.unchecked}>
      <ShowPorts.Provider value={props.showPorts}>
        <Places.Provider value={props.places}>{props.children}</Places.Provider>
      </ShowPorts.Provider>
    </Unchecked.Provider>
  </OtherTasks.Provider>
);

// Handed is the line about what a turn gave away, and how each stands on a click; what there is to do about them is on
// the page beside the conversation (decision 0228).
export function Handed(props: {
  ids: string[];
  lined?: Record<string, LinedUp>;
  device: string;
}) {
  const { find, missing, online, open, openThing, ...board } =
    useContext(OtherTasks);
  const [all, setAll] = useState(false);
  const given = sentRows({
    ids: props.ids,
    lined: props.lined,
    task: (id) => find(props.device, id),
    about: (t) => ({
      name: board.nameOf?.(t.id) || calledOn(t),
      place: board.placeOf?.(t.id),
    }),
    thing: (id) => board.thing?.(props.device, id),
    waits: board.waits ?? lineNote,
    online,
  });
  const count = (how: 'lined' | 'idle') =>
    given.filter((g) => g.how === how).length;
  return (
    <section className="fromcard" aria-label="派出去的">
      <button
        className="fromcard-h"
        aria-expanded={all}
        onClick={() => setAll(!all)}
      >
        <span className="ic muted">
          <Icon name="message" />
        </span>
        <span className="grow">
          {sentLine(
            given.map((g) => g.name ?? ''),
            count('lined'),
            count('idle'),
          )}
        </span>
        <span className={`chev${all ? ' open' : ''}`}>
          <Icon name="chevron" size={12} />
        </span>
      </button>
      {all && (
        <div className="fromcard-b sent">
          {given.map(({ id, task: t, thing, name, state }) => (
            <button
              key={id}
              disabled={!t && !(thing && openThing)}
              onClick={() => (t ? open(t.key) : thing && openThing?.(thing))}
            >
              <span className="grow">{name ?? missing?.(id)}</span>
              {name !== undefined && <small>{state}</small>}
            </button>
          ))}
        </div>
      )}
    </section>
  );
}

function Origin(props: {
  from: MessageFrom;
  device: string;
  onQuote?: () => void;
  children: ReactNode;
}) {
  const { find, open } = useContext(OtherTasks);
  const there = find(props.device, props.from.task_id);
  return (
    <div className="origin">
      {props.children}
      {there && (
        <>
          <span aria-hidden> · </span>
          <button onClick={() => open(there.key)}>看原对话</button>
        </>
      )}
      {props.onQuote && (
        <>
          <span aria-hidden> · </span>
          <button onClick={props.onQuote}>引用</button>
        </>
      )}
    </div>
  );
}

// Answer is another task's own answer to the user.
export function Answer(props: {
  k: string;
  from: MessageFrom;
  text: string;
  isError: boolean;
  device: string;
  onQuote?: () => void;
}) {
  return (
    <div className="answer" data-key={props.k}>
      <Origin
        from={props.from}
        device={props.device}
        onQuote={props.isError ? undefined : props.onQuote}
      >
        {props.isError
          ? `「${props.from.title}」的 Agent 没能回答`
          : `「${props.from.title}」的 Agent 直接回答`}
      </Origin>
      <div className="say md">
        <Markdown text={props.text} />
      </div>
    </div>
  );
}

// FromOthers is a message the user did not write: one line, and the whole of it on a click.
export function FromOthers(props: Told & { k: string }) {
  const [open, setOpen] = useState(false);
  const bad = props.from.some(
    (f) =>
      f.kind === 'failed' ||
      f.kind === 'stopped' ||
      f.kind === 'gone' ||
      f.kind === 'unhelped',
  );
  return (
    <section className="fromcard" data-key={props.k}>
      <button
        className="fromcard-h"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <span className={`ic${bad ? ' muted' : ' done'}`}>
          <Icon
            name={
              bad
                ? 'alert'
                : isAssignment(props.text)
                  ? 'message'
                  : props.from.some((f) => f.waits)
                    ? 'play'
                    : 'check'
            }
          />
        </span>
        <span className="grow">{fromText(props.from, props.text)}</span>
        <span className={`chev${open ? ' open' : ''}`}>
          <Icon name="chevron" size={12} />
        </span>
      </button>
      {open && <FromBody {...props} />}
    </section>
  );
}

type Told = {
  from: MessageFrom[];
  text: string;
  device: string;
  onQuote?: () => void;
};

// FromBody is the whole of such a message; of several tasks each has a line, with what it said on a click.
export function FromBody(props: Told) {
  const { find, open: go } = useContext(OtherTasks);
  const { from, text, device, onQuote } = props;
  const reports = reportsOf(from, text);
  const quote = onQuote && <button onClick={onQuote}>引用</button>;
  if (reports && reports.length > 1)
    return (
      <div className="fromcard-b reports">
        {reports.map((r) => (
          <ReportRow key={r.from.task_id} report={r} device={device} />
        ))}
        {quote && <div className="fromcard-go">{quote}</div>}
      </div>
    );
  return (
    <div className="fromcard-b">
      <div className="md">
        <Markdown text={reports ? reports[0].text : fromBody(text)} />
      </div>
      <div className="fromcard-go">
        {quote}
        {from.map((f) => {
          const there = find(device, f.task_id);
          return (
            there && (
              <button key={f.task_id} onClick={() => go(there.key)}>
                打开「{f.title}」
              </button>
            )
          );
        })}
      </div>
    </div>
  );
}

function ReportRow({ report: r, device }: { report: Report; device: string }) {
  const { find } = useContext(OtherTasks);
  const [open, setOpen] = useState(false);
  return (
    <div className="report">
      <div className="report-n">
        <button
          aria-expanded={open}
          title={open ? '收起' : '看它说了什么'}
          onClick={() => setOpen(!open)}
        >
          <span>{r.from.title}</span>
          {r.note && <small>{r.note}</small>}
        </button>
        <TaskButton ids={[r.from.task_id]} find={(id) => find(device, id)} />
      </div>
      {open && (
        <div className="md">
          <Markdown text={r.text} />
        </div>
      )}
    </div>
  );
}

// TaskButton leads to the task something is about, when that is one and it is there.
export function TaskButton(props: {
  ids: string[];
  label?: string;
  find: (id: string) => DeviceTask | undefined;
}) {
  const { open } = useContext(OtherTasks);
  const there = taskIn(props.ids, props.find);
  if (!there || bossy(there)) return null;
  return (
    <button
      className="go-task"
      aria-label={`打开任务「${there.title}」`}
      title={`打开任务「${there.title}」`}
      onClick={() => open(there.key)}
    >
      {props.label ?? '任务'}
      <Icon name="chevron" size={12} />
    </button>
  );
}

// StopAll stops a boss with all it gave away.
function StopAll({ boss }: { boss: Boss }) {
  const [asking, setAsking] = useState(false);
  const [error, setError] = useState('');
  const all = atItOf(boss);
  const stop = async () => {
    const said: string[] = [];
    for (const t of all) {
      const r = await window.rift.interrupt(t.device, t.id);
      if (!r.ok) said.push(`「${t.title}」没有停下：${r.error}`);
    }
    if (said.length) setError(said.join('\n'));
    else setAsking(false);
  };
  return (
    <>
      <button
        className="hbtn"
        title="停下它和它派出去的所有事"
        onClick={() => {
          setError('');
          setAsking(true);
        }}
      >
        全部停下
      </button>
      {asking && (
        <ConfirmDialog
          title={`停下${boss.name}和它派出去的？`}
          body={`有 ${all.length} 个任务在做或在等你，都会停下。已经改的文件都留着，之后可以接着做。`}
          confirmLabel="全部停下"
          error={error}
          onConfirm={() => void stop()}
          onCancel={() => setAsking(false)}
        />
      )}
    </>
  );
}

export function bossHint(task: DeviceTask, boss?: Boss): string {
  if (task.role === 'boss_chat')
    return '接着说，定下来的事也能在这里让它去做，结果回到这里';
  return `告诉${boss?.name ?? task.title}要做什么，或者问任何一件事`;
}

// Aside is a line about what came back to a talk beside this conversation, with the way there (decision 0213).
export function Aside(props: {
  k?: string;
  text: string;
  from: MessageFrom;
  device: string;
}) {
  const { find, open } = useContext(OtherTasks);
  const there = find(props.device, props.from.task_id);
  if (itsTurn(props))
    return (
      <section className="fromcard" data-key={props.k}>
        <button
          className="fromcard-h"
          disabled={!there}
          onClick={() => there && open(there.key)}
        >
          <span className="ic muted">
            <Icon name="play" />
          </span>
          <span className="grow">{props.text}</span>
          {there && (
            <span className="chev">
              <Icon name="chevron" size={12} />
            </span>
          )}
        </button>
      </section>
    );
  return (
    <div className="note aside" data-key={props.k}>
      {props.text}
      {there && (
        <>
          <span aria-hidden> · </span>
          <button onClick={() => open(there.key)}>过去看</button>
        </>
      )}
    </div>
  );
}

// BossHead is what the page of a boss, or of a talk with one, has beside its title.
export function BossHead(props: {
  task: DeviceTask;
  boss?: Boss;
  disabled: boolean;
  // Missing while no device of the user can clean up.
  onClean?: () => void;
  // How far the cleaning is that goes on with the window closed.
  cleaning?: { at: number; of: number };
  onSettings: () => void;
}) {
  const { boss, disabled, cleaning } = props;
  const { open } = useContext(OtherTasks);
  if (props.task.role === 'boss_chat')
    return (
      <>
        <span className="chip">
          {props.task.title === `和${boss?.name}聊`
            ? boss?.title || '单独聊'
            : `和${boss?.name ?? '总管'}单独聊`}
        </span>
        <span className="grow" />
        {boss && (
          <button
            className="hbtn"
            title={`打开你和${boss.name}的主对话`}
            onClick={() => open(boss.key)}
          >
            回主对话
          </button>
        )}
      </>
    );
  return (
    <>
      {boss?.title && <span className="chip">{boss.title}</span>}
      <span className="grow" />
      {boss && !disabled && atItOf(boss).some((t) => t !== boss.task) && (
        <StopAll boss={boss} />
      )}
      {props.onClean && cleaning && (
        <button
          className="hbtn cleaning"
          aria-label={`正在清理 ${cleaning.at} / ${cleaning.of}，看看清到哪了`}
          title="看看清到哪了，也能停下"
          onClick={props.onClean}
        >
          <span className="spin" />
          <span>
            <span className="long">正在清理 </span>
            {cleaning.at} / {cleaning.of}
          </span>
        </button>
      )}
      {props.onClean && !cleaning && (
        <button
          className="hbtn"
          title="清理已结束的任务，也能找回清过的"
          onClick={props.onClean}
        >
          清理
        </button>
      )}
      <button
        className="hbtn boss-ways"
        title="它怎么做事"
        onClick={props.onSettings}
      >
        <Icon name="settings" />
        做法
      </button>
    </>
  );
}

// CleanedLine is what the conversation says of a cleaning, with the way to what came of each.
export function CleanedLine({ text }: { text: string }) {
  const { openCleaned } = useContext(OtherTasks);
  return (
    <div className="note cleaned">
      {text}。{openCleaned && <button onClick={openCleaned}>看哪几个</button>}
    </div>
  );
}

// Whom is the choice of whom a new conversation is with; '' is a new agent.
export function Whom(props: {
  bosses: Boss[];
  value: string;
  deviceName: (device: string) => string;
  // Whether a device can be reached; a boss on another one shows, and stays when it was chosen, but cannot be picked.
  online: (device: string) => boolean;
  onPick: (key: string) => void;
}) {
  const { bosses, online } = props;
  return (
    <div className="whom" role="radiogroup" aria-label="和谁聊">
      {bosses.map((b) => (
        <button
          key={b.key}
          role="radio"
          aria-checked={props.value === b.key}
          className={online(b.device) ? undefined : 'away'}
          disabled={!online(b.device) && props.value !== b.key}
          onClick={() => props.onPick(b.key)}
        >
          <Face name={b.name} avatar={b.avatar} />
          <b>
            {b.name}
            <small>
              {online(b.device) ? b.title : '离线'}
              {online(b.device) &&
                bosses.some((o) => o !== b && o.name === b.name) &&
                ` · ${props.deviceName(b.device)}`}
            </small>
          </b>
          <p>
            {online(b.device)
              ? `接着上次说，${b.title ? `它来安排${b.title}的事` : '说定了它就派活'}`
              : `在「${props.deviceName(b.device)}」上`}
          </p>
        </button>
      ))}
      <button
        role="radio"
        aria-checked={props.value === ''}
        onClick={() => props.onPick('')}
      >
        <span className="face new" style={{ width: 32, height: 32 }}>
          <Icon name="plus" size={16} />
        </span>
        <b>
          新的 Agent<small>直接做一件事</small>
        </b>
        <p>自己选项目、设备和用哪个 Agent</p>
      </button>
    </div>
  );
}
