import { askTool, planTool } from './ask';
import {
  awayToEnd,
  columns,
  counted,
  type EndAct,
  endActs,
  endedText,
  type Place,
  placeOf,
  type Thing,
  unchecked,
} from './board';
import { offRow } from './boardaway';
import type { Boss } from './bosses';
import { bossy } from './bosses';
import type { BossRow, BossWork } from './bosswork';
import { share } from './line';
import { awayToTakeBack, readLong, TAKE_BACK, takenWhy } from './settled';
import { cutWhy, isCut, notDone, waitingForNet } from './cutoff';
import { ago } from './devices';
import type { Ended } from './ended';
import { type DeviceTask, type LinedUp, onlyBackground } from './state';
import { roundDone } from './notify';
import type { Event, TaskWait } from './types';
import { waited, waitNow } from './waits';

// The page beside the conversation of a boss (decision 0228): the work it gave away, and the talks beside its own
// conversation.
export const bossPanelName = '任务和单独聊';

// What a row looks like: it asks, failed, was cut off, goes on, only waits for a command, is away, was stopped, is
// finished or is over.
export type Look =
  | 'asks'
  | 'bad'
  | 'cut'
  | 'goes'
  | 'waits'
  | 'away'
  | 'still'
  | 'finished'
  | 'ended'
  | 'done';

export type PanelRow = {
  task: DeviceTask;
  name: string;
  look: Look;
  text: string;
  bad?: boolean;
  // What it waits for, and what of text goes before that: how long it has been changes while the row stays as it is.
  wait?: TaskWait;
  before?: string;
  // What it says it is at, which has no room beside that.
  doing?: string;
  // What the user can do about it from the list; what it asks is answered in its conversation.
  act?: {
    does: 'settle' | 'goOn' | 'open' | 'end' | 'undo' | 'takeBack';
    label: string;
  };
};

export type About = {
  boss: Boss;
  online: (device: string) => boolean;
  deviceName: (device: string) => string;
  // What the agent of a task says it is at.
  doing: (id: string) => string;
  // What a task waits for, once that is known.
  asks?: (t: DeviceTask) => Event | undefined;
  now: Date;
};

const at = (t: DeviceTask) => t.active_at || t.updated_at;

const asking = (ask: Event | undefined): string =>
  ask?.tool === askTool
    ? '有问题想问你'
    : ask?.tool === planTool
      ? '计划写好了，等你确认'
      : '有一步要你批准';

