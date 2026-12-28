import { type Boards, type Thing, things, waitsFor } from './board';
import type { Boss } from './bosses';
import { type DeviceTask, onlyBackground } from './state';

// How many rows a boss has below it before the rest is behind a line; what waits for the user is never behind it.
export const FIRST = 3;

export type BossRow = {
  task: DeviceTask;
  // It waits for the user.
  yours: boolean;
  // What the user is to do about it, when its state does not say.
  ask?: string;
  // What the board has about it, when it is there to be looked at.
  thing?: Thing;
};

export type BossWork = {
  // How much waits for the user and how much goes on.
  waiting: number;
  running: number;
  // What always shows, and what is behind the line until the user asks for it.
  first: BossRow[];
  rest: BossRow[];
  // The same by whether it is over, for where there is room for all.
  open: BossRow[];
  done: BossRow[];
  // The line, or '' when nothing is behind it, and what it says once all shows.
  more: string;
  less: string;
};

// bossWork is what a client shows below a boss (decision 0227): what waits for the user, failed or is there to be looked
// at, then what goes on, then what is stuck on a device that is away or was stopped, and at last what is done.
export function bossWork(
  b: Boss,
  boards: Boards,
  online: (device: string) => boolean,
): BossWork {
  const look = new Map(
    things(boards)
      .filter((t) => t.column === 'you' && t.wait === 'test')
      .map((t) => [t.task_id, t]),
  );
  const asks = new Set(b.asking);
  const shown = new Set(b.under);
  const all = [...b.under, ...b.work.filter((t) => !shown.has(t))];
  const goes = (t: DeviceTask) => t.status === 'running' || onlyBackground(t);
  const isLook = (t: DeviceTask) =>
    t.status === 'idle' && !goes(t) && online(t.device) && look.has(t.id);
  const isYours = (t: DeviceTask) =>
    asks.has(t) || isLook(t) || (t.status === 'error' && online(t.device));

  const at = (t: DeviceTask) => Date.parse(t.active_at || t.updated_at);
  const later = (x: DeviceTask, y: DeviceTask) => at(y) - at(x);
  const yours = all
    .filter((t) => isYours(t) && (shown.has(t) || isLook(t)))
    .sort(
      (x, y) =>
        Number(x.status === 'error') - Number(y.status === 'error') ||
        later(x, y),
    );
  const others = b.under.filter((t) => !isYours(t));
  const going = others.filter((t) => online(t.device) && goes(t));
  const away = others.filter((t) => !online(t.device) && t.status !== 'idle');
  const stopped = others.filter(
    (t) => online(t.device) && t.status === 'interrupted',
  );
  const placed = new Set([...going, ...away, ...stopped]);
  const over = others.filter((t) => !placed.has(t));

  const row = (t: DeviceTask): BossRow => ({
    task: t,
    yours: isYours(t),
    ...(isLook(t) ? { ask: waitsFor.test, thing: look.get(t.id) } : {}),
  });
  const open = [...going, ...away, ...stopped];
  const room = Math.max(0, FIRST - yours.length);
  const hidden = open.slice(room);
  const count = (of: DeviceTask[]) =>
    of.filter((t) => hidden.includes(t)).length;
  const left = [
    count(going) && `${count(going)} 件在做`,
    count(away) && `${count(away)} 件离线`,
    count(stopped) && `${count(stopped)} 件停下了`,
  ].filter(Boolean);
  const rest = [...hidden, ...over];
  return {
    // The boss itself may ask as well, which is no row below it.
    waiting: b.waiting - asks.size + yours.length,
    running: going.length,
    first: [...yours, ...open.slice(0, room)].map(row),
    rest: rest.map(row),
    open: [...yours, ...open].map(row),
    done: over.map(row),
    more: [
      left.length && `还有 ${left.join('，')}`,
      over.length && `刚做完 ${over.length} 件`,
    ]
      .filter(Boolean)
      .join('，'),
    less: hidden.length ? `收起多出的 ${rest.length} 件` : '收起刚做完的',
  };
}

// bossFold is where a client keeps that the user folded the work of a boss: by what it is in charge of, so that it stays
// when the boss moves to another device.
export const bossFold = (b: Boss): string =>
  `boss:${b.task.category_id ?? b.key}`;
