import type { ProgressBlock } from './progress';
import { type Switched, switchesIn } from './agentswitch';
import { asksForEnvVar, listEnvTool, requestEnvTool } from './envvars';
import { askTool, enterPlanTool, planTool } from './ask';
import {
  askBossTool,
  betweenBosses,
  createProjectTool,
  handedOut,
  hubDetail,
  hubToolAsks,
  hubToolLabel,
  isHubTool,
  itsTurn,
  linedUp,
  planText,
  startTaskTool,
} from './hub';
import { memoryToolLabel } from './memory';
import type { Connection, DeviceNotice } from './notice';
import { rewoundText } from './rewind';
import type {
  AskedFor,
  Answers,
  AttachmentRef,
  Event,
  MemoryNote,
  MessageFrom,
  PermissionDecisionResponse,
  QueuedMessage,
  ResolveReason,
  SettledNote,
  StepStatus,
  Task,
  TaskStatus,
  WorkNote,
} from './types';

// A task as the desktop sees it: which device runs it ('' is this one) and its key across devices.
export type DeviceTask = Task & {
  device: string;
  key: string;
  // What the board called it when its device was last there, on one brought back from then (lastseen.ts).
  called?: string;
  // The board had it then among what is finished and not checked yet.
  unchecked?: boolean;
};

const atWork = (t: Task) => t.status === 'running' || t.status === 'waiting';

// onlyBackground: the last turn ended well, but commands or sub-agents it started still run (decision 0162).
export const onlyBackground = (t: Task): boolean =>
  t.status === 'idle' && !!t.background_running;

// activeAt is what task lists go by: when the user last sent something or a turn last ended (decision 0150).
export const activeAt = (t: Task): string => t.active_at || t.updated_at;

// activityOf mirrors protocol.Event.ActiveAt: when the activity was that e tells of, or ''.
function activityOf(e: Event): string {
  if (e.parent_tool_use_id) return '';
  switch (e.type) {
    case 'user_message':
    case 'turn_done':
      return e.ts;
    case 'status':
      return e.status === 'error' || e.status === 'interrupted' ? e.ts : '';
    case 'permission_resolved':
      return e.answers && Object.keys(e.answers).length ? e.ts : '';
    case 'queue':
      return e.queue?.at(-1)?.created_at ?? '';
    default:
      return '';
  }
}

// taskOf finds a task by its ID: on device, or on another one it was given to.
export const taskOf = (
  tasks: Record<string, DeviceTask>,
  device: string,
  id: string,
): DeviceTask | undefined =>
  tasks[taskKey(device, id)] ?? Object.values(tasks).find((t) => t.id === id);

export function taskKey(device: string, id: string): string {
  return device ? `${device}/${id}` : id;
}

export type State = {
  connection: Connection;
  everConnected: boolean;
  tasks: Record<string, DeviceTask>;
  events: Record<string, Event[]>;
  // Tasks whose stored history has been loaded; events of others are only what arrived live.
  loaded: Record<string, true>;
  // Tasks whose earliest stored event has been loaded: no older page is left to ask for.
  complete: Record<string, true>;
  // What came along with a task's latest page from before it, because it still held; see withCarried.
  carried: Record<string, Event[]>;
  // Tasks deleted since this client started, for one that was open at the time.
  gone: Record<string, true>;
  // Devices that have answered since this client started: what they say goes before what was last seen of them.
  heard: Record<string, true>;
  // Counts up whenever a device's board may have changed.
  boards: Record<string, number>;
  // Counts how often what is set for the projects of a device changed, or may have while it was not heard.
  marked: Record<string, number>;
  // The same for its works.
  works: Record<string, number>;
};

export const initialState: State = {
  connection: 'connecting',
  everConnected: false,
  tasks: {},
  events: {},
  loaded: {},
  complete: {},
  carried: {},
  gone: {},
  heard: {},
  boards: {},
  marked: {},
  works: {},
};

// ofDevice says whether a task key belongs to device.
const ofDevice = (key: string, device: string) =>
  device ? key.startsWith(`${device}/`) : !key.includes('/');

const without = <T>(rec: Record<string, T>, device: string) =>
  Object.fromEntries(Object.entries(rec).filter(([k]) => !ofDevice(k, device)));

// merge puts a loaded page among the events held. It stands for all from its first seq to its last: deltas that came in
// live may be joined into one of it.
function merge(page: Event[], held: Event[]): Event[] {
  if (page.length === 0) return held;
  const from = page[0].seq;
  const to = page[page.length - 1].seq;
  return [
    ...held.filter((e) => e.seq < from),
    ...page,
    ...held.filter((e) => e.seq > to),
  ];
}

// withCarried puts what a task's latest page carried before the events held, for what says how things are now: the queue
// and what runs in the background. The conversation itself goes without, as it has a gap there.
export function withCarried(
  carried: Event[] | undefined,
  events: Event[],
): Event[] {
  const from = events[0]?.seq ?? 0;
  const older = (carried ?? []).filter((e) => e.seq < from);
  return older.length ? [...older, ...events] : events;
}

// drop takes tasks out of the list with everything kept about them.
function drop(s: State, keys: string[]): State {
  if (keys.length === 0) return s;
  const out = new Set(keys);
  const rest = <T>(rec: Record<string, T>) =>
    Object.fromEntries(Object.entries(rec).filter(([k]) => !out.has(k)));
  return {
    ...s,
    tasks: rest(s.tasks),
    events: rest(s.events),
    loaded: rest(s.loaded),
    complete: rest(s.complete),
    carried: rest(s.carried),
  };
}

const gone = (s: State, keys: string[]): State =>
  keys.length === 0
    ? s
    : {
        ...drop(s, keys),
        gone: {
          ...s.gone,
          ...Object.fromEntries(keys.map((k) => [k, true as const])),
        },
      };

const boardMoved = (s: State, device: string): State => ({
  ...s,
  boards: { ...s.boards, [device]: (s.boards[device] ?? 0) + 1 },
});

const worksMoved = (s: State, device: string): State => ({
  ...s,
  works: { ...s.works, [device]: (s.works[device] ?? 0) + 1 },
});

const markedAgain = (s: State, device: string): State => ({
  ...s,
  marked: { ...s.marked, [device]: (s.marked[device] ?? 0) + 1 },
});

