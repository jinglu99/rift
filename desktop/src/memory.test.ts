import { describe, expect, it } from 'vitest';
import {
  agreedTo,
  difference,
  legacyLeft,
  legacyPicked,
  memoryBy,
  memoryDeviceText,
  memoryProblem,
  mergeText,
  pickedDevices,
  projectScopes,
  scopeName,
  searchMemories,
  shareRows,
} from '../../shared/memory';
import { routes } from '../../shared/routes';
import { conversation, feed, toolLabel } from '../../shared/state';
import type {
  Event,
  LegacyProject,
  Memory,
  MemoryDevice,
  MemoryDeviceState,
  MemoryNote,
  MemoryScopeView,
} from '../../shared/types';
import { visibleCategories } from '../../shared/settingsnav';

const view = (extra: Partial<MemoryScopeView> = {}): MemoryScopeView => ({
  scope: 'repo:example.com/a/app#',
  name: 'app',
  count: 8,
  conflicts: 0,
  shareable: true,
  devices: [{ device_id: 'a', state: 'self' }],
  ...extra,
});

const name = (id: string) => ({ a: 'Work', b: 'aditi', c: 'Astra' })[id] ?? '';

describe('memory settings', () => {
  it('names a scope after its project, or its repository where there is none', () => {
    expect(scopeName(view())).toBe('app');
    expect(scopeName({ scope: 'user' })).toBe('我的偏好');
    expect(scopeName({ scope: 'repo:example.com/a/app#' })).toBe('app');
    expect(scopeName({ scope: 'repo:example.com/a/app#web/ui' })).toBe(
      'app/web/ui',
    );
    expect(scopeName({ scope: 'dir:/Users/me/scripts' })).toBe('scripts');
  });

  it('lists projects that have something, by name', () => {
    const rows = projectScopes([
      view({ scope: 'user', name: undefined }),
      view({ scope: 'dir:/b', name: 'b' }),
      view({ scope: 'dir:/empty', name: 'empty', count: 0 }),
      view({
        scope: 'dir:/a',
        name: 'a',
        count: 0,
        devices: [
          { device_id: 'a', state: 'self' },
          { device_id: 'b', state: 'synced' },
        ],
      }),
    ]);
    expect(rows.map((v) => v.name)).toEqual(['a', 'b']);
  });

  it('says how far each device is', () => {
    const text = (state: MemoryDeviceState, online: boolean, count?: number) =>
      memoryDeviceText({ device_id: 'b', state, count }, online);
    expect(text('synced', true)).toBe('');
    expect(text('self', true)).toBe('');
    expect(text('waiting', true)).toBe('正在同步');
    expect(text('waiting', false)).toBe('上线后送达');
    expect(text('removing', true)).toBe('正在移除');
    expect(text('removing', false)).toBe('上线后移除');
    expect(text('unmerged', true, 5)).toContain('5 条');
    expect(text('outdated', true)).toBe('需要更新 Rift');
  });

  it('does not count a device on its way out as picked', () => {
    expect(
      pickedDevices(
        view({
          devices: [
            { device_id: 'a', state: 'self' },
            { device_id: 'b', state: 'removing' },
            { device_id: 'c', state: 'waiting' },
          ],
        }),
      ),
    ).toEqual(['a', 'c']);
  });

  it('keeps a device that is not in the account now, for the user to take off', () => {
    const v = view({
      devices: [
        { device_id: 'a', state: 'self' },
        { device_id: 'z', state: 'absent' },
      ],
    });
    const rows = [{ id: 'a', name: 'Work（本机）', online: true }];
    expect(shareRows(rows, v).map((r) => r.id)).toEqual(['a', 'z']);
    expect(pickedDevices(v)).toEqual(['a', 'z']);
    expect(memoryDeviceText(v.devices[1], false)).toBe('现在不在账号里');
  });

  it('tells before a merge how much there is and where all of it goes', () => {
    const t = mergeText(
      view(),
      [{ device_id: 'b', state: 'unmerged', count: 5, others: ['c'] }],
      name,
    );
    expect(t.title).toBe('和 aditi 上的记忆合并？');
    expect(t.body.join('')).toMatch(/这里有 8 条，aditi 有 5 条/);
    expect(t.body.join('')).toMatch(/全部 13 条.*Astra.*不能自动拆开/);
    const none = mergeText(
      view(),
      [{ device_id: 'b', state: 'unmerged', others: ['c'] }],
      name,
    );
    expect(none.body.join('')).toMatch(/aditi 已经和别的设备共享.*Astra/);
    // Agreeing covers what was said, a device without a name too.
    const all = [{ device_id: 'b', state: 'unmerged', others: ['c', 'x'] }];
    expect(agreedTo(all as MemoryDevice[])).toEqual(['b', 'c', 'x']);
    expect(
      mergeText(view(), all as MemoryDevice[], name).body.join(''),
    ).toContain('Astra、另一台设备');
  });

  it('says when, where and in which task a memory was written', () => {
    const now = new Date(2026, 11, 24, 12);
    const at = new Date(2026, 11, 23, 21, 14).toISOString();
    expect(
      memoryBy({ updated_at: at, by: 'a', task_title: '修更新' }, name, now),
    ).toBe('昨天 21:14 · Work · 任务“修更新”');
    expect(memoryBy({ updated_at: at, by: 'local_1' }, name, now)).toBe(
      '昨天 21:14',
    );
  });

  it('finds memories with every word, anywhere, in any case', () => {
    const m = (title: string, body: string) =>
      ({ title, summary: '', body }) as Memory;
    const list = [m('发布流程', '推到 dev 后跑 CI'), m('CI 说明', '很慢')];
    expect(searchMemories(list, ' ci DEV ')).toEqual([list[0]]);
    expect(searchMemories(list, '')).toEqual(list);
    expect(searchMemories(list, '没有')).toEqual([]);
  });

  it('marks where two versions differ', () => {
    expect(difference('先推 dev。甲', '先推 dev。乙')).toEqual([
      ['先推 dev。', '甲', ''],
      ['先推 dev。', '乙', ''],
    ]);
    expect(difference('一样', '一样')).toEqual([
      ['一样', '', ''],
      ['一样', '', ''],
    ]);
    expect(difference('aa', 'aaa')).toEqual([
      ['aa', '', ''],
      ['aa', 'a', ''],
    ]);
  });

  it('refuses what riftd would', () => {
    const ok = { title: '题', summary: '', body: '' };
    expect(memoryProblem(ok)).toBe('');
    expect(memoryProblem({ ...ok, title: ' ' })).toContain('标题');
    expect(memoryProblem({ ...ok, title: '题'.repeat(61) })).toContain('60');
    expect(memoryProblem({ ...ok, summary: '要'.repeat(151) })).toContain(
      '150',
    );
    expect(memoryProblem({ ...ok, body: '文'.repeat(8001) })).toContain('8000');
  });

  it('asks about old memories once, and never picks one that cannot be imported', () => {
    const p: LegacyProject = {
      path: '/p',
      name: 'p',
      done: false,
      memories: [
        { file: 'a.md', title: 'a', summary: '', scope: 'project' },
        {
          file: 'b.md',
          title: 'b',
          summary: '',
          scope: 'project',
          problem: '像密码',
        },
      ],
    };
    expect(legacyPicked(p)).toEqual(['a.md']);
    expect(legacyLeft([p, { ...p, done: true }])).toEqual([p]);
    expect(legacyLeft(null)).toEqual([]);
  });

  it('is there in every app', () => {
    for (const c of ['desktop', 'web', 'phone'] as const)
      expect(visibleCategories(false, c).map((x) => x.id)).toContain('memory');
  });
});

