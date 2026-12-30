import {
  type Boards,
  columnsOf,
  type Off,
  openColumns,
  OTHERS,
  type Thing,
  thingKey,
} from './board';
import { Kept, type Store } from './lastseen';
import { ownNote } from './settled';
import type { Todo, TodoList } from './types';

// What there was to do on the devices that are away, as this client last saw it (decision 0279): only what a card and its
// page show, for the user alone. No agent and no tool reads it, and nothing is done by it.

const DAY = 24 * 60 * 60 * 1000;
// After so long it takes one line, and later it goes.
const LONG = 7 * DAY;
const GONE = 30 * DAY;
const MOST = 100;

export const LAST_BOARD_KEY = 'rift.lastboard';

export type SeenBoard = {
  list: TodoList;
  // When it was last known to be so.
  at: string;
  // The device has said so since it came online. What is not live stays old until it says so again.
  live: boolean;
  // Which boss each thing belongs to, by its id, on one brought back from an earlier start.
  kinds?: Record<string, string>;
};
export type SeenBoards = Record<string, SeenBoard>;

// tookBoard is after a device said what is on its board.
export const tookBoard = (
  seen: SeenBoards,
  device: string,
  list: TodoList,
  now: Date,
  online: boolean,
): SeenBoards => ({
  ...seen,
  [device]: { list, at: now.toISOString(), live: online },
});

// wentOff marks the boards of those that are not online any more; last is when each was seen online for the last time.
export function wentOff(
  seen: SeenBoards,
  online: (device: string) => boolean,
  last: Record<string, number>,
): SeenBoards {
  const off = Object.entries(seen).filter(([d, b]) => b.live && !online(d));
  if (off.length === 0) return seen;
  return {
    ...seen,
    ...Object.fromEntries(
      off.map(([d, b]) => [
        d,
        {
          ...b,
          live: false,
          at: new Date(Math.max(Date.parse(b.at), last[d] ?? 0)).toISOString(),
        },
      ]),
    ),
  };
}

// restored adds what was kept; what a device has said since goes before that.
export const restored = (seen: SeenBoards, kept: SeenBoards): SeenBoards => ({
  ...kept,
  ...seen,
});

export function forgot(seen: SeenBoards, devices: string[]): SeenBoards {
  if (!devices.some((d) => seen[d])) return seen;
  return Object.fromEntries(
    Object.entries(seen).filter(([d]) => !devices.includes(d)),
  );
}

const offFor = (b: SeenBoard, now: Date, back: boolean): Off | undefined => {
  const age = now.getTime() - Date.parse(b.at);
  if (age >= GONE) return undefined;
  return {
    at: b.at,
    ...(back ? { back } : {}),
    ...(age >= LONG && !back ? { long: true } : {}),
  };
};

// boardsOf are the boards to show. Without keeps only what is there now: the web may be open on somebody else's computer
// (decision 0130). Until it is known which devices are there, none is said to be away. was is what this gave before: what is
// still so stays the same object.
export function boardsOf(
  seen: SeenBoards,
  p: {
    online: (device: string) => boolean;
    known?: boolean;
    keeps: boolean;
    now: Date;
    was?: Boards;
  },
): Boards {
  const out: Boards = {};
  for (const [d, b] of Object.entries(seen)) {
    if (b.live && p.online(d)) {
      out[d] = b.list;
      continue;
    }
    const off = p.keeps && offFor(b, p.now, p.known === false || p.online(d));
    if (!off) continue;
    const was = p.was?.[d];
    out[d] =
      was?.off &&
      was.todos === b.list.todos &&
      was.off.at === off.at &&
      was.off.back === off.back &&
      was.off.long === off.long
        ? was
        : {
            ...b.list,
            // Nobody can say how much is at work there now.
            hands: undefined,
            off,
            ...(b.kinds ? { kinds: b.kinds } : {}),
          };
  }
  const { was } = p;
  const ids = Object.keys(out);
  return was &&
    ids.length === Object.keys(was).length &&
    ids.every((d) => out[d] === was[d])
    ? was
    : out;
}

type Stored = {
  user: string;
  devices: Record<
    string,
    { name: string; at: string; todos: (Todo & { kind?: string })[] }
  >;
};