export type Action =
  | { type: 'notice'; notice: DeviceNotice }
  | { type: 'connection'; connection: Connection }
  // Tasks of other devices as this client last saw them, for while those are offline (decision 0130).
  | { type: 'restore'; tasks: DeviceTask[] }
  // The device is no longer one of the account's.
  | { type: 'forget'; device: string };

export function reduce(s: State, a: Action): State {
  if (a.type === 'connection') {
    return {
      ...s,
      connection: a.connection,
      everConnected: s.everConnected || a.connection === 'up',
    };
  }
  if (a.type === 'restore') {
    const add = a.tasks.filter((t) => !s.heard[t.device]);
    return {
      ...s,
      tasks: { ...s.tasks, ...Object.fromEntries(add.map((t) => [t.key, t])) },
    };
  }
  if (a.type === 'forget')
    return drop(
      s,
      Object.keys(s.tasks).filter((k) => ofDevice(k, a.device)),
    );
  const n = a.notice;
  if (n.kind === 'task') {
    const key = taskKey(n.device, n.task.id);
    const old = s.tasks[key];
    // A snapshot replayed after a reconnect may be older than one already applied.
    if (old && old.last_seq > n.task.last_seq) return s;
    const { [key]: back, ...rest } = s.gone;
    // An older riftd does not say; updated_at moves on with every step, so what was seen of the turn goes before it.
    const active_at =
      n.task.active_at ||
      (old && atWork(old) && atWork(n.task) && old.active_at) ||
      n.task.updated_at;
    return {
      ...s,
      tasks: {
        ...s.tasks,
        [key]: { ...n.task, device: n.device, key, active_at },
      },
      gone: back ? rest : s.gone,
    };
  }
  if (n.kind === 'reset') {
    return {
      ...s,
      events: without(s.events, n.device),
      loaded: without(s.loaded, n.device),
      complete: without(s.complete, n.device),
      carried: without(s.carried, n.device),
      heard: { ...s.heard, [n.device]: true },
    };
  }
  if (n.kind === 'removed') return gone(s, [taskKey(n.device, n.task_id)]);
  if (n.kind === 'todos') return boardMoved(s, n.device);
  if (n.kind === 'projects') return markedAgain(s, n.device);
  if (n.kind === 'works') return worksMoved(s, n.device);
  if (n.kind === 'synced') {
    s = worksMoved(boardMoved(s, n.device), n.device);
    // Whoever connects for the first time reads them anyway.
    s =
      s.marked[n.device] === undefined
        ? { ...s, marked: { ...s.marked, [n.device]: 0 } }
        : markedAgain(s, n.device);
    const listed = new Set(n.task_ids.map((id) => taskKey(n.device, id)));
    return gone(
      s,
      Object.keys(s.tasks).filter(
        (k) => ofDevice(k, n.device) && !listed.has(k),
      ),
    );
  }
  if (n.kind === 'history' || n.kind === 'earlier') {
    const key = taskKey(n.device, n.task_id);
    if (s.gone[key]) return s;
    let complete = s.complete;
    if (n.complete) complete = { ...complete, [key]: true };
    else if (complete[key]) {
      const { [key]: _, ...rest } = complete;
      complete = rest;
    }
    const page = n.events.filter((e) => !e.carried);
    return {
      ...s,
      events: { ...s.events, [key]: merge(page, s.events[key] ?? []) },
      carried:
        n.kind === 'history'
          ? { ...s.carried, [key]: n.events.filter((e) => e.carried) }
          : s.carried,
      loaded: n.kind === 'history' ? { ...s.loaded, [key]: true } : s.loaded,
      complete,
    };
  }
  const ev = n.event;
  const key = taskKey(n.device, ev.task_id);
  if (s.gone[key]) return s;
  const list = s.events[key] ?? [];
  if (list.length > 0 && list[list.length - 1].seq >= ev.seq) return s;
  const next = { ...s, events: { ...s.events, [key]: [...list, ev] } };
  const t = s.tasks[key];
  if (ev.type === 'title' && t && ev.text)
    next.tasks = { ...s.tasks, [key]: { ...t, title: ev.text } };
  const active_at = activityOf(ev);
  if (t && active_at && !(Date.parse(active_at) <= Date.parse(activeAt(t))))
    next.tasks = { ...s.tasks, [key]: { ...t, active_at } };
  return next;
}

// Last path segment, so the list shows "rift" for "/Users/me/rift"; Windows paths too.
export function dirName(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, '');
  if (!trimmed) return path ? path[0] : '未知目录';
  return trimmed.split(/[\\/]/).pop() || trimmed;
}

export type FeedItem =
  // from is set on what the user did not write: another task's word, or riftd's on work that was given away.
  | {
      kind: 'user';
      key: string;
      text: string;
      attachments?: AttachmentRef[];
      from?: MessageFrom[];
      asked?: AskedFor[];
    }
  // Another task's own answer to the user.
  | {
      kind: 'answer';
      key: string;
      from: MessageFrom;
      text: string;
      isError: boolean;
    }
  | {
      kind: 'say';
      key: string;
      text: string;
      streaming: boolean;
      asked?: AskedFor[];
    }
  | {
      kind: 'tool';
      key: string;
      tool: string;
      input: Record<string, unknown>;
      result?: string;
      isError?: boolean;
      denied?: string;
      attachments?: AttachmentRef[];
    }
  | { kind: 'error'; key: string; text: string }
  // from is the conversation it speaks of, when it leads to one.
  // limit is the boss, by its category, whose limit on models it is about.
  | {
      kind: 'note';
      key: string;
      text: string;
      from?: MessageFrom;
      limit?: string;
      // Set when it tells what the user had cleaned.
      cleaned?: boolean;
    }
  // From here on another agent goes on (decision 0267).
  | ({ kind: 'switched' } & Switched)
  // What the agent changed in its memory; undone once the user took it back.
  | { kind: 'memory'; key: string; note: MemoryNote; undone: boolean }
  // Why the task goes on with the memory of Claude Code itself.
  | { kind: 'legacy'; key: string; text: string }
  // What a boss made a work of, or that it is put away (decision 0296).
  | { kind: 'work'; key: string; note: WorkNote };

// forkedNote marks where a forked task's copied history ends; turns counts the source's turns before it.
const forkedNote = (e: Event, turns: number) =>
  `从「${e.text ?? ''}」第 ${e.forked_turns || turns} 轮分叉`;

