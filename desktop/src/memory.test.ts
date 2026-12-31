import { describe, expect, it } from 'vitest';
import {
  agreedTo,
  askText,
  bossScopes,
  difference,
  legacyLeft,
  legacyPicked,
  memoryBy,
  memoryDeviceText,
  memoryProblem,
  mergeText,
  pickedDevices,
  placeBrief,
  placeRows,
  planCards,
  planText,
  planWaits,
  projectScopes,
  sameTitles,
  scopeName,
  searchMemories,
  shareRows,
  whoseText,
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
  MemoryPlan,
  MemoryScopeView,
  MemoryWhy,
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

describe('where the memories of a project are', () => {
  const rows = [
    { id: 'a', name: '书房（本机）', online: true },
    { id: 'b', name: '客厅', online: true },
    { id: 'c', name: '公司', online: false },
  ];
  const auto = (extra: Partial<MemoryScopeView> = {}) =>
    view({ auto: true, elsewhere: [], ...extra });
  const other = (why: MemoryWhy, id = 'b', extra = {}) =>
    placeRows(
      auto({ elsewhere: [{ device_id: id, state: 'absent', why }], ...extra }),
      rows,
    )[1];

  it('says of each device why it has them or not, and never that it has none where that is not known', () => {
    expect(other('no_project')).toMatchObject({
      dot: 'none',
      why: '没有这个项目，不传',
    });
    expect(other('no_project').act).toBeUndefined();
    expect(other('paused')).toMatchObject({
      why: '有这个项目，开始共用后会放',
      act: 'off',
    });
    expect(other('not_allowed', 'b', { bosses: ['小北'] }).why).toBe(
      '「小北」不能用这台，不传',
    );
    expect(other('off')).toMatchObject({ why: '你移除过，不传', act: 'on' });
    expect(other('old').why).toContain('需要更新 Rift');
    expect(other('unseen', 'c').why).toBe('离线，还不知道那台有没有这个项目');
    expect(other('apart').why).toContain('还没对上，先不传');
    expect(other('soon', 'c').state).toBe('离线，上线后送达');
    expect(other('soon').state).toBe('正在同步');
    // One that says something this client does not know yet is not taken for one without the project.
    expect(other('later' as MemoryWhy).why).toContain('还没问到');
  });

  it('says of a device that no longer fits that it keeps what it has', () => {
    const [, b] = placeRows(
      auto({
        devices: [
          { device_id: 'a', state: 'self' },
          { device_id: 'b', state: 'outside', why: 'no_project' },
        ],
      }),
      rows,
    );
    expect(b).toMatchObject({
      dot: 'warn',
      why: '没有这个项目，不再更新，以前的还在',
      act: 'drop',
    });
  });

  it('is brief in the list', () => {
    const none = {
      device_id: 'b',
      state: 'absent',
      why: 'no_project',
    } as const;
    expect(placeBrief(auto({ elsewhere: [none] }), rows)).toMatchObject({
      rows: [{ id: 'a' }],
      only: '其他设备上没有这个项目',
    });
    expect(
      placeBrief(
        auto({
          elsewhere: [none, { device_id: 'c', state: 'absent', why: 'unseen' }],
        }),
        rows,
      ).only,
    ).toBe('只在这台');
    const both = placeBrief(
      auto({
        devices: [
          { device_id: 'a', state: 'self' },
          { device_id: 'c', state: 'waiting' },
        ],
        elsewhere: [none],
      }),
      rows,
    );
    expect(both.only).toBe('');
    expect(both.rows.map((r) => r.state)).toEqual(['8 条', '离线，上线后送达']);
  });

  it('asks where the project went to a boss that may use more devices', () => {
    const v = auto({
      bosses: ['阿橙'],
      were_bosses: ['小北'],
      elsewhere: [{ device_id: 'b', state: 'absent', why: 'ask' }],
    });
    expect(askText(v, rows)).toEqual({
      ids: ['b'],
      text: '这个项目从「小北」改归「阿橙」，客厅 也能放了。以前记的 8 条还没有送过去，新记的也先不送。',
      button: '送到 客厅',
    });
    expect(askText(auto(), rows)).toBeNull();
    const there = {
      device_id: 'b',
      state: 'absent',
      why: 'ask_there',
    } as const;
    expect(askText(auto({ elsewhere: [there] }), rows)).toBeNull();
  });

  it('says whose it is', () => {
    expect(whoseText(auto())).toBe('没有归总管');
    expect(whoseText(auto({ bosses: ['阿橙'] }))).toBe(
      '归「阿橙」管，它不限设备',
    );
    expect(whoseText(auto({ bosses: ['小北'], limited: true }))).toContain(
      '只放在它能用的设备上',
    );
  });

  it('shows before it begins where each project goes, and names only those nothing changes for', () => {
    const plan: MemoryPlan = {
      begun: false,
      projects: [
        {
          scope: 'repo:x/app#',
          name: '记账',
          bosses: ['小北'],
          limited: true,
          devices: [
            { device_id: 'a', count: 34, picked: true },
            { device_id: 'b', count: 5 },
            { device_id: 'c', count: 0, why: 'unseen' },
          ],
        },
        {
          scope: 'repo:x/site#',
          name: '官网',
          devices: [
            { device_id: 'a', count: 4 },
            { device_id: 'b', count: 0, why: 'no_project' },
          ],
        },
        {
          scope: 'repo:x/old#',
          name: '旧的',
          devices: [
            { device_id: 'a', count: 2 },
            { device_id: 'b', count: 2, why: 'no_project', picked: true },
          ],
        },
      ],
    };
    const { cards, same } = planCards(plan, rows);
    expect(same).toEqual(['官网']);
    expect(cards.map((c) => c.name)).toEqual(['记账', '旧的']);
    expect(cards[0]).toMatchObject({
      whose: '归「小北」管，只放在它能用的设备上',
      together: '合到一起最多 39 条',
    });
    expect(cards[0].rows.map((r) => `${r.name}：${r.why} ${r.state}`)).toEqual([
      '书房（本机）：会放，以前选过，现在也在同步 现在 34 条',
      '客厅：会放 现在 5 条',
      '公司：离线，不知道有没有这个项目 ',
    ]);
    expect(cards[0].rows.map((r) => r.act)).toEqual([
      undefined,
      'off',
      undefined,
    ]);
    // What was picked by hand for a device without the project stops there: that is said too.
    expect(cards[1].rows[1]).toMatchObject({
      dot: 'warn',
      why: '没有这个项目，不放，已有的留着、不再更新',
    });
    expect(planWaits(plan)).toBe(true);
    expect(planWaits({ ...plan, begun: true })).toBe(false);
    expect(planWaits({ begun: false, projects: [plan.projects[1]] })).toBe(
      false,
    );
    expect(planWaits(null)).toBe(false);
  });

  it('says where it is begun: only where that can be done is it here', () => {
    expect(String(planText.after(true))).toContain('在这台点一次就行');
    expect(String(planText.after(false))).toContain('在一台电脑上点一次就行');
  });

  it('keeps what bosses remember apart from projects', () => {
    const all = [view(), view({ scope: 'cat:work', name: '小北的记忆' })];
    expect(projectScopes(all).map((v) => v.name)).toEqual(['app']);
    expect(bossScopes(all).map((v) => v.name)).toEqual(['小北的记忆']);
  });

  it('finds those with the same title', () => {
    const m = (id: string, title: string) => ({ id, title }) as Memory;
    expect([
      ...sameTitles([m('1', '发布'), m('2', ' 发布'), m('3', '端口')]),
    ]).toEqual(['1', '2']);
  });
});
