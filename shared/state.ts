import type { Connection, DeviceNotice } from './notice';
import type { Event, PermissionDecisionResponse, Task } from './types';

// A task as the desktop sees it: which device runs it ('' is this one) and its key across devices.
export type DeviceTask = Task & { device: string; key: string };

export function taskKey(device: string, id: string): string {
  return device ? `${device}/${id}` : id;
}

export type State = {
  connection: Connection;
  everConnected: boolean;
  tasks: Record<string, DeviceTask>;
  events: Record<string, Event[]>;
};

export const initialState: State = {
  connection: 'connecting',
  everConnected: false,
  tasks: {},
  events: {},
};

export type Action =
  | { type: 'notice'; notice: DeviceNotice }
  | { type: 'connection'; connection: Connection };

export function reduce(s: State, a: Action): State {
  if (a.type === 'connection') {
    return {
      ...s,
      connection: a.connection,
      everConnected: s.everConnected || a.connection === 'up',
    };
  }
  const n = a.notice;
  if (n.kind === 'task') {
    const key = taskKey(n.device, n.task.id);
    const old = s.tasks[key];
    // A snapshot replayed after a reconnect may be older than one already applied.
    if (old && old.last_seq > n.task.last_seq) return s;
    return {
      ...s,
      tasks: { ...s.tasks, [key]: { ...n.task, device: n.device, key } },
    };
  }
  const ev = n.event;
  const key = taskKey(n.device, ev.task_id);
  const list = s.events[key] ?? [];
  if (list.length > 0 && list[list.length - 1].seq >= ev.seq) return s;
  return { ...s, events: { ...s.events, [key]: [...list, ev] } };
}

export type DirGroup<T extends DeviceTask = DeviceTask> = {
  key: string;
  workdir: string;
  name: string;
  tasks: T[];
  waiting: number;
};

export type DeviceGroup<T extends DeviceTask = DeviceTask> = {
  key: string;
  device: string;
  name: string;
  dirs: DirGroup<T>[];
  waiting: number;
};

// Last path segment, so the list shows "rift" for "/Users/me/rift"; Windows paths too.
export function dirName(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, '');
  if (!trimmed) return path ? path[0] : '未知目录';
  return trimmed.split(/[\\/]/).pop() || trimmed;
}

const time = (t: Task) => Date.parse(t.updated_at);
const waitingIn = (tasks: Task[]) =>
  tasks.filter((t) => t.status === 'waiting').length;

// Tasks grouped by device, then working directory. This device ('') comes first, then devices in
// the given order; devices missing from it still show, by name. Newest directories and tasks first.
export function groupTasks<T extends DeviceTask>(
  tasks: T[],
  order: string[],
  deviceName: (device: string) => string,
): DeviceGroup<T>[] {
  const byDevice = new Map<string, Map<string, T[]>>();
  for (const t of tasks) {
    let dirs = byDevice.get(t.device);
    if (!dirs) byDevice.set(t.device, (dirs = new Map()));
    const list = dirs.get(t.workdir);
    if (list) list.push(t);
    else dirs.set(t.workdir, [t]);
  }
  const rank = (d: string) => {
    if (d === '') return -1;
    const i = order.indexOf(d);
    return i < 0 ? order.length : i;
  };
  const groups = [...byDevice].map(([device, dirMap]): DeviceGroup<T> => {
    const dirs = [...dirMap]
      .map(([workdir, list]): DirGroup<T> => {
        const sorted = [...list].sort((a, b) => time(b) - time(a));
        return {
          key: `dir:${device}:${workdir}`,
          workdir,
          name: dirName(workdir),
          tasks: sorted,
          waiting: waitingIn(sorted),
        };
      })
      .sort(
        (a, b) =>
          time(b.tasks[0]) - time(a.tasks[0]) ||
          a.workdir.localeCompare(b.workdir),
      );
    return {
      key: `dev:${device}`,
      device,
      name: deviceName(device),
      dirs,
      waiting: dirs.reduce((n, d) => n + d.waiting, 0),
    };
  });
  return groups.sort(
    (a, b) =>
      rank(a.device) - rank(b.device) ||
      a.name.localeCompare(b.name) ||
      a.device.localeCompare(b.device),
  );
}