const noteItem = (e: Event): Extract<FeedItem, { kind: 'note' }> => ({
  kind: 'note',
  key: `${e.seq}`,
  text: e.text ?? '',
  ...(e.from?.length ? { from: e.from[0] } : {}),
  ...(e.limit_of ? { limit: e.limit_of } : {}),
  ...(e.clean_job ? { cleaned: true } : {}),
});

// noticeItem is a notice as the conversation shows it; a switch that came to nothing is not shown.
function noticeItem(
  e: Event,
  switches: Switched[],
): Extract<FeedItem, { kind: 'note' | 'switched' }> | null {
  if (!e.switched) return noteItem(e);
  const s = switches.find((x) => x.key === String(e.seq));
  return s ? { kind: 'switched', ...s } : null;
}

const answerItem = (
  e: Event,
  from: MessageFrom,
): Extract<FeedItem, { kind: 'answer' }> => ({
  kind: 'answer',
  key: `${e.seq}`,
  from,
  text: e.text ?? '',
  isError: !!e.is_error,
});

// known tells which messages only repeat to the agent what the user said of something major, which a line above shows
// already.
function known(): (e: Event) => boolean {
  const seen = new Set<string>();
  const key = (f: MessageFrom) => `${f.answer?.id} ${f.answer?.said}`;
  return (e) => {
    const from = e.from ?? [];
    if (!from.length || from.some((f) => !f.answer)) return false;
    if (e.type === 'user_message') return from.every((f) => seen.has(key(f)));
    for (const f of from) seen.add(key(f));
    return false;
  };
}

// noteMemory adds a change the agent made to its memory, or marks the one that was taken back.
function noteMemory(items: { kind: string }[], e: Event) {
  const note = e.memory;
  if (!note) return;
  if (note.change !== 'undone') {
    const item: FeedItem = {
      kind: 'memory',
      key: `${e.seq}`,
      note,
      undone: false,
    };
    items.push(item);
    return;
  }
  for (const i of items as FeedItem[])
    if (
      i.kind === 'memory' &&
      i.note.id === note.id &&
      i.note.version === note.version
    )
      i.undone = true;
}

// feed turns the event log into what the conversation pane shows. Streaming deltas build a
// provisional reply that the final assistant_text replaces, so replay and live look the same.
export function feed(events: Event[]): FeedItem[] {
  const items: FeedItem[] = [];
  const switches = switchesIn(events);
  const tools = new Map<string, Extract<FeedItem, { kind: 'tool' }>>();
  const toolOfRequest = new Map<string, string>();
  let live: Extract<FeedItem, { kind: 'say' }> | null = null;
  let turns = 0;
  const repeats = known();
  const key = (e: Event) => `${e.seq}`;
  for (const e of events) {
    if (e.parent_tool_use_id && !tools.has(e.parent_tool_use_id)) continue;
    const again = repeats(e);
    switch (e.type) {
      case 'user_message':
        live = null;
        if (again) break;
        if (e.resumed) {
          items.push({ kind: 'note', key: key(e), text: e.text ?? '' });
          break;
        }
        items.push({
          kind: 'user',
          key: key(e),
          text: e.text ?? '',
          ...(e.attachments?.length ? { attachments: e.attachments } : {}),
          ...(e.from?.length ? { from: e.from } : {}),
          ...(e.asked?.length ? { asked: e.asked } : {}),
        });
        break;
      case 'text_delta':
        if (!live) {
          live = { kind: 'say', key: key(e), text: '', streaming: true };
          items.push(live);
        }
        live.text += e.text ?? '';
        break;
      case 'assistant_text':
        if (live) {
          live.text = e.text ?? '';
          live.streaming = false;
          if (e.asked?.length) live.asked = e.asked;
        } else {
          items.push({
            kind: 'say',
            key: key(e),
            text: e.text ?? '',
            streaming: false,
            ...(e.asked?.length ? { asked: e.asked } : {}),
          });
        }
        live = null;
        break;
      case 'tool_call': {
        live = null;
        const item = {
          kind: 'tool' as const,
          key: key(e),
          tool: e.tool ?? '',
          input: e.input ?? {},
        };
        items.push(item);
        if (e.tool_use_id) tools.set(e.tool_use_id, item);
        break;
      }
      case 'tool_result': {
        const t = e.tool_use_id ? tools.get(e.tool_use_id) : undefined;
        if (t) {
          t.result = e.text ?? '';
          t.isError = e.is_error;
          if (e.attachments?.length) t.attachments = e.attachments;
        }
        break;
      }
      case 'permission_request':
        if (e.request_id && e.tool_use_id)
          toolOfRequest.set(e.request_id, e.tool_use_id);
        break;
      case 'permission_resolved': {
        if (e.decision !== 'deny' || !e.request_id) break;
        const t = tools.get(toolOfRequest.get(e.request_id) ?? '');
        if (t) t.denied = denyText(e);
        break;
      }
      case 'turn_done':
        if (!e.parent_tool_use_id) turns++;
        if (live) live.streaming = false;
        live = null;
        break;
      case 'forked':
        items.push({ kind: 'note', key: key(e), text: forkedNote(e, turns) });
        break;
      case 'rewound':
        items.push({ kind: 'note', key: key(e), text: rewoundText(e) });
        break;
      case 'answer':
        if (e.from?.length) items.push(answerItem(e, e.from[0]));
        break;
      case 'notice': {
        const item = noticeItem(e, switches);
        if (item) items.push(item);
        break;
      }
      case 'memory_saved':
        noteMemory(items, e);
        break;
      case 'work':
        if (e.work) items.push({ kind: 'work', key: key(e), note: e.work });
        break;
      case 'legacy_memory':
        items.push({ kind: 'legacy', key: key(e), text: e.text ?? '' });
        break;
      case 'error':
        items.push({ kind: 'error', key: key(e), text: e.text ?? '' });
        break;
      case 'status':
        if (e.status === 'interrupted') {
          items.push({
            kind: 'note',
            key: key(e),
            text: interruptedText(e),
          });
        }
        break;
    }
  }
  return items;
}

// What cut a turn off says it all; an interrupt of the user has nothing to say.
const interruptedText = (e: Event): string =>
  e.cut && e.text ? e.text : e.text ? `已中断：${e.text}` : '已中断';

function denyText(e: Event): string {
  switch (e.reason) {
    case 'auto':
      return e.text ? `已自动拒绝：${e.text}` : '已自动拒绝';
    case 'interrupt':
      return '任务中断，已拒绝';
    case 'expired':
      return '审批已作废';
    case 'cancelled':
      return 'Agent 撤回了这次请求';
    default:
      return '你拒绝了';
  }
}