// keptOf is what is stored of a thing: field by field, so that nothing new is stored without a thought. What the boss
// wrote for the agent and what was said in conversations stay on the device.
function keptOf(t: Todo): Todo {
  const { queue: q, settled: s, added_by: by, card, moving: m, place: at } = t;
  const note = ownNote(t);
  const kept: Todo = {
    id: t.id,
    title: t.title,
    text: t.text,
    why: t.why,
    project: t.project,
    state: t.state,
    major: t.major,
    approved: t.approved,
    added_by: by && { task_id: by.task_id, title: by.title, kind: by.kind },
    auto: t.auto,
    task_id: t.task_id,
    ready: t.ready,
    result: t.result,
    decide: t.decide,
    replace_ask: t.replace_ask,
    settled: s && { by: s.by, boss: s.boss },
    note:
      s?.words && note.includes(s.words.text) ? undefined : note || undefined,
    remind_at: t.remind_at,
    created_at: t.created_at,
    updated_at: t.updated_at,
    version: t.version,
    category_id: t.category_id,
    column: t.column,
    wait: t.wait,
    shows: t.shows,
    halt: t.halt,
    card: card && {
      did: card.did,
      doing: card.doing,
      next: card.next,
      blocked: card.blocked,
    },
    moving: m && {
      device_id: m.device_id,
      task_id: m.task_id,
      at: m.at,
      unsure: m.unsure,
      device: m.device,
    },
    place: at && {
      name: at.name,
      device_id: at.device_id,
      path: at.path,
      group: { mode: at.group.mode },
      on: at.on,
      away: at.away,
    },
    queue: q && {
      at: q.at,
      queued_at: q.queued_at,
      off: q.off,
      start: {
        caller: {
          task_id: '',
          title: q.start.caller.title,
          category_id: q.start.caller.category_id,
          agent: q.start.caller.agent,
          mode: q.start.caller.mode,
        },
        request: { action: q.start.request.action },
      },
    },
  };
  return kept;
}

// packBoards turns the boards of the other devices ('' is this one) into text to store.
export function packBoards(
  user: string,
  seen: SeenBoards,
  p: {
    now: Date;
    // '' where it is not known now; names has what it was called before.
    name: (device: string) => string;
    names?: Record<string, string>;
    kind: (t: Thing) => string;
  },
): string {
  const devices: Stored['devices'] = {};
  for (const [device, b] of Object.entries(seen)) {
    if (!device) continue;
    if (!b.live && !offFor(b, p.now, false)) continue;
    const cols = columnsOf(
      b.list.todos.map((t) => ({
        ...t,
        device,
        key: thingKey(device, t.id),
        ...(b.live ? {} : { off: { at: b.at } }),
        ...(b.kinds?.[t.id] ? { kind: b.kinds[t.id] } : {}),
      })),
    );
    devices[device] = {
      name: p.name(device) || (p.names?.[device] ?? ''),
      at: b.live ? p.now.toISOString() : b.at,
      todos: openColumns
        .flatMap((c) => cols[c])
        .slice(0, MOST)
        .map((t) => {
          const kind = p.kind(t);
          return { ...keptOf(t), ...(kind === OTHERS ? {} : { kind }) };
        }),
    };
  }
  return JSON.stringify({ user, devices } satisfies Stored);
}

export type LastBoards = { seen: SeenBoards; names: Record<string, string> };

// unpackBoards reads what packBoards stored; null when there is nothing, it cannot be read, or it is another account's.
export function unpackBoards(
  raw: string | null,
  user: string,
): LastBoards | null {
  let v: Partial<Stored> | null;
  try {
    v = JSON.parse(raw ?? 'null') as Partial<Stored> | null;
  } catch {
    return null;
  }
  if (v?.user !== user) return null;
  const out: LastBoards = { seen: {}, names: {} };
  for (const [id, d] of Object.entries(v.devices ?? {})) {
    if (!Array.isArray(d?.todos) || Number.isNaN(Date.parse(d.at))) continue;
    const kinds: Record<string, string> = {};
    const todos = d.todos.map(({ kind, ...t }) => {
      if (kind) kinds[t.id] = kind;
      return t;
    });
    out.names[id] = d.name;
    out.seen[id] = { list: { todos }, at: d.at, live: false, kinds };
  }
  return out;
}

// BoardKeeper stores that for the account that is logged in, apart from the list of tasks.
export class BoardKeeper extends Kept<LastBoards> {
  constructor(store: Store | null) {
    super(store, LAST_BOARD_KEY, unpackBoards);
  }
}
