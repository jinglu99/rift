import { bossy } from '../../shared/bosses';
import type { DeviceTask } from '../../shared/state';
import { type TaskAction as Choice, taskChoices } from '../../shared/taskmenu';
import { placeTitle } from '../../shared/workplace';
import type { IconName } from './Icon';
import type { MenuEntry, MenuItem } from './Menu';

export type TaskAction = Exclude<Choice, 'rename'>;

const icons: Record<Choice, IconName> = {
  end: 'check',
  unend: 'rewind',
  read: 'check',
  pin: 'pin',
  unpin: 'pin-off',
  rename: 'pen',
  archive: 'archive',
  unarchive: 'archive',
  delete: 'trash',
};

// taskMenu is what can be done with a task, the same in the sidebar and on its page.
export function taskMenu(
  t: DeviceTask,
  p: {
    me: string;
    online: boolean;
    unread?: number;
    // Whether what it did can be ended, or that be taken back.
    ending?: 'end' | 'unend';
    // Missing where the title cannot be changed in place.
    onRename?: () => void;
    // Given where the menu also says where the task works, which its page has at its top.
    onCopyPath?: () => void;
    onAct: (a: TaskAction) => void;
  },
): MenuEntry[] {
  const choices = taskChoices(t, p.me, p.online, p.unread, p.ending).filter(
    (c) => p.onRename || c.act !== 'rename',
  );
  const items = choices.map(
    ({ act, label, off, note }): MenuEntry => ({
      label,
      icon: icons[act],
      danger: act === 'delete',
      disabled: off !== undefined,
      hint: p.online ? (off ?? note) : undefined,
      onPick: () => (act === 'rename' ? p.onRename?.() : p.onAct(act)),
    }),
  );
  if (p.onCopyPath && !bossy(t)) {
    const last = choices.findIndex((c) => c.act === 'delete');
    items.splice(
      last,
      1,
      { label: placeTitle, icon: 'folder', apart: true },
      { label: '复制文件夹路径', icon: 'copy', onPick: p.onCopyPath },
      { ...(items[last] as MenuItem), apart: true },
    );
  }
  return p.online ? items : [{ note: '设备离线，现在不能操作' }, ...items];
}
