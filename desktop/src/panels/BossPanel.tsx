import { useContext, useEffect, useState } from 'react';
import { type EndAct, notEnded, type Thing } from '../../../shared/board';
import { reachable } from '../../../shared/boardaway';
import type { Boss } from '../../../shared/bosses';
import {
  type Look,
  panelCall,
  type PanelRow,
  panelRow,
  panelTalks,
  panelTasks,
  type TalkRow,
} from '../../../shared/bosspanel';
import type { BossRow, BossWork } from '../../../shared/bosswork';
import { isCut } from '../../../shared/cutoff';
import { type Ended, endedSince } from '../../../shared/ended';
import { notTakenBack } from '../../../shared/settled';
import type { DeviceTask } from '../../../shared/state';
import type { Event, Todo } from '../../../shared/types';
import { busyInWorks } from '../../../shared/workview';
import { OtherTasks } from '../Bosses';
import { Works } from '../Works';
import { Waited, WaitIcon } from '../Waits';
import { Icon } from '../Icon';
import { type Line, LineMore, lineSays, StopCards, useLine } from '../Line';
import { Menu } from '../Menu';
import { UnreadCount } from '../SessionList';
import { type TaskAction, taskMenu } from '../taskmenu';
import { LongRead } from '../Took';
import { useSplit } from './BossSplit';
import './bosspanel.css';

// What the page beside the conversation of a boss shows and can do.
export type BossSide = {
  boss: Boss;
  work: BossWork;
  // All that a message here can be about: what is done in works as well, or in the one whose conversation this is only.
  all: { boss: Boss; work: BossWork };
  me: string;
  now: Date;
  unseen: (t: DeviceTask) => boolean;
  // How many answers in a talk the user has not read.
  unread: (t: DeviceTask) => number;
  // What a task waits for, once that is known.
  asks: (t: DeviceTask) => Event | undefined;
  onAct: (t: DeviceTask, a: TaskAction) => void;
  // Each resolves with why it was not done, or null.
  settle: (t: Thing, act: EndAct) => Promise<string | null>;
  goOn: (t: DeviceTask) => Promise<string | null>;
  // What the user ended unchecked since the app began.
  ended: Ended;
  // The devices that are away, by name: what is on them may not be here.
  away: string[];
};

// Quoting is what the button that has a message be about a task needs (decision 0263).
export type WorkQuoting = {
  has: (t: DeviceTask) => boolean;
  toggle: (r: BossRow) => void;
  // Why none can be quoted now, or ''.
  why: string;
};

// bossCall is what the button that opens the page says while it is closed.
export const bossCall = (
  side: BossSide,
  on: string,
  online: (device: string) => boolean,
) =>
  panelCall(
    side.work,
    panelTalks(side.boss, { online, unseen: side.unseen, now: side.now, on }),
  );

