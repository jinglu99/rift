import type { DeviceTask } from './state';
import { dirName } from './state';
import { sortProjects } from './projects';
import type { Project, Task } from './types';

// The project picker's value for "对话"; project values are absolute paths, so it never collides.
export const CHAT = 'chat:';

export type ChatRow<T extends DeviceTask = DeviceTask> = T & {
  deviceName: string;
};

export type ChatGroup<T extends DeviceTask = DeviceTask> = {
  key: string;
  name: string;
  tasks: ChatRow<T>[];
  waiting: number;
};

// Chats from every device in one group, newest first; null when there are none.
export function chatGroup<T extends DeviceTask>(
  tasks: T[],
  deviceName: (device: string) => string,
): ChatGroup<T> | null {
  const rows = tasks
    .filter((t) => t.chat)
    .sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))
    .map((t) => ({ ...t, deviceName: deviceName(t.device) }));
  if (rows.length === 0) return null;
  return {
    key: 'chats',
    name: '对话',
    tasks: rows,
    waiting: rows.filter((t) => t.status === 'waiting').length,
  };
}

// The new-task picker follows the device's latest new task: a chat, or the most recently used project.
export function defaultPick(
  tasks: DeviceTask[],
  device: string,
  projects: Project[],
): string {
  const recent = sortProjects(projects)[0];
  if (!recent) return CHAT;
  const lastChat = Math.max(
    0,
    ...tasks
      .filter((t) => t.chat && t.device === device)
      .map((t) => Date.parse(t.created_at)),
  );
  const lastProject = recent.last_used_at ? Date.parse(recent.last_used_at) : 0;
  return lastChat > lastProject ? CHAT : recent.path;
}

// users is what chatFolderUsers says: riftd keeps the folder for them (a chat's forks share it).
export function chatArchivePrompt(folder: string, users = ''): string {
  if (users)
    return `还有 ${users}在用这个文件夹（${folder}），文件夹会保留。归档后只能查看聊天记录，不能再发消息。`;
  return `归档会删除这个对话的文件夹（${folder}），Agent 做出来的文件会一起删掉。归档后只能查看聊天记录，不能再发消息。`;
}

// Who else needs a chat's folder, such as "2 个对话和 1 个任务", or ''. riftd decides by the same rule (chatFolderUsers)
// but also follows links.
export function chatFolderUsers(tasks: DeviceTask[], chat: DeviceTask): string {
  const inside = (dir = '') =>
    dir.startsWith(chat.workdir) &&
    /^$|^[\\/]/.test(dir.slice(chat.workdir.length));
  let chats = 0;
  let others = 0;
  for (const t of tasks) {
    if (t.archived || t.device !== chat.device || t.id === chat.id) continue;
    if (t.chat) chats += Number(t.workdir === chat.workdir);
    else others += Number(inside(t.workdir) || inside(t.worktree_of));
  }
  return [chats && `${chats} 个对话`, others && `${others} 个任务`]
    .filter(Boolean)
    .join('和 ');
}

// riftd refuses messages to an archived chat and never unarchives one (decision 0070).
export function chatReadOnly(t: Task): boolean {
  return Boolean(t.chat && t.archived);
}

export const chatReadOnlyNote = '这个对话已归档，文件夹已删除，只能查看';

// Where a task lives, as search results show it: "对话 · 设备" or "设备 · 项目".
export function taskPlace(
  t: DeviceTask,
  deviceName: (device: string) => string,
  projectName?: (device: string, workdir: string) => string | undefined,
): string {
  if (t.chat) return `对话 · ${deviceName(t.device)}`;
  return `${deviceName(t.device)} · ${projectName?.(t.device, t.workdir) ?? dirName(t.workdir)}`;
}