// panelRow says of a piece of work how it stands, for someone who does not read code.
export function panelRow(r: BossRow, p: About): PanelRow {
  const { task } = r;
  const here = task.device === p.boss.device;
  const name = p.deviceName(task.device);
  const talk = p.boss.talks.find((t) => t.id === task.parent_task_id);
  const place = [!here && `在「${name}」上`, talk && `「${talk.title}」里派的`];
  const says = (look: Look, text: string, more: Partial<PanelRow> = {}) => ({
    task,
    name: r.name,
    look,
    text: [...place, text].filter(Boolean).join(' · '),
    ...more,
  });
  const waits = (wait: TaskWait) =>
    says('waits', waited(wait, p.now.getTime()), {
      wait,
      doing: p.doing(task.id),
      before: place
        .filter(Boolean)
        .map((x) => `${x} · `)
        .join(''),
    });
  const { about } = r;
  if (about?.off && ['you', 'now'].includes(placeOf(about)))
    return {
      task,
      name: r.name,
      look: 'away',
      text: offRow(about, p.deviceName),
    };
  const there = p.online(task.device) && !about?.off;
  if (!p.online(task.device) && task.status !== 'idle')
    return {
      task,
      name: r.name,
      look: 'away',
      text: `在「${name}」上，离线了，连上后自动更新`,
    };
  if (r.thing) {
    const { decide, read } = r.thing;
    return says(
      'asks',
      r.ask ?? '',
      decide
        ? { act: { does: 'open', label: '去看看' } }
        : read === 'goes'
          ? {}
          : { act: { does: 'settle', label: '没问题' } },
    );
  }
  if (r.stage === 'finished' || r.ended) {
    const act: EndAct = r.ended ? 'next' : 'done';
    const look = r.ended ? 'ended' : 'finished';
    if (!there)
      return {
        task,
        name: r.name,
        look,
        text: `在「${name}」上，${awayToEnd(act)}`,
      };
    return says(look, r.ended ? endedText.row : unchecked, {
      act: { does: r.ended ? 'undo' : 'end', label: endActs[act].label },
    });
  }
  if (r.about?.settled && (r.stage === 'later' || r.stage === 'over')) {
    const later = r.stage === 'later' && '暂时不做';
    const why = takenWhy(r.about);
    return there
      ? says(
          later ? 'still' : 'done',
          [why, later].filter(Boolean).join('，'),
          {
            act: { does: 'takeBack', label: TAKE_BACK },
          },
        )
      : says(later ? 'still' : 'done', `${why}，${awayToTakeBack}`);
  }
  if (r.stage === 'later') return says('still', '暂时不做');
  if (isCut(task)) {
    const { going, failed } = task.cut_off;
    if (going) return says('goes', waitingForNet);
    if (failed)
      return says('bad', `没能继续：${failed}`, {
        bad: true,
        act: { does: 'goOn', label: '再试一次' },
      });
    return says(
      'cut',
      r.yours
        ? `${cutWhy(task.cut_off)}，等你决定要不要继续`
        : `${notDone}，先放着`,
      { act: { does: 'goOn', label: '继续' } },
    );
  }
  const wait = waitNow(task, p.online);
  switch (task.status) {
    case 'waiting':
      return says('asks', asking(p.asks?.(task)), {
        act: { does: 'open', label: '去看看' },
      });
    case 'error':
      return says('bad', `出错停下了，${ago(at(task), p.now)}`, {
        bad: true,
        act: { does: 'goOn', label: '继续' },
      });
    case 'running':
      return wait ? waits(wait) : says('goes', p.doing(task.id) || '正在做');
    case 'interrupted':
      return says(
        'still',
        `${r.ask ?? '停下了'}，${ago(at(task), p.now)}`,
        r.yours ? { act: { does: 'goOn', label: '继续' } } : {},
      );
    default:
      // The board asks something about it that is answered there.
      if (r.yours && r.ask) return says('asks', r.ask);
      if (wait) return waits(wait);
      return onlyBackground(task)
        ? says('goes', '后台还有命令在运行')
        : says('done', ago(at(task), p.now));
  }
}

// How much of what is finished shows before the rest is behind a line.
const FINISHED = 3;

// panelTasks is the work without the talks, which have a place of their own. What the user ended while they are here, by
// key, stays where it was, so that no row moves under the next click (decision 0273).
export function panelTasks(
  w: BossWork,
  here: Ended = {},
  online: (device: string) => boolean = () => true,
  // How much of what goes on is done in works, which are listed by themselves.
  elsewhere = 0,
): {
  open: BossRow[];
  // What of that the user has read long ago, which shows in one line (readLong).
  long: BossRow[];
  finished: BossRow[];
  // Those of what is finished there is a line for.
  more: BossRow[];
  done: BossRow[];
  // What waits for room, after what goes on; no task does it yet.
  lined: Thing[];
  // What stands beside the head, and the same with how much of what goes on only waits.
  note: string;
  noteWaits: string;
} {
  const all = w.open.filter((r) => !bossy(r.task));
  const isLong = (r: BossRow) =>
    !!r.thing && readLong([r.thing], online).length > 0;
  const open = all.filter((r) => !isLong(r));
  const stays = (r: BossRow) => !!r.ended && !!here[r.about?.key ?? ''];
  const finished = [...w.unchecked, ...w.done.filter(stays)].sort(
    (x, y) => Date.parse(at(y.task)) - Date.parse(at(x.task)),
  );
  const yours = all.filter((r) => r.yours).length;
  const { hands, lined } = w;
  const queued = counted(lined).length;
  const counts = hands && (hands.busy.length || queued) ? hands : undefined;
  const going = counts
    ? `${share(counts)} 在做${elsewhere ? `，其中 ${elsewhere} 件在工作里` : ''}`
    : w.running && `${w.running} 件在做`;
  const busy = counts && new Set(counts.busy.map((x) => x.task_id));
  const waiting = all.filter(
    (r) => waitNow(r.task, online) && (!busy || busy.has(r.task.id)),
  ).length;
  const note = (going: string | number) =>
    [yours && `${yours} 件等你`, going, queued > 0 && `${queued} 件排队`]
      .filter(Boolean)
      .join('，') || (w.finished ? `${w.finished} 件已完成，等检查` : '');
  return {
    open,
    long: all.filter(isLong),
    finished: finished.slice(0, FINISHED),
    more: finished.slice(FINISHED),
    done: w.done.filter((r) => !bossy(r.task) && !stays(r)),
    lined,
    note: note(going),
    noteWaits: note(waiting ? `${going}（${waiting} 件在等）` : going),
  };
}

