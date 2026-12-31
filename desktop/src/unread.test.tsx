import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { bossesOf } from '../../shared/bosses';
import { bossWork } from '../../shared/bosswork';
import {
  freshSeen,
  see,
  seenToTell,
  unreadIn,
  unreadOf,
  unreadText,
} from '../../shared/seen';
import type { DeviceTask } from '../../shared/state';
import { taskChoices } from '../../shared/taskmenu';
import type { Task } from '../../shared/types';
import { Bosses } from './Bosses';
import { loadDock, saveDock } from './dockbadge';
import { aTask } from './testtask';

const at = (s: number) => `2026-12-29T10:00:0${s}Z`;
const ms = (s: number) => Date.parse(at(s));
const t = (id: string, over: Partial<Task> = {}): DeviceTask => ({
  ...aTask({ id, title: id, updated_at: at(5), active_at: at(5), ...over }),
  device: '',
  key: id,
});
const boss = (over: Partial<Task> = {}) =>
  t('b', { role: 'boss', category_id: 'work', unread: 3, ...over });
const talk = (over: Partial<Task> = {}) =>
  t('talk', { role: 'boss_chat', category_id: 'work', unread: 2, ...over });

describe('what the user has not read of a boss', () => {
  const none = freshSeen('me', ms(0));

  it('is what its device says, until they have read all of it here', () => {
    expect(unreadOf(boss(), none)).toBe(3);
    expect(unreadOf(boss(), see(none, [boss()], ms(6)))).toBe(0);
    // They left before the end, or more came after.
    expect(unreadOf(boss(), see(none, [boss()], ms(6), { to: ms(2) }))).toBe(3);
    const before = see(none, [boss({ updated_at: at(4) })], ms(6));
    expect(unreadOf(boss({ unread: 1 }), before)).toBe(1);
  });

  it('counts for all bosses and talks, but those in the archive', () => {
    const list = [boss(), talk(), t('x', { unread: 9 })];
    expect(unreadIn(list, none)).toBe(5);
    expect(unreadIn([talk({ archived: true })], none)).toBe(0);
    expect([0, 7, 99, 100].map(unreadText)).toEqual(['', '7', '99', '99+']);
  });

  it('is told to its device by how far they read, never as all of it by mistake', () => {
    const half = see(none, [boss()], ms(6), { to: ms(2) });
    expect(seenToTell(boss(), 'me', half)).toEqual({
      seen_at: at(5),
      opened_at: new Date(ms(6)).toISOString(),
      read_to: new Date(ms(2)).toISOString(),
    });
    const all = see(none, [boss()], ms(6));
    expect(seenToTell(boss(), 'me', all)?.read_to).toBe(at(5));
    const known = { seen_at: at(5), opened_at: at(6), read_to: at(5) };
    expect(seenToTell(boss(known), 'me', all)).toBeNull();
    // No other task has such a mark.
    const x = t('x');
    expect(seenToTell(x, 'me', see(none, [x], ms(6)))).not.toHaveProperty(
      'read_to',
    );
  });

  it('can be put aside from its menu, as long as there is any', () => {
    const acts = (n: number) =>
      taskChoices(boss(), 'me', true, n).map((c) => c.label);
    expect(acts(3)[0]).toBe('标为看过');
    expect(acts(0)).not.toContain('标为看过');
  });
});

describe('the number at the face of a boss', () => {
  const show = (
    tasks: DeviceTask[],
    folded: string[] = [],
    expanded: string[] = [],
  ) => {
    const now = new Date(at(9));
    const [b] = bossesOf({
      tasks,
      categories: {},
      order: [''],
      online: () => true,
      now,
    });
    const nothing = () => {};
    return renderToStaticMarkup(
      <Bosses
        bosses={[{ ...b, shown: bossWork(b, {}, () => true) }]}
        c={{
          me: 'me',
          now,
          selected: null,
          editing: null,
          deviceName: (d) => d,
          deviceOnline: () => true,
          deleting: new Set(),
          forkedFrom: () => undefined,
          unseen: () => false,
          unread: (x) => unreadOf(x),
          onSelect: nothing,
          onMenu: nothing,
          onRename: nothing,
          onEdited: nothing,
        }}
        folded={new Set(folded)}
        onFold={nothing}
        expanded={new Set(expanded)}
        onExpand={nothing}
        onOlder={nothing}
        project={() => 'app'}
        names={() => false}
      />,
    );
  };
  const said = (out: string) => out.match(/\d+(?= 条没看过)/g) ?? [];

  it('has a talk count by itself, and with the boss while that is folded', () => {
    expect(said(show([boss(), talk()]))).toEqual(['3', '2']);
    expect(said(show([boss(), talk()], ['boss:work']))).toEqual(['5']);
    expect(said(show([boss({ unread: 0 }), talk({ unread: 0 })]))).toEqual([]);
  });

  it('has a talk that waits for the user once, where its time puts it', () => {
    const work = [6, 7, 8].map((s) =>
      t(`w${s}`, { parent_task_id: 'b', active_at: at(s) }),
    );
    const all = [boss(), ...work, talk({ status: 'waiting' })];
    const out = show(all);
    // Behind the line it counts with the boss, as it does while that is folded.
    expect(said(out)).toEqual(['5']);
    expect(said(show(all, [], ['boss:work']))).toEqual(['3', '2']);
    expect(out).toContain('查看更多，还有 1 件');
    expect(out).toContain('aria-label="有等你的"');
    expect(show([boss(), ...work])).not.toContain('有等你的');
  });
});

describe('the number in the Dock', () => {
  it('is there until the user turns it off, which is kept', () => {
    const data: Record<string, string> = {};
    const s = {
      getItem: (k: string) => data[k] ?? null,
      setItem: (k: string, v: string) => void (data[k] = v),
    };
    expect(loadDock(s)).toBe(true);
    saveDock(s, false);
    expect(loadDock(s)).toBe(false);
    saveDock(s, true);
    expect(loadDock(s)).toBe(true);
  });
});
