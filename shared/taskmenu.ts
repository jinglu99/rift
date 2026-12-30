import { archiveBlocker } from './archive';
import { endedText, placeOf, type Thing } from './board';
import { deleteBlocker } from './deletion';
import { type Ended, isEnded } from './ended';
import type { DeviceTask } from './state';

export type TaskAction =
  // Ends what it did on the board without waiting for the check, or takes that back (decision 0273).
  | 'end'
  | 'unend'
  | 'read'
  | 'pin'
  | 'unpin'
  | 'rename'
  | 'archive'
  | 'unarchive'
  | 'delete';
// off is why it cannot be done now, and note what comes of it.
export type TaskChoice = {
  act: TaskAction;
  label: string;
  off?: string;
  note?: string;
};

// endingOf is which of the two there is for a task, by what the board has about it.
export const endingOf = (
  t: Thing | undefined,
  ended: Ended,
): 'end' | 'unend' | undefined =>
  !t
    ? undefined
    : placeOf(t) === 'finished'
      ? 'end'
      : isEnded(ended, t)
        ? 'unend'
        : undefined;

// taskChoices is what can be done with a task, in the order every client offers it.
export function taskChoices(
  t: DeviceTask,
  me: string,
  online: boolean,
  // How many of its answers the user has not read.
  unread = 0,
  ending?: 'end' | 'unend',
): TaskChoice[] {
  const off = online ? undefined : '设备离线';
  const mine = !t.created_by || t.created_by === me;
  const out: TaskChoice[] = [];
  if (ending === 'end')
    out.push({ act: 'end', label: '结束', off, note: endedText.menu });
  if (ending === 'unend') out.push({ act: 'unend', label: '撤回结束', off });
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