// BossPanel is the page beside the conversation of a boss: the work it gave away, and the talks beside it (decision
// 0228).
export function BossPanel(props: {
  side: BossSide;
  // The key of the conversation on screen.
  on: string;
  // Why no other talk can begin now, or ''.
  blocked: string;
  onTalkAside: () => void;
  // A device answered a change of what is on its board.
  onTodo: (device: string, t: Todo) => void;
  quoting: WorkQuoting;
  // Called when the user goes to another conversation from here.
  onLeave: () => void;
}) {
  const { side, on, quoting } = props;
  const { boss, work } = side;
  const { deviceName, doing, find, online, open, openThing } =
    useContext(OtherTasks);
  const [allFinished, setAllFinished] = useState(false);
  const [allDone, setAllDone] = useState(false);
  const [allTalks, setAllTalks] = useState(false);
  const [menu, setMenu] = useState<{
    task: DeviceTask;
    x: number;
    y: number;
  } | null>(null);
  const split = useSplit(boss.talks.length);
  // What had ended before is with what is over.
  const [before] = useState(side.ended);
  const tasks = panelTasks(
    work,
    endedSince(side.ended, before),
    online,
    busyInWorks(work, useContext(Works).works),
  );
  const talks = panelTalks(boss, {
    online,
    unseen: side.unseen,
    now: side.now,
    on,
    fits: split.fits,
  });
  const go = (t: DeviceTask, at?: 'asked') => {
    props.onLeave();
    open(t.key, at);
  };
  const line: Line = {
    lined: tasks.lined,
    hands: work.hands ? [work.hands] : [],
    online,
    deviceName,
    onTodo: props.onTodo,
    now: side.now,
  };
  const row = (r: BossRow) => {
    const p = panelRow(r, {
      boss,
      online,
      deviceName,
      doing: (id) => doing?.(id) ?? '',
      asks: side.asks,
      now: side.now,
    });
    const act = async () => {
      const does = p.act?.does;
      if (r.thing && does === 'settle') return side.settle(r.thing, 'done');
      if (r.about && does === 'takeBack') {
        const why = await side.settle(r.about, 'next');
        return why && notTakenBack(why);
      }
      if (!r.about || (does !== 'end' && does !== 'undo'))
        return side.goOn(r.task);
      const to = does === 'end' ? 'done' : 'next';
      const why = await side.settle(r.about, to);
      return why && notEnded(to, why);
    };
    return (
      <WorkRow
        key={r.task.key}
        moved={`${r.task.updated_at} ${r.about?.version ?? ''}`}
        row={p}
        onOpen={() => go(r.task, 'asked')}
        act={act}
        quoted={quoting.has(r.task)}
        noQuote={quoting.why}
        onQuote={() => quoting.toggle(r)}
      />
    );
  };
  const talk = (r: TalkRow) => (
    <button
      key={r.task.key}
      className={`rp-talk look-${r.look}${r.task.key === on ? ' on' : ''}`}
      aria-current={r.task.key === on || undefined}
      onClick={() => go(r.task)}
      onContextMenu={(e) => {
        e.preventDefault();
        setMenu({ task: r.task, x: e.clientX, y: e.clientY });
      }}
    >
      <TalkIcon look={r.look} />
      <b title={r.task.title}>{r.task.title}</b>
      <span className="time">
        {r.task.key !== on && side.unread(r.task) > 0 ? (
          <UnreadCount n={side.unread(r.task)} />
        ) : (
          r.look === 'new' && (
            <i className="unseen" role="img" aria-label="有新回复" />
          )
        )}
        {r.time}
      </span>
    </button>
  );
  // What nobody has to do anything about takes one line.
  const folded = (
    look: Look | null,
    label: string,
    rows: BossRow[],
    open: boolean,
    setOpen: (open: boolean) => void,
  ) =>
    rows.length > 0 && (
      <>
        <button
          className="rp-done"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
        >
          {look ? <LookIcon look={look} /> : <span className="ic" />}
          <span className="grow">
            <i>{label}</i>
            {!open && rows.map((r) => r.name).join('、')}
          </span>
          <Chevron open={open} />
        </button>
        {open && rows.map(row)}
      </>
    );
  return (
    <div className={`rp${split.how}`} ref={split.page}>
      <section
        className="rp-sec tasks"
        aria-label="任务"
        style={{ height: split.tasks }}
      >
        <header>
          <h3>任务</h3>
          <small>{tasks.noteWaits}</small>
        </header>
        <div className="rp-list">
          {/* As high as all of it, whatever of it is in sight. */}
          <div ref={split.list}>
            <StopCards
              hands={line.hands}
              lined={tasks.lined}
              now={side.now}
              onOpenTask={(t, device) => {
                const there = find(t.device_id || device, t.task_id);
                if (there) go(there);
              }}
            />
            {tasks.open.length +
              tasks.long.length +
              tasks.lined.length +
              tasks.finished.length +
              tasks.done.length ===
              0 && (
              <p className="rp-none">
                没有派出去的事。
                <br />
                告诉{boss.name}要做什么，派出去的会列在这里。
              </p>
            )}
            {tasks.open.map(row)}
            <LongRead list={tasks.long.flatMap((r) => r.thing ?? [])}>
              {tasks.long.map(row)}
            </LongRead>
            {tasks.lined.map((t) => (
              <LinedRow
                key={t.key}
                t={t}
                line={line}
                onOpen={
                  openThing &&
                  (() => {
                    props.onLeave();
                    openThing(t);
                  })
                }
              />
            ))}
            {tasks.finished.map(row)}
            {folded(
              null,
              `还有 ${tasks.more.length} 件已完成`,
              tasks.more,
              allFinished,
              setAllFinished,
            )}
            {folded(
              'done',
              `刚结束 ${tasks.done.length} 件`,
              tasks.done,
              allDone,
              setAllDone,
            )}
          </div>
        </div>
      </section>
      {split.handle}
      <section className="rp-sec talks" aria-label="单独聊">
        <header>
          <h3>单独聊</h3>
          <small>{talks.note}</small>
          <button
            className="rp-plus"
            disabled={!!props.blocked}
            title={
              props.blocked || '另开一段对话，只聊一件事，别的进展不会进来'
            }
            onClick={() => {
              props.onLeave();
              props.onTalkAside();
            }}
          >
            <Icon name="plus" size={13} />
            另开一段
          </button>
        </header>
        <div className="rp-talks">
          {boss.talks.length === 0 && (
            <p className="rp-none">
              想避开别的进展，细聊一件事，就在这里另开一段。
            </p>
          )}
          {talks.first.map(talk)}
          {talks.rest.length > 0 && (
            <button
              className="rp-old"
              aria-expanded={allTalks}
              onClick={() => setAllTalks(!allTalks)}
            >
              <span className="grow">
                {allTalks ? '收起更早的' : `更早的 ${talks.rest.length} 段`}
              </span>
              <Chevron open={allTalks} />
            </button>
          )}
          {allTalks && talks.rest.map(talk)}
        </div>
      </section>
      {menu && (
        <Menu
          x={menu.x}
          y={menu.y}
          label={menu.task.title}
          items={taskMenu(menu.task, {
            me: side.me,
            online: online(menu.task.device),
            unread: side.unread(menu.task),
            onAct: (a) => side.onAct(menu.task, a),
          })}
          onClose={() => setMenu(null)}
        />
      )}
    </div>
  );
}