export type FeedItem =
  | { kind: 'user'; key: string; text: string }
  | { kind: 'say'; key: string; text: string; streaming: boolean }
  | {
      kind: 'tool';
      key: string;
      tool: string;
      input: Record<string, unknown>;
      result?: string;
      isError?: boolean;
      denied?: string;
    }
  | { kind: 'error'; key: string; text: string }
  | { kind: 'note'; key: string; text: string };

// feed turns the event log into what the conversation pane shows. Streaming deltas build a
// provisional reply that the final assistant_text replaces, so replay and live look the same.
export function feed(events: Event[]): FeedItem[] {
  const items: FeedItem[] = [];
  const tools = new Map<string, Extract<FeedItem, { kind: 'tool' }>>();
  const toolOfRequest = new Map<string, string>();
  let live: Extract<FeedItem, { kind: 'say' }> | null = null;
  const key = (e: Event) => `${e.seq}`;
  for (const e of events) {
    switch (e.type) {
      case 'user_message':
        live = null;
        items.push({ kind: 'user', key: key(e), text: e.text ?? '' });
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
        } else {
          items.push({
            kind: 'say',
            key: key(e),
            text: e.text ?? '',
            streaming: false,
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
        if (live) live.streaming = false;
        live = null;
        break;
      case 'error':
        items.push({ kind: 'error', key: key(e), text: e.text ?? '' });
        break;
      case 'status':
        if (e.status === 'interrupted') {
          items.push({
            kind: 'note',
            key: key(e),
            text: e.text ? `已中断：${e.text}` : '已中断',
          });
        }
        break;
    }
  }
  return items;
}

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

// pendingRequests are permission requests still waiting for an answer, oldest first.
export function pendingRequests(events: Event[]): Event[] {
  const open = new Map<string, Event>();
  for (const e of events) {
    if (e.type === 'permission_request' && e.request_id)
      open.set(e.request_id, e);
    if (e.type === 'permission_resolved' && e.request_id)
      open.delete(e.request_id);
  }
  return [...open.values()];
}

export type Change = {
  path: string;
  added: number;
  removed: number;
  lines: DiffLine[];
};
export type DiffLine = { sign: '+' | '-' | ' '; text: string };

const editTools = new Set(['Edit', 'MultiEdit', 'Write', 'NotebookEdit']);

// changes lists files the agent edited or wrote, from tool calls that were not denied.
export function changes(events: Event[], workdir: string): Change[] {
  const denied = new Set<string>();
  const reqTool = new Map<string, string>();
  for (const e of events) {
    if (e.type === 'permission_request' && e.request_id && e.tool_use_id)
      reqTool.set(e.request_id, e.tool_use_id);
    if (
      e.type === 'permission_resolved' &&
      e.decision === 'deny' &&
      e.request_id
    )
      denied.add(reqTool.get(e.request_id) ?? '');
  }
  const byPath = new Map<string, Change>();
  for (const e of events) {
    if (
      e.type !== 'tool_call' ||
      !editTools.has(e.tool ?? '') ||
      denied.has(e.tool_use_id ?? '')
    )
      continue;
    const input = e.input ?? {};
    const p = String(input.file_path ?? input.notebook_path ?? '');
    if (!p) continue;
    const lines = editDiff(e.tool ?? '', input) ?? [];
    const c = byPath.get(p) ?? {
      path: relative(p, workdir),
      added: 0,
      removed: 0,
      lines: [],
    };
    byPath.set(p, c);
    for (const l of lines) {
      c.lines.push(l);
      if (l.sign === '+') c.added++;
      else c.removed++;
    }
  }
  return [...byPath.values()];
}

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

// toolLabel is the one-line description of a tool call in the conversation.
export function toolLabel(
  tool: string,
  input: Record<string, unknown>,
  workdir: string,
): string {
  const s = (k: string) => String(input[k] ?? '');
  switch (tool) {
    case 'Bash':
      return `运行 ${s('command')}`;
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
    default:
      return tool;
  }
}

// permissionTitle is the heading of the approval card.
export function permissionTitle(tool: string): string {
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
    case 'WebFetch':
    case 'WebSearch':
      return '想访问网络';
    default:
      return `想使用 ${tool}`;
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
  return '参数';
}

// requestDetail is the command, path or address a permission request is about.
export function requestDetail(ev: Event, workdir: string): string {
  const input = ev.input ?? {};
  if (ev.tool === 'Bash') return String(input.command ?? '');
  const p = input.file_path ?? input.notebook_path ?? input.path;
  if (typeof p === 'string') return relative(p, workdir);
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