// RunState is how a step or sub-agent is doing: running in the foreground or in the background,
// or how it ended.
export type RunState = 'running' | 'background' | 'done' | 'error' | 'stopped';

// Step is one tool call in the conversation. A step the agent announced as a task (task_started)
// ends with its task_finished; any other step ends with its result, a denial or the end of its turn.
export type Step = {
  kind: 'tool';
  key: string;
  id: string;
  tool: string;
  input: Record<string, unknown>;
  result?: string;
  isError?: boolean;
  denied?: string;
  // Images the tool returned, stored by riftd as task attachments (decision 0065).
  attachments?: AttachmentRef[];
  state: RunState;
  // The agent-side task id, needed to stop this step on its own.
  taskId?: string;
  // What the user answered an AskUserQuestion with.
  answers?: Answers;
  // What the user said when denying, e.g. how a plan should change.
  note?: string;
  deniedBy?: ResolveReason;
  // Set when it ran in the background at some point, with the time its call arrived.
  background?: boolean;
  startedAt?: string;
};

// AgentCard is a sub-agent call holding everything the sub-agent did and said.
export type AgentCard = {
  kind: 'agent';
  key: string;
  id: string;
  tool: string;
  description: string;
  // What the main agent told the sub-agent to do (input.prompt).
  prompt: string;
  result?: string;
  isError?: boolean;
  denied?: string;
  state: RunState;
  taskId?: string;
  background?: boolean;
  startedAt?: string;
  steps: number;
  items: Block[];
};

// InitBlock is the project init script run that precedes the first message (decision 0040).
export type InitBlock = {
  kind: 'init';
  key: string;
  state: 'running' | 'done' | 'failed' | 'stopped';
  output: string;
  error: string;
};

// ThinkBlock is one stretch of the agent's thinking; models that keep it private send none.
export type ThinkBlock = {
  kind: 'think';
  key: string;
  text: string;
  streaming: boolean;
};

// StepGroup is what the agent did between two things it said: rows holds its steps and the thinking around them in
// order, steps only the former. In a conversation there is always a step; thinking without any stays a block of its own.
export type StepGroup = {
  kind: 'steps';
  key: string;
  steps: Step[];
  rows: (Step | ThinkBlock)[];
};

// RewoundBlock stands in for a rewind; with conversation it closes the turns it went back on, which may be shown.
export type RewoundBlock = {
  kind: 'rewound';
  key: string;
  text: string;
  conversation: boolean;
};

// HandedBlock lists the tasks a turn gave work to, by id, below what it says about them. lined are the things on the board
// among them that had to wait for room, and the task that does it once its turn came (decision 0270).
export type HandedBlock = {
  kind: 'handed';
  key: string;
  ids: string[];
  lined?: Record<string, LinedUp>;
};
export type LinedUp = { title: string; task?: string };

// SettledBlock is what a boss took off the board in a turn by the user's words, below what it says about that; its key
// ends with the event that ended the turn.
export type SettledBlock = {
  kind: 'settled';
  key: string;
  notes: SettledNote[];
};

export type Block =
  | Exclude<FeedItem, { kind: 'tool' }>
  | ProgressBlock
  | RewoundBlock
  | ThinkBlock
  | StepGroup
  | AgentCard
  | InitBlock
  | HandedBlock
  | SettledBlock;

// initPending: the task's first message is still waiting for its init script.
export function initPending(events: Event[]): boolean {
  let started = false;
  for (const e of events) {
    if (e.type === 'user_message') return false;
    if (e.type === 'init_script_start') started = true;
  }
  return started;
}

const agentTools = new Set(['Agent', 'Task']);

// Questions and plans are conversations with the user, so they never fold into a group of steps.
export const standalone = (tool: string) =>
  tool === askTool || tool === planTool || tool === enterPlanTool;

// addThought puts a thought with the steps before it: models that think out loud do so before nearly every step, and
// none would fold if each thought set them apart (decision 0139).
function addThought(items: Block[], t: ThinkBlock) {
  const last = items[items.length - 1];
  if (last?.kind === 'steps' && !standalone(last.steps[0].tool))
    last.rows.push(t);
  else items.push(t);
}

// addStep puts a step with those before it, and with the thinking that led to the first of them.
function addStep(items: Block[], step: Step) {
  const alone = standalone(step.tool);
  const last = items[items.length - 1];
  if (last?.kind === 'steps' && !alone && !standalone(last.steps[0].tool)) {
    last.steps.push(step);
    last.rows.push(step);
    return;
  }
  const led: ThinkBlock[] = [];
  while (!alone) {
    const t = items[items.length - 1];
    if (t?.kind !== 'think') break;
    led.unshift(t);
    items.pop();
  }
  items.push({
    kind: 'steps',
    key: led[0]?.key ?? step.key,
    steps: [step],
    rows: [...led, step],
  });
}

