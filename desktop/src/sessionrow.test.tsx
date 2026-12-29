import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { rowNote } from '../../shared/sessionlist';
import { onlyBackground } from '../../shared/state';
import type { Task } from '../../shared/types';
import { SessionRow } from './SessionList';
import { aTask } from './testtask';

const task = (over: Partial<Task>) => ({
  ...aTask(over),
  device: '',
  key: 't1',
});
const none = () => {};
const row = (over: Partial<Task>, offline = false) =>
  renderToStaticMarkup(
    <SessionRow
      row={{ task: task(over), offline, time: '2026-12-14T08:00:00Z' }}
      c={{
        me: 'u_me',
        now: new Date('2026-12-14T08:05:00Z'),
        selected: null,
        editing: null,
        deviceName: () => '本机',
        deviceOnline: () => !offline,
        deleting: new Set(),
        forkedFrom: () => undefined,
        unseen: () => false,
        unread: () => 0,
        onSelect: none,
        onMenu: none,
        onRename: none,
        onEdited: none,
      }}
    />,
  );

describe('a task whose turn ended with something still in the background', () => {
  it('turns like one that runs and says why, not that it is done', () => {
    const html = row({ background_running: 2 });
    expect(html).toContain('class="spin"');
    expect(html).toContain('后台运行中');
    expect(html).not.toContain('ic done');
    expect(html).not.toContain('item muted');
  });

  it('is done once nothing is left', () => {
    for (const html of [row({}), row({ background_running: 0 })]) {
      expect(html).toContain('ic done');
      expect(html).not.toContain('后台运行中');
    }
  });

  it('says what matters more first', () => {
    const note = (over: Partial<Task>) =>
      rowNote(task({ background_running: 1, ...over }), 'u_me', false);
    expect(note({ status: 'waiting' })).toBe('等你批准');
    expect(note({ status: 'running' })).toBe('CC');
    expect(note({ status: 'error', last_error: '断了' })).toBe('断了');
    expect(note({ status: 'interrupted' })).toBe('已中断');
    for (const status of [
      'waiting',
      'running',
      'error',
      'interrupted',
    ] as const)
      expect(onlyBackground(task({ status, background_running: 1 }))).toBe(
        false,
      );
    expect(row({ status: 'error', background_running: 1 })).not.toContain(
      'class="spin"',
    );
  });

  it('is not news on a device that is offline', () => {
    const html = row({ background_running: 1 }, true);
    expect(html).not.toContain('class="spin"');
    expect(html).not.toContain('ic done');
    expect(html).not.toContain('后台运行中');
  });
});
