import { archiveBlocker } from './archive';
import { deleteBlocker } from './deletion';
import type { DeviceTask } from './state';

export type TaskAction =
  | 'read'
  | 'pin'
  | 'unpin'
  | 'rename'
  | 'archive'
  | 'unarchive'
  | 'delete';
// off is why it cannot be done now.
export type TaskChoice = { act: TaskAction; label: string; off?: string };

// taskChoices is what can be done with a task, in the order every client offers it.
export function taskChoices(
  t: DeviceTask,
  me: string,
  online: boolean,
  // How many of its answers the user has not read.
  unread = 0,
): TaskChoice[] {
  const off = online ? undefined : '设备离线';
  const mine = !t.created_by || t.created_by === me;
  const out: TaskChoice[] = [];
  if (unread > 0) out.push({ act: 'read', label: '标为看过' });
  // The archive shows nothing on top, so there is nothing to pin there.
  if (mine && !t.archived)
    out.push(
      t.pinned_at
        ? { act: 'unpin', label: '取消置顶', off }
        : { act: 'pin', label: '置顶', off },
    );
  out.push({ act: 'rename', label: '重命名', off });
  // A boss keeps its place; another one can take over.
  if (!t.archived && t.role !== 'boss')
    out.push({
      act: 'archive',
      label: '归档',
      off: archiveBlocker(t, me, online),
    });
  // An archived chat has lost its folder.
  else if (t.archived && !t.chat)
    out.push({ act: 'unarchive', label: '取消归档', off });
  out.push({ act: 'delete', label: '删除', off: deleteBlocker(t, me, online) });
  return out;
}