// LinedRow is something that waits for room: no task does it yet, so there is none to quote.
function LinedRow(props: { t: Thing; line: Line; onOpen?: () => void }) {
  const { t, line } = props;
  const { act, busy, dialog, says, ...last } = useLine(t, line.onTodo);
  const { text, bad } = lineSays(t, line);
  const online = reachable(t, line.online);
  const error = online && last.error;
  return (
    <div className="rp-row look-lined">
      <button
        className="rp-open"
        title={t.title}
        disabled={!props.onOpen}
        onClick={props.onOpen}
      >
        <span className={`ic${bad ? ' err' : ''}`}>
          {bad ? <Icon name="alert" /> : <i className="bd-dash" />}
        </span>
        <span className="grow">
          <b>{t.title}</b>
          <small
            className={error || (bad && !says) ? 'bad' : undefined}
            role={error ? 'alert' : undefined}
          >
            {error || says || (bad || !online ? text : `在排队，${text}`)}
          </small>
        </span>
      </button>
      {online && <LineMore t={t} line={line} busy={busy} onAct={act} />}
      {dialog}
    </div>
  );
}

function WorkRow(props: {
  row: PanelRow;
  // Different once the task or what the board has about it has changed.
  moved: string;
  onOpen: () => void;
  act: () => Promise<string | null>;
  quoted: boolean;
  noQuote: string;
  onQuote: () => void;
}) {
  const { task: t, name, look, text, bad, act, wait, before } = props.row;
  // It stays off once it was done, until what comes of it is here.
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { going, failed } = t.cut_off ?? {};
  // How it goes on with what was cut off changes no time of the task.
  useEffect(() => setError(''), [going, failed]);
  // What was asked of it is over once it has changed.
  useEffect(() => {
    setError('');
    setBusy(false);
  }, [props.moved]);
  const run = async () => {
    setBusy(true);
    setError('');
    const why = await props.act();
    // It may fail to go on in the very same way, with nothing to tell; asked twice, it still goes on once.
    if (why === null && !isCut(t)) return;
    setError(why ?? '');
    setBusy(false);
  };
  const line = error || text;
  return (
    <div className={`rp-row look-${look}`}>
      <button className="rp-open" title={name} onClick={props.onOpen}>
        <LookIcon look={look} />
        <span className="grow">
          <b>{name}</b>
          <small
            className={bad || error ? 'bad' : undefined}
            role={error ? 'alert' : undefined}
            title={
              error ||
              (look === 'bad' && t.last_error) ||
              props.row.doing ||
              line
            }
          >
            {wait && !error ? (
              <>
                {before}
                <Waited wait={wait} />
              </>
            ) : (
              line
            )}
          </small>
        </span>
      </button>
      {act?.does !== 'takeBack' && (
        <button
          className="rp-q"
          aria-label={`引用：${name}`}
          aria-pressed={props.quoted}
          title={
            props.noQuote ||
            (props.quoted ? '取消引用' : '引用，在这段对话里说这件事')
          }
          disabled={!!props.noQuote}
          onClick={props.onQuote}
        >
          <Icon name="quote" />
        </button>
      )}
      <span className="rp-end">
        {act ? (
          <button
            className={`btn sm ${act.does === 'undo' ? 'back' : 'secondary'}`}
            aria-label={`${act.label}：${name}`}
            disabled={busy}
            onClick={(e) => {
              if (act.does === 'open') props.onOpen();
              // The second click of two in a row was meant for what stood here before.
              else if (e.detail < 2) void run();
            }}
          >
            {act.label}
          </button>
        ) : (
          <button
            className="rp-go"
            tabIndex={-1}
            aria-hidden
            onClick={props.onOpen}
          >
            <Icon name="chevron" />
          </button>
        )}
      </span>
    </div>
  );
}

