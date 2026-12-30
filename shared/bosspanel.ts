import { askTool, planTool } from './ask';
import { awayToEnd, type EndAct, endActs, endedText, unchecked } from './board';
import type { Boss } from './bosses';
import { bossy } from './bosses';
import type { BossRow, BossWork } from './bosswork';
import { cutWhy, isCut, notDone, waitingForNet } from './cutoff';
import { ago } from './devices';
import type { Ended } from './ended';
import { type DeviceTask, onlyBackground } from './state';
import { roundDone } from './notify';
import type { Event, TodoColumn } from './types';

// The page beside the conversation of a boss (decision 0228): the work it gave away, and the talks beside its own
// conversation.
export const bossPanelName = '任务和单独聊';

// What a row looks like: it asks, failed, was cut off, goes on, is away, was stopped, is finished or is over.
export type Look =
  | 'asks'
  | 'bad'
  | 'cut'
  | 'goes'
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
  // What the user can do about it from the list; what it asks is answered in its conversation.
  act?: { does: 'settle' | 'goOn' | 'open' | 'end' | 'undo'; label: string };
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
  if (!p.online(task.device) && task.status !== 'idle')
    return {
      task,
      name: r.name,
      look: 'away',
      text: `在「${name}」上，离线了，连上后自动更新`,
    };
  if (r.thing)
    return says('asks', r.ask ?? '', {
      act: { does: 'settle', label: '没问题' },
    });
  if (r.stage === 'finished' || r.ended) {
    const act: EndAct = r.ended ? 'next' : 'done';
    const look = r.ended ? 'ended' : 'finished';
    if (!p.online(task.device))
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
      return says('goes', p.doing(task.id) || '正在做');
    case 'interrupted':
      return says(
        'still',
        `${r.ask ?? '停下了'}，${ago(at(task), p.now)}`,
        r.yours ? { act: { does: 'goOn', label: '继续' } } : {},
      );
    default:
      // The board asks something about it that is answered there.
      if (r.yours && r.ask) return says('asks', r.ask);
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
): {
  open: BossRow[];
  finished: BossRow[];
  // Those of what is finished there is a line for.
  more: BossRow[];
  done: BossRow[];
  note: string;
} {
  const open = w.open.filter((r) => !bossy(r.task));
  const stays = (r: BossRow) => !!r.ended && !!here[r.about?.key ?? ''];
  const finished = [...w.unchecked, ...w.done.filter(stays)].sort(
    (x, y) => Date.parse(at(y.task)) - Date.parse(at(x.task)),
  );
  const yours = open.filter((r) => r.yours).length;
  return {
    open,
    finished: finished.slice(0, FINISHED),
    more: finished.slice(FINISHED),
    done: w.done.filter((r) => !bossy(r.task) && !stays(r)),
    note:
      [yours && `${yours} 件等你`, w.running && `${w.running} 件在做`]
        .filter(Boolean)
        .join('，') || (w.finished ? `${w.finished} 件已完成，等检查` : ''),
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
  if (talks.first.some((r) => r.look === 'new'))
    return { text: '新回复', waits: 0 };
  return null;
}

// sentLine is the one line in the conversation about what was given away in a turn.
export const sentLine = (titles: string[]): string =>
  `派出去 ${titles.length} 件${titles.some(Boolean) ? `：${titles.filter(Boolean).join('、')}` : ''}`;

// sentState is how one of them stands now, in a word; the page beside the conversation says the rest.
export function sentState(
  t: DeviceTask | undefined,
  online: (device: string) => boolean,
  // Where the board has it.
  place?: TodoColumn,
): string {
  if (!t) return '已删除';
  if (t.archived) return '已归档，能找回';
  if (!online(t.device) && t.status !== 'idle') return '设备离线';
  if (isCut(t)) return t.cut_off.going ? waitingForNet : notDone;
  return stateWord(t, place);
}

// stateWord says how a task given away stands; what the board knows of it goes before what its conversation is at.
export function stateWord(t: DeviceTask, place?: TodoColumn): string {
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
