import { archiveBlocker } from '../../shared/archive';
import { deleteBlocker } from '../../shared/deletion';
import type { DeviceTask } from '../../shared/state';
import type { MenuEntry } from './Menu';

export type TaskAction = 'pin' | 'unpin' | 'archive' | 'unarchive' | 'delete';

// taskMenu is what can be done with a task, the same in the sidebar and on its page.
export function taskMenu(
  t: DeviceTask,
  p: {
    me: string;
    online: boolean;
    onRename: () => void;
    onAct: (a: TaskAction) => void;
  },
): MenuEntry[] {
  const mine = !t.created_by || t.created_by === p.me;
  const off = !p.online;
  const items: MenuEntry[] = [];
  if (off) items.push({ note: '设备离线，现在不能操作' });
  // The archive shows nothing on top, so there is nothing to pin there.
  if (mine && !t.archived)
    items.push(
      t.pinned_at
        ? {
            label: '取消置顶',
            icon: 'pin-off',
            disabled: off,
            onPick: () => p.onAct('unpin'),
          }
        : {
            label: '置顶',
            icon: 'pin',
            disabled: off,
            onPick: () => p.onAct('pin'),
          },
    );
  items.push({
    label: '重命名',
    icon: 'pen',
    disabled: off,
    onPick: p.onRename,
  });
  if (!t.archived) {
    const why = archiveBlocker(t, p.me, p.online);
    items.push({
      label: '归档',
      icon: 'archive',
      disabled: why !== undefined,
      hint: off ? undefined : why,
      onPick: () => p.onAct('archive'),
    });
  } else if (!t.chat)
    items.push({
      label: '取消归档',
      icon: 'archive',
      disabled: off,
      onPick: () => p.onAct('unarchive'),
    });
  const why = deleteBlocker(t, p.me, p.online);
  items.push({
    label: '删除',
    icon: 'trash',
    danger: true,
    disabled: why !== undefined,
    hint: off ? undefined : why,
    onPick: () => p.onAct('delete'),
  });
  return items;
}
