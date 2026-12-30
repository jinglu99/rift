import type { DeviceTask } from '../../shared/state';
import { type TaskAction as Choice, taskChoices } from '../../shared/taskmenu';
import type { IconName } from './Icon';
import type { MenuEntry } from './Menu';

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
  return p.online ? items : [{ note: '设备离线，现在不能操作' }, ...items];
}