export function LookIcon({ look }: { look: Look }) {
  switch (look) {
    case 'asks':
      return (
        <span className="ic">
          <i className="aw" />
        </span>
      );
    case 'goes':
      return (
        <span className="ic">
          <span className="spin" />
        </span>
      );
    case 'waits':
      return (
        <span className="ic muted">
          <WaitIcon />
        </span>
      );
    case 'away':
      return (
        <span className="ic muted">
          <i className="nd hollow" />
        </span>
      );
    case 'still':
      return (
        <span className="ic muted">
          <Icon name="square" size={12} />
        </span>
      );
    case 'finished':
      return (
        <span className="ic settled">
          <Icon name="check-ring" />
        </span>
      );
    case 'ended':
      return (
        <span className="ic settled">
          <Icon name="check" />
        </span>
      );
    case 'done':
      return (
        <span className="ic done">
          <Icon name="check" />
        </span>
      );
    default:
      return (
        <span className={`ic ${look === 'bad' ? 'err' : 'muted'}`}>
          <Icon name="alert" />
        </span>
      );
  }
}

function TalkIcon({ look }: { look: TalkRow['look'] }) {
  return look === 'asks' || look === 'goes' ? (
    <LookIcon look={look} />
  ) : (
    <span className="ic muted">
      <Icon name="message" size={13} />
    </span>
  );
}

const Chevron = ({ open }: { open: boolean }) => (
  <span className={`chev${open ? ' open' : ''}`}>
    <Icon name="chevron" size={12} />
  </span>
);