// How the page is divided between the work and the talks (decision 0269), in the units of the screen.
export type SplitSizes = {
  // What there is for both, and what all of the work would take.
  room: number;
  tasks: number;
  // The least of the work that stays in sight.
  least: number;
  // How many talks there are, how high each is, and the line that leads to older ones.
  talks: number;
  talk: number;
  more: number;
  // What is around the talks: their head, and what is kept free below them.
  frame: number;
};
export type Split = {
  // How high the part with the work is, and how low and high it may be made.
  tasks: number;
  min: number;
  max: number;
  // How many talks there is room for.
  fits: number;
};

const TASKS_SHARE = 0.6;
const LEAST_TALKS = 2;

// splitPanel divides the page; at is the share of the work the user chose, if any. It is null where there is no room for
// some of both: then the page scrolls as a whole.
export function splitPanel(
  s: SplitSizes,
  at: number | null = null,
): Split | null {
  const sure = Math.min(s.talks, LEAST_TALKS);
  const min = Math.min(s.least, s.tasks);
  const max = s.room - s.frame - sure * s.talk;
  if (max < min) return null;
  // What the talks do not need goes to the work, and the other way round.
  const spare = s.room - s.frame - s.talks * s.talk;
  const want =
    at === null
      ? Math.min(s.tasks, Math.max(s.room * TASKS_SHARE, spare))
      : at * s.room;
  const tasks = Math.round(Math.max(min, Math.min(want, max)));
  const left = s.room - s.frame - tasks;
  const fits =
    s.talks * s.talk <= left
      ? s.talks
      : Math.max(sure, Math.floor((left - s.more) / s.talk));
  return { tasks, min, max, fits };
}

// How many talks show where it is not known how many there is room for.
const TALKS = 5;

export type TalkRow = {
  task: DeviceTask;
  look: 'asks' | 'goes' | 'new' | 'seen' | 'away';
  // When it was last at it, or what is up with it.
  time: string;
};

// panelTalks are the talks with a boss: those that wait for the user first, and those there is no room for behind a line.
// What is new, goes on or is on screen is never behind it.
export function panelTalks(
  b: Boss,
  p: {
    online: (device: string) => boolean;
    unseen: (t: DeviceTask) => boolean;
    now: Date;
    // The key of the conversation on screen.
    on?: string;
    // How many there is room for.
    fits?: number;
  },
): { first: TalkRow[]; rest: TalkRow[]; note: string } {
  const asks = new Set(b.asking);
  const row = (t: DeviceTask): TalkRow => {
    const time = ago(at(t), p.now);
    if (!p.online(t.device)) return { task: t, look: 'away', time: '离线' };
    if (asks.has(t))
      return {
        task: t,
        look: 'asks',
        time: isCut(t) ? notDone : '等你回答',
      };
    if (t.status === 'running')
      return { task: t, look: 'goes', time: '在回答' };
    if (p.unseen(t) && t.key !== p.on) return { task: t, look: 'new', time };
    return {
      task: t,
      look: 'seen',
      time: t.status === 'error' ? '出错了' : time,
    };
  };
  const rows = b.talks.map(row);
  const waiting = rows.filter((r) => r.look === 'asks');
  const all = [...waiting, ...rows.filter((r) => r.look !== 'asks')];
  const stays = (r: TalkRow) =>
    r.task.key === p.on || ['asks', 'goes', 'new'].includes(r.look);
  let room = (p.fits ?? TALKS) - all.filter(stays).length;
  const first = all.filter((r) => stays(r) || room-- > 0);
  return {
    first,
    rest: all.filter((r) => !first.includes(r)),
    note: waiting.length ? `${waiting.length} 段等你` : '',
  };
}