// conversation is feed with the steps between two replies folded into groups and each sub-agent's
// events (marked by parent_tool_use_id) moved into its card, the way the desktop shows them.
export function conversation(events: Event[]): Block[] {
  type Box = {
    items: Block[];
    live: Extract<Block, { kind: 'say' }> | null;
    think: ThinkBlock | null;
  };
  const main: Box = { items: [], live: null, think: null };
  const switches = switchesIn(events);
  const boxes = new Map<string, Box>();
  const calls = new Map<string, Step | AgentCard>();
  const runs = new Map<string, Run>();
  const toolOfRequest = new Map<string, string>();
  const key = (e: Event) => `${e.seq}`;
  const boxOf = (e: Event) =>
    (e.parent_tool_use_id && boxes.get(e.parent_tool_use_id)) || main;
  const all = () => [main, ...boxes.values()];
  let init: InitBlock | null = null;
  let turns = 0;
  let handed: string[] = [];
  const lined = new Map<string, LinedUp>();
  let taken: SettledNote[] = [];
  const endThink = (b: Box) => {
    if (b.think) b.think.streaming = false;
    b.think = null;
  };
  const endTurn = (e: Event) => {
    if (taken.length)
      main.items.push({
        kind: 'settled',
        key: `settled:${e.seq}`,
        notes: taken,
      });
    taken = [];
    if (handed.length)
      main.items.push({
        kind: 'handed',
        key: `handed:${e.seq}`,
        ids: handed,
        ...(handed.some((id) => lined.has(id))
          ? {
              lined: Object.fromEntries(
                [...lined].filter(([id]) => handed.includes(id)),
              ),
            }
          : {}),
      });
    handed = [];
    for (const b of all()) {
      if (b.live) b.live.streaming = false;
      b.live = null;
      endThink(b);
    }
    for (const r of runs.values()) r.ended = true;
  };
  const repeats = known();
  for (const e of events) {
    if (e.parent_tool_use_id && !boxes.has(e.parent_tool_use_id)) continue;
    const again = repeats(e);
    switch (e.type) {
      // One step at the top however often it reran; a rerun starts it over.
      case 'init_script_start':
        if (!init) {
          init = {
            kind: 'init',
            key: 'init',
            state: 'running',
            output: '',
            error: '',
          };
          main.items.unshift(init);
        }
        Object.assign(init, { state: 'running', output: '', error: '' });
        break;
      case 'init_script_output':
        if (init) init.output += e.text ?? '';
        break;
      case 'init_script_done':
        if (!init) break;
        init.error = e.text ?? '';
        init.state = !e.is_error
          ? 'done'
          : e.text === '初始化脚本被中断'
            ? 'stopped'
            : 'failed';
        break;
      case 'user_message':
        for (const b of all()) {
          b.live = null;
          endThink(b);
        }
        if (again) break;
        if (e.resumed) {
          main.items.push({ kind: 'note', key: key(e), text: e.text ?? '' });
          break;
        }
        main.items.push({
          kind: 'user',
          key: key(e),
          text: e.text ?? '',
          ...(e.attachments?.length ? { attachments: e.attachments } : {}),
          ...(e.from?.length ? { from: e.from } : {}),
          ...(e.asked?.length ? { asked: e.asked } : {}),
        });
        break;
      case 'thinking_delta': {
        const b = boxOf(e);
        if (!b.think) {
          b.think = { kind: 'think', key: key(e), text: '', streaming: true };
          addThought(b.items, b.think);
        }
        b.think.text += e.text ?? '';
        break;
      }
      case 'thinking': {
        const b = boxOf(e);
        if (b.think) b.think.text = e.text ?? '';
        else
          addThought(b.items, {
            kind: 'think',
            key: key(e),
            text: e.text ?? '',
            streaming: false,
          });
        endThink(b);
        break;
      }
      case 'text_delta': {
        const b = boxOf(e);
        endThink(b);
        if (!b.live) {
          b.live = { kind: 'say', key: key(e), text: '', streaming: true };
          b.items.push(b.live);
        }
        b.live.text += e.text ?? '';
        break;
      }
      case 'assistant_text': {
        const b = boxOf(e);
        endThink(b);
        if (b.live) {
          b.live.text = e.text ?? '';
          b.live.streaming = false;
          if (e.asked?.length) b.live.asked = e.asked;
        } else {
          b.items.push({
            kind: 'say',
            key: key(e),
            text: e.text ?? '',
            streaming: false,
            ...(e.asked?.length ? { asked: e.asked } : {}),
          });
        }
        b.live = null;
        break;
      }
      case 'tool_call': {
        const b = boxOf(e);
        b.live = null;
        endThink(b);
        const id = e.tool_use_id ?? '';
        const tool = e.tool ?? '';
        const input = e.input ?? {};
        if (agentTools.has(tool)) {
          const card: AgentCard = {
            kind: 'agent',
            key: key(e),
            id,
            tool,
            description: String(input.description ?? ''),
            prompt: String(input.prompt ?? ''),
            state: 'running',
            steps: 0,
            items: [],
          };
          b.items.push(card);
          if (id) {
            boxes.set(id, { items: card.items, live: null, think: null });
            calls.set(id, card);
            runs.set(id, {
              parent: e.parent_tool_use_id,
              ended: false,
              ts: e.ts,
            });
          }
        } else {
          const step: Step = {
            kind: 'tool',
            key: key(e),
            id,
            tool,
            input,
            state: 'running',
          };
          addStep(b.items, step);
          if (id) {
            calls.set(id, step);
            runs.set(id, {
              parent: e.parent_tool_use_id,
              ended: false,
              ts: e.ts,
            });
          }
        }
        const owner = e.parent_tool_use_id
          ? calls.get(e.parent_tool_use_id)
          : undefined;
        if (owner?.kind === 'agent') owner.steps++;
        break;
      }
      case 'tool_result': {
        const c = e.tool_use_id ? calls.get(e.tool_use_id) : undefined;
        if (!c) break;
        // Claude runs a sub-agent as a task of its own: the Agent call answers at once with a receipt from
        // launching it, and what the sub-agent found arrives with task_finished.
        if (
          c.kind === 'agent' &&
          !e.is_error &&
          e.tool_use_id &&
          runs.get(e.tool_use_id)?.task
        )
          break;
        c.result = e.text ?? '';
        c.isError = e.is_error;
        const made = c.tool === startTaskTool && handedOut(c.result);
        if (made) handed.push(made);
        const waits = c.tool === startTaskTool && linedUp(c.result);
        if (waits) {
          // Written again, it is still one thing in one place.
          if (!handed.includes(waits.id)) handed.push(waits.id);
          lined.set(waits.id, { title: waits.title });
        }
        if (c.kind === 'tool' && e.attachments?.length)
          c.attachments = e.attachments;
        break;
      }
      case 'task_started': {
        const c = calls.get(e.tool_use_id ?? '');
        const r = runs.get(e.tool_use_id ?? '');
        if (!c || !r) break;
        r.task = true;
        if (e.agent_task_id) c.taskId = e.agent_task_id;
        if (e.background) r.background = true;
        // The receipt can arrive before or after task_started.
        if (c.kind === 'agent' && !c.isError) delete c.result;
        break;
      }
      case 'task_finished': {
        const r = runs.get(e.tool_use_id ?? '');
        if (r && e.step_status) r.finished = e.step_status;
        const c = e.tool_use_id ? calls.get(e.tool_use_id) : undefined;
        if (c?.kind === 'agent' && e.text) c.result = e.text;
        break;
      }
      case 'permission_request':
        if (e.request_id && e.tool_use_id)
          toolOfRequest.set(e.request_id, e.tool_use_id);
        break;
      case 'permission_resolved': {
        if (!e.request_id) break;
        const c = calls.get(toolOfRequest.get(e.request_id) ?? '');
        if (!c) break;
        if (c.kind === 'tool' && e.answers) c.answers = e.answers;
        if (e.decision !== 'deny') break;
        c.denied = denyText(e);
        if (c.kind !== 'tool') break;
        c.deniedBy = e.reason;
        if (e.reason === 'user' && e.text) c.note = e.text;
        break;
      }
      case 'turn_done':
        if (!e.parent_tool_use_id) turns++;
        endTurn(e);
        break;
      case 'forked':
        main.items.push({
          kind: 'note',
          key: key(e),
          text: forkedNote(e, turns),
        });
        break;
      case 'rewound':
        endTurn(e);
        main.items.push({
          kind: 'rewound',
          key: key(e),
          text: rewoundText(e),
          conversation: !!e.rewind?.conversation,
        });
        break;
      case 'answer':
        if (e.from?.length) main.items.push(answerItem(e, e.from[0]));
        break;
      case 'notice': {
        const item = noticeItem(e, switches);
        if (item) main.items.push(item);
        if (itsTurn({ text: e.text, from: e.from?.[0] }))
          for (const x of lined.values())
            if (!x.task && x.title === e.from?.[0].title)
              x.task = e.from[0].task_id;
        break;
      }
      case 'memory_saved':
        noteMemory(main.items, e);
        break;
      case 'settled':
        if (e.settled) taken.push(e.settled);
        break;
      case 'work':
        if (e.work)
          main.items.push({ kind: 'work', key: key(e), note: e.work });
        break;
      case 'legacy_memory':
        main.items.push({ kind: 'legacy', key: key(e), text: e.text ?? '' });
        break;
      case 'error':
        main.items.push({ kind: 'error', key: key(e), text: e.text ?? '' });
        break;
      case 'status':
        if (e.status === 'interrupted') {
          endTurn(e);
          main.items.push({
            kind: 'note',
            key: key(e),
            text: interruptedText(e),
          });
        } else if (e.status === 'error') endTurn(e);
        break;
    }
  }
  // Parents come before their children in the map, so a sub-agent's state is known for its steps.
  const shielded = new Set<string>();
  for (const [id, c] of calls) {
    const r = runs.get(id)!;
    const parent = r.parent ? calls.get(r.parent) : undefined;
    c.state = runState(
      c,
      r,
      parent?.state,
      !!r.parent && shielded.has(r.parent),
    );
    if (c.state === 'background' || (r.parent && shielded.has(r.parent)))
      shielded.add(id);
    if (r.background) {
      c.background = true;
      c.startedAt = r.ts;
    }
  }
  return main.items;
}