describe('memories in a conversation', () => {
  const note = (extra: Partial<MemoryNote> = {}): MemoryNote => ({
    id: 'm_1',
    scope: 'user',
    title: '喜欢简短',
    change: 'created',
    version: '1.a',
    ...extra,
  });
  const ev = (seq: number, memory: MemoryNote): Event =>
    ({ task_id: 't', seq, ts: '', type: 'memory_saved', memory }) as Event;

  it('shows each change, and which were taken back', () => {
    const events = [
      ev(1, note()),
      ev(2, note({ change: 'updated', version: '2.a' })),
      ev(3, note({ title: '', change: 'undone', version: '2.a' })),
      // Taken back in a conversation whose beginning is not loaded.
      ev(4, note({ id: 'm_9', change: 'undone', version: '7.a' })),
    ];
    for (const items of [feed(events), conversation(events)]) {
      const shown = items.filter((i) => i.kind === 'memory');
      expect(
        shown.map((i) => i.kind === 'memory' && [i.note.change, i.undone]),
      ).toEqual([
        ['created', false],
        ['updated', true],
      ]);
    }
  });

  it('says why a task goes on with the memory of Claude Code', () => {
    const e = {
      task_id: 't',
      seq: 1,
      ts: '',
      type: 'legacy_memory',
      text: '先用它自己的',
    } as Event;
    for (const items of [feed([e]), conversation([e])])
      expect(items).toEqual([
        { kind: 'legacy', key: expect.anything(), text: '先用它自己的' },
      ]);
  });

  it('calls the tools by what they do', () => {
    expect(toolLabel('mcp__rift__save_memory', { scope: 'user' }, '/p')).toBe(
      '保存记忆',
    );
  });
});

describe('memory routes', () => {
  it('reach the device asked for, and pick devices on this one only', () => {
    expect(routes.memories('n1', 'repo:x/y#z', true)).toMatchObject({
      method: 'GET',
      path: '/v1/devices/n1/v1/memories?scope=repo%3Ax%2Fy%23z&deleted=1',
    });
    expect(routes.undoMemory('', 'm_1', '2.a', 't_1')).toMatchObject({
      method: 'POST',
      path: '/v1/memories/m_1/undo',
      body: { version: '2.a', task_id: 't_1' },
    });
    expect(
      routes.setMemoryDevices({ scope: 'user', device_ids: ['a'] }),
    ).toMatchObject({ method: 'PUT', path: '/v1/memory-scopes' });
  });
});