// panelCall is what the button that opens the page says while it is closed: how much waits for the user, or else that
// there is a new answer in a talk.
export function panelCall(
  w: BossWork,
  talks: { first: TalkRow[] },
): { text: string; waits: number } | null {
  if (w.waiting) return { text: `${w.waiting} 件等你`, waits: w.waiting };
  if (w.stopped) return { text: '排队停下了', waits: 1 };
  if (talks.first.some((r) => r.look === 'new'))
    return { text: '新回复', waits: 0 };
  return null;
}

// sentLine is the one line in the conversation about what was given away in a turn; lined of it still waits for room, and
// idle of it was taken out of the line since.
export function sentLine(titles: string[], lined = 0, idle = 0): string {
  const sent = titles.length - lined - idle;
  const parts = [
    (sent > 0 || titles.length === 0) && `派出去 ${sent} 件`,
    lined > 0 && `${lined} 件在排队`,
    idle > 0 && `${idle} 件没在排队`,
  ].filter(Boolean);
  const names = titles.filter(Boolean);
  return `${parts.join('，')}${names.length ? `：${names.join('、')}` : ''}`;
}

// sentState is how one of them stands now, in a word; the page beside the conversation says the rest.
export function sentState(
  t: DeviceTask | undefined,
  online: (device: string) => boolean,
  // Where the board has it.
  place?: Place,
): string {
  if (!t) return '已删除';
  if (t.archived) return '已归档，能找回';
  if (!online(t.device) && t.status !== 'idle') return '设备离线';
  if (isCut(t)) return t.cut_off.going ? waitingForNet : notDone;
  return stateWord(t, place);
}

// stateWord says how a task given away stands; what the board knows of it goes before what its conversation is at.
export function stateWord(t: DeviceTask, place?: Place): string {
  if (place === 'later') return '暂时不做';
  switch (t.status) {
    case 'running':
      return '在做';
    case 'waiting':
      return '等你';
    case 'error':
      return '出错了';
    case 'interrupted':
      return '停下了';
    default:
      if (onlyBackground(t)) return '后台运行中';
      return place === 'finished'
        ? '已完成，还不能用'
        : place === 'you'
          ? '等你看'
          : place === 'done'
            ? '已结束'
            : roundDone;
  }
}

export type Sent = {
  id: string;
  task?: DeviceTask;
  // What stands on the board while no task does it.
  thing?: Thing;
  name?: string;
  state: string;
  how: 'sent' | 'lined' | 'idle';
};

// sentRows is how each of what was given away in a turn stands now.
export function sentRows(p: {
  ids: string[];
  lined?: Record<string, LinedUp>;
  task: (id: string) => DeviceTask | undefined;
  // What a task is called, and where it is on the board.
  about: (t: DeviceTask) => { name: string; place?: Place };
  thing: (id: string) => Thing | undefined;
  waits: (t: Thing) => string;
  online: (device: string) => boolean;
}): Sent[] {
  return p.ids.map((id) => {
    const waited = p.lined?.[id];
    const thing = waited && p.thing(id);
    const task = p.task(thing?.task_id ?? waited?.task ?? id);
    if (task) {
      const { name, place } = p.about(task);
      const state = sentState(task, p.online, place);
      return { id, task, name, state, how: 'sent' };
    }
    if (!waited)
      return { id, state: sentState(undefined, p.online), how: 'sent' };
    const name = thing?.title ?? waited.title;
    if (thing && placeOf(thing) === 'lined')
      return {
        id,
        thing,
        name,
        state: thing.queue?.stuck
          ? '排到了，还没能开始'
          : `在排队，${p.waits(thing)}`,
        how: 'lined',
      };
    // It began, and its task is not here to be seen.
    if (thing?.task_id || waited.task || thing?.state === 'doing')
      return { id, thing, name, state: '已经开始', how: 'sent' };
    return {
      id,
      thing,
      name,
      state: !thing
        ? '不在任务板上了'
        : thing.wait === 'major'
          ? '等你同意'
          : placeOf(thing) === 'next'
            ? '没在排队'
            : columns[placeOf(thing)],
      how: 'idle',
    };
  });
}