type Run = {
  parent?: string;
  // Its turn ended, or the process stopped, while it had no result.
  ended: boolean;
  ts: string;
  background?: boolean;
  finished?: StepStatus;
  // Claude announced this call as a task of its own (task_started).
  task?: boolean;
};

const finishedState: Record<StepStatus, RunState> = {
  completed: 'done',
  failed: 'error',
  stopped: 'stopped',
};

// runState: a task's own ending wins; a background result only says it was moved there; steps
// inside a sub-agent that runs in the background outlive the turn that started it.
function runState(
  c: Step | AgentCard,
  r: Run,
  parent: RunState | undefined,
  inBackground: boolean,
): RunState {
  if (r.finished) return finishedState[r.finished];
  if (r.background) return 'background';
  if (c.result !== undefined) return c.isError ? 'error' : 'done';
  if (c.denied) return 'done';
  if (parent && parent !== 'running' && parent !== 'background')
    return 'stopped';
  if (r.ended && !inBackground) return 'stopped';
  return 'running';
}

// thinkingIn says the agent is thinking in this block right now, on its own or among its steps.
export function thinkingIn(b: Block | undefined): boolean {
  const last = b?.kind === 'steps' ? b.rows[b.rows.length - 1] : b;
  return last?.kind === 'think' && last.streaming;
}

// atRow says the newest block has a row for what the agent does right now: a thought or a step.
export const atRow = (b: Block | undefined): boolean =>
  thinkingIn(b) ||
  (b?.kind === 'steps' && b.steps.some((s) => s.state === 'running'));

// awaitingReply: the agent is working on its answer and nothing on screen shows it yet: no reply
// or thought streaming, no step, sub-agent or init script running, no request waiting for the user. waits is whether it
// does nothing but wait for a command, below which something was said to it.
export function awaitingReply(
  items: Block[],
  status: Task['status'],
  waits = false,
): boolean {
  if (status !== 'running' || waits) return false;
  const last = items[items.length - 1];
  switch (last?.kind) {
    case 'say':
      return !last.streaming;
    case 'think':
    case 'steps':
      return !atRow(last);
    case 'agent':
    case 'init':
      return last.state !== 'running';
    default:
      return true;
  }
}

// isLive says a step or sub-agent is still running, in the foreground or the background.
export const isLive = (s: RunState) => s === 'running' || s === 'background';

// runText is the status a step or sub-agent card shows.
export function runText(s: RunState): string {
  switch (s) {
    case 'running':
      return '运行中';
    case 'background':
      return '后台运行中';
    case 'done':
      return '已完成';
    case 'error':
      return '出错';
    case 'stopped':
      return '已终止';
  }
}

const stepKinds: [(tool: string) => boolean, (n: number) => string][] = [
  [(t) => t === 'Bash', (n) => `运行了 ${n} 条命令`],
  [(t) => t === 'Read' || t === 'NotebookRead', (n) => `读取 ${n} 个文件`],
  [(t) => ['Glob', 'Grep', 'LS'].includes(t), (n) => `搜索 ${n} 次`],
  [
    (t) => ['Edit', 'MultiEdit', 'NotebookEdit'].includes(t),
    (n) => `编辑 ${n} 处`,
  ],
  [(t) => t === 'Write', (n) => `写入 ${n} 个文件`],
  [(t) => t === 'WebFetch' || t === 'WebSearch', (n) => `访问 ${n} 次网页`],
  [(t) => t === 'Skill', (n) => `使用 ${n} 个技能`],
  [(t) => t === startTaskTool, (n) => `派出 ${n} 件事`],
  [(t) => t === createProjectTool, (n) => `新建项目 ${n} 次`],
  [isHubTool, (n) => `和其他任务沟通 ${n} 次`],
];

// stepsSummary counts steps by kind, and the thoughts between them.
export function stepsSummary(steps: Step[], thoughts = 0): string {
  const counts = stepKinds.map(() => 0);
  let other = 0;
  let denied = 0;
  for (const s of steps) {
    const i = stepKinds.findIndex(([match]) => match(s.tool));
    if (i >= 0) counts[i]++;
    else other++;
    if (s.denied) denied++;
  }
  const parts = stepKinds
    .map(([, say], i) => (counts[i] ? say(counts[i]) : ''))
    .filter(Boolean);
  if (other) parts.push(`其他 ${other} 步`);
  if (thoughts) parts.push(`思考 ${thoughts} 次`);
  if (denied) parts.push(`${denied} 步被拒绝`);
  return parts.join('，');
}

// rowState is what the circle in front of a step or thought says.
export function rowState(r: Step | ThinkBlock): 'live' | 'error' | 'over' {
  if (r.kind === 'think') return r.streaming ? 'live' : 'over';
  if (isLive(r.state)) return 'live';
  return r.state === 'error' ? 'error' : 'over';
}

// thoughtLine is what a thought opens with, short enough to go beside its name.
export function thoughtLine(text: string): string {
  const line =
    text
      .split('\n')
      .map((l) => l.replace(/^[\s#>*-]+|[*`]+/g, '').trim())
      .find((l) => l !== '') ?? '';
  const end = line.search(/[。！？]|[.!?](\s|$)/);
  return end > 0 ? line.slice(0, end) : line;
}

// loneStep is the only step of a group, unless the agent is thinking after it.
export const loneStep = (g: StepGroup): Step | null =>
  g.steps.length === 1 && !thinkingIn(g) ? g.steps[0] : null;

// groupLine is the one line a folded group shows: what the agent is doing in it now, else what it did. A single step
// says more than its count; what it came to and the thinking around it are shown beside it (loneStep).
export function groupLine(g: StepGroup, workdir: string): string {
  if (thinkingIn(g)) return '思考中';
  const last = g.rows[g.rows.length - 1];
  const now =
    last.kind === 'tool' && last.state === 'running' ? last : loneStep(g);
  if (now) return toolLabel(now.tool, now.input, workdir);
  return stepsSummary(g.steps, g.rows.length - g.steps.length);
}

// Events that are not output of the turn, so they leave a retry notice standing.
const notOutput = new Set<Event['type']>([
  'queue',
  'title',
  'model',
  'plan_mode',
  'raw',
]);

// retryNotice says the agent is retrying a failed model request: the newest api_retry, until the
// turn's next output or its end (decision 0085); '' when there is nothing to say.
export function retryNotice(events: Event[], status: TaskStatus): string {
  if (status !== 'running') return '';
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.type === 'api_retry') {
      const n = e.retry_attempt ?? 0;
      const count = e.retry_max ? `${n}/${e.retry_max}` : `${n}`;
      return `模型服务暂时出错（${retryReason(e.http_status)}），正在第 ${count} 次重试…`;
    }
    if (!notOutput.has(e.type)) return '';
  }
  return '';
}

// retryReason puts an HTTP status in plain words; the agent's own error text is never shown (decision 0085).
function retryReason(status?: number): string {
  if (!status) return '连不上模型服务';
  const say =
    status === 429
      ? '请求太频繁'
      : status === 529
        ? '模型服务太忙'
        : status === 408
          ? '请求超时'
          : status === 401 || status === 403
            ? '密钥或登录被拒绝'
            : status >= 500
              ? '模型服务出错'
              : '';
  return say ? `${say}，${status}` : `状态码 ${status}`;
}

export type Queue = { items: QueuedMessage[]; paused: boolean };

// queueOf is the task's message queue as of its newest queue event.
export function queueOf(events: Event[]): Queue {
  for (let i = events.length - 1; i >= 0; i--) {
    const e = events[i];
    if (e.type === 'queue')
      return { items: e.queue ?? [], paused: !!e.queue_paused };
  }
  return { items: [], paused: false };
}

// pendingRequests are permission requests still waiting for an answer, oldest first. riftd also logs the ones it is
// about to settle itself; the task does not wait for those, and showing them would flash a card (decision 0134).
export function pendingRequests(events: Event[]): Event[] {
  const open = new Map<string, Event>();
  let waiting = false;
  for (const e of events) {
    if (e.type === 'status') waiting = e.status === 'waiting';
    if (e.type === 'permission_request' && e.request_id && !e.auto)
      open.set(e.request_id, e);
    if (e.type === 'permission_resolved' && e.request_id)
      open.delete(e.request_id);
  }
  return waiting ? [...open.values()] : [];
}

export type DiffLine = { sign: '+' | '-' | ' '; text: string };

const editTools = new Set(['Edit', 'MultiEdit', 'Write', 'NotebookEdit']);

// editDiff is what an edit tool call changes, as removed then added lines; null for other tools.
export function editDiff(
  tool: string,
  input: Record<string, unknown>,
): DiffLine[] | null {
  if (!editTools.has(tool)) return null;
  const lines: DiffLine[] = [];
  const add = (sign: '+' | '-', text: unknown) => {
    for (const line of String(text ?? '').split('\n'))
      lines.push({ sign, text: line });
  };
  if (tool === 'Write') add('+', input.content);
  else if (tool === 'MultiEdit' && Array.isArray(input.edits)) {
    for (const ed of input.edits as Record<string, unknown>[]) {
      add('-', ed.old_string);
      add('+', ed.new_string);
    }
  } else if (tool === 'NotebookEdit') add('+', input.new_source);
  else {
    add('-', input.old_string);
    add('+', input.new_string);
  }
  return lines;
}

export function relative(p: string, workdir: string): string {
  const base = workdir.endsWith('/') ? workdir : workdir + '/';
  return p.startsWith(base) ? p.slice(base.length) : p;
}

// sendImageTool is riftd's own tool for showing the user an image (decision 0066).
export const sendImageTool = 'mcp__rift__send_image';
// viewImageTool is the one for looking at an image another task handed over (decision 0225).
const viewImageTool = 'mcp__rift__view_image';

// toolLabel is the one-line description of a tool call in the conversation.
export function toolLabel(
  tool: string,
  input: Record<string, unknown>,
  workdir: string,
): string {
  const s = (k: string) => String(input[k] ?? '');
  const own = memoryToolLabel(tool) ?? hubToolLabel(tool);
  if (own) return own;
  switch (tool) {
    case 'Bash':
      return `运行 ${s('command').split('\n')[0]}`;
    case 'Read':
    case 'NotebookRead':
      return `读取 ${relative(s('file_path') || s('notebook_path'), workdir)}`;
    case 'Write':
      return `写入 ${relative(s('file_path'), workdir)}`;
    case 'Edit':
    case 'MultiEdit':
    case 'NotebookEdit':
      return `编辑 ${relative(s('file_path') || s('notebook_path'), workdir)}`;
    case 'Glob':
    case 'Grep':
      return `搜索 ${s('pattern')}`;
    case 'LS':
      return `列出 ${relative(s('path'), workdir) || '工作目录'}`;
    case 'WebFetch':
      return `打开网页 ${s('url')}`;
    case 'WebSearch':
      return `搜索网页 ${s('query')}`;
    case 'Skill':
      return `使用技能 ${s('skill')}`;
    case viewImageTool:
      return '查看图片';
    case sendImageTool:
      return `发送图片 ${relative(s('path'), workdir)}`;
    case requestEnvTool:
      return `申请环境变量 ${s('name')}`;
    case listEnvTool:
      return '查看有哪些环境变量';
    case askTool:
      return '提问';
    case planTool:
      return '计划';
    case enterPlanTool:
      return '进入计划模式';
    case 'Agent':
    case 'Task':
      return `子 agent · ${s('description')}`;
    default: {
      const arg = mainArgs
        .map((k) => input[k])
        .find((v): v is string => typeof v === 'string' && v !== '');
      if (!arg) return tool;
      const line = arg.split('\n')[0];
      return `${tool} ${line.length > 60 ? line.slice(0, 60) + '…' : line}`;
    }
  }
}

// mainArgs are the input fields that best describe an unknown tool call, in order of preference.
const mainArgs = [
  'description',
  'command',
  'query',
  'path',
  'file_path',
  'url',
  'pattern',
  'prompt',
];

// riftApiTool marks a request riftd makes itself: a command of the agent calls riftd's own interface.
export const riftApiTool = 'rift_api';

// riftApiDetail says what such a call would do: in words first, then the exact address and what it is about.
function riftApiDetail(input: Record<string, unknown>): string {
  const said = (k: string) => (typeof input[k] === 'string' ? input[k] : '');
  const fields = Array.isArray(input.fields) ? input.fields.map(String) : [];
  return [
    said('what') + (said('device') && `（设备：${said('device')}）`),
    `${said('method')} ${said('path')}`,
    said('workdir') && `项目：${said('workdir')}`,
    said('permission_mode') && `权限档位：${said('permission_mode')}`,
    said('text') || (fields.length > 0 && `涉及：${fields.join('、')}`),
  ]
    .filter(Boolean)
    .join('\n');
}

// permissionTitle is the heading of the approval card.
export function permissionTitle(
  tool: string,
  input: Record<string, unknown> = {},
): string {
  if (betweenBosses(tool) && typeof input.to === 'string')
    return tool === askBossTool
      ? `想请${input.to}帮忙`
      : `想把结果发回给${input.to}`;
  switch (tool) {
    case 'Bash':
      return '想执行命令';
    case 'Write':
    case 'Edit':
    case 'MultiEdit':
    case 'NotebookEdit':
      return '想修改文件';
    case 'Read':
    case 'NotebookRead':
    case 'Glob':
    case 'Grep':
    case 'LS':
      return '想读取文件';
    case requestEnvTool:
      return 'Agent 需要一个环境变量';
    case 'WebFetch':
    case 'WebSearch':
      return '想访问网络';
    case riftApiTool:
      return '想直接操作 Rift';
    default:
      return hubToolAsks(tool) ?? `想使用 ${tool}`;
  }
}

// answerInTask is the button that leads to the task's page for a request a list cannot answer: questions and plans need
// their whole card, and so do variables, for the user to see which are used, saved or replaced. '' when it can.
export function answerInTask(ask: Event | undefined): string {
  if (ask?.tool === askTool) return '去回答';
  if (ask?.tool === planTool) return '去确认';
  // What goes from one boss to another is to be read whole, with where it gets to; so is what a new project is.
  return betweenBosses(ask?.tool) ||
    ask?.limit_of ||
    ask?.tool === createProjectTool ||
    asksForEnvVar(ask) ||
    ask?.env_vars?.length ||
    ask?.env_saves?.length
    ? '去看看'
    : '';
}

// askText is what a task waits for, in a few words; without the request it is not known yet.
export function askText(ask: Event | undefined): string {
  if (!ask?.tool) return '等你处理';
  switch (ask.tool) {
    case askTool:
      return '有问题想问你';
    case planTool:
      return '计划写好了，等你确认';
    case enterPlanTool:
      return '想先出计划';
    default:
      return permissionTitle(ask.tool, ask.input);
  }
}

// requestField names what the approval card shows for a tool.
export function requestField(tool: string): string {
  if (tool === 'Bash') return '命令';
  if (
    editTools.has(tool) ||
    ['Read', 'NotebookRead', 'Glob', 'Grep', 'LS'].includes(tool)
  )
    return '文件';
  if (tool === 'WebFetch' || tool === 'WebSearch') return '网址';
  if (tool === riftApiTool) return '操作';
  if (isHubTool(tool)) return '内容';
  return '参数';
}

// requestDetail is the command, path or address a permission request is about.
export function requestDetail(ev: Event, workdir: string): string {
  const input = ev.input ?? {};
  if (ev.tool === 'Bash') return String(input.command ?? '');
  if (ev.tool === riftApiTool) return riftApiDetail(input);
  if (ev.new_project) return planText(ev.new_project);
  if (ev.tool && isHubTool(ev.tool)) return hubDetail(ev.tool, input);
  const p = input.file_path ?? input.notebook_path ?? input.path;
  if (typeof p === 'string') return relative(p, workdir);
  if (asksForEnvVar(ev))
    return [input.name, input.note].filter(Boolean).map(String).join('：');
  if (typeof input.url === 'string') return input.url;
  return JSON.stringify(input, null, 2);
}

// resolvedText explains an answer that came too late because the request was already settled.
export function resolvedText(r: PermissionDecisionResponse): string {
  const verb = r.decision === 'allow' ? '批准' : '拒绝';
  switch (r.reason) {
    case 'auto':
      return `这个请求已经自动${verb}了`;
    case 'interrupt':
      return '任务已中断，这个请求已作废';
    case 'expired':
      return '这个请求已经过期作废了';
    case 'cancelled':
      return 'Agent 撤回了这个请求';
    default:
      return `这个请求已经在别处${verb}了`;
  }
}
