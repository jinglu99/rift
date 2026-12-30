import { describe, expect, it } from 'vitest';
import type { ModelPick, PickPlace } from '../../shared/agentpick';
import { newModels, ownDevices, reaches } from '../../shared/bosspage';
import {
  allows,
  barred,
  choiceGroups,
  choiceOf,
  choiceValue,
  crosses,
  firstLimit,
  halted,
  limitsOn,
  sourceOf,
  sourceRows,
  tooOld,
  widening,
  withSource,
} from '../../shared/sources';
import type {
  Category,
  Device,
  ModelLimit,
  ProvidersView,
} from '../../shared/types';
import { aTask } from './testtask';

const provider = (id: string, name: string, over = {}) => ({
  provider: {
    id,
    name,
    kind: 'api_anthropic',
    base_url: `https://api.${id}.example/v1`,
    models: [{ id: `${id}-large`, name: `${name} Large` }],
  },
  has_key: true,
  self: { device_id: 'd_mac', mode: 'direct', ready: true, explicit: false },
  devices: [
    { device_id: 'd_mac', mode: 'direct', ready: true, explicit: false },
    { device_id: 'd_box', mode: 'off', ready: false, explicit: false },
  ],
  ...over,
});
const providers = {
  providers: [provider('haitang', '海棠云'), provider('pine', '青松')],
  synced: true,
} as unknown as ProvidersView;

const limit = (...sources: [string, string?][]): ModelLimit => ({
  on: true,
  sources: sources.map(([source, host]) => ({
    source,
    ...(host ? { host } : {}),
  })),
});
const LOGIN = 'login:claude-code';
const HAITANG = 'provider:haitang';
const PINE = 'provider:pine';

const cat = (models?: ModelLimit, over: Partial<Category> = {}): Category =>
  ({
    id: 'work',
    name: '工作',
    projects: [],
    devices: [],
    reach: {},
    ways: { name: '小北' },
    models: models ?? { on: false, sources: [] },
    ...over,
  }) as unknown as Category;

const device = (id: string, name: string, info = {}): Device =>
  ({
    mine: true,
    online: true,
    kind: 'computer',
    info: {
      device_id: id,
      name,
      model_limits: true,
      agents: [
        {
          kind: 'claude-code',
          installed: true,
          logged_in: true,
          card: { company: 'Anthropic' },
        },
      ],
      ...info,
    },
  }) as Device;
const own = ownDevices(
  [device('d_mac', '办公 Mac'), device('d_box', '开发机')],
  '',
);

const place: PickPlace = { execName: '', hosts: [], providers, web: false };
const pick = (provider_id: string, agent = 'claude-code') =>
  ({ agent, host: '', provider_id, model: 'm', effort: '' }) as ModelPick;

describe('which models a boss may use', () => {
  it('goes by who gets what is said, and where that is', () => {
    expect(sourceOf('agy')).toBe('login:agy');
    expect(sourceOf('claude-code', 'pine')).toBe(PINE);
    const l = limit([LOGIN], [HAITANG, 'api.haitang.example']);
    expect(allows(l, LOGIN, providers)).toBe(true);
    expect(allows(l, HAITANG, providers)).toBe(true);
    expect(allows(l, PINE, providers)).toBe(false);
    expect(allows({ ...l, on: false }, PINE, providers)).toBe(true);
    // Somebody else has its place now.
    const moved = limit([HAITANG, 'elsewhere.example']);
    expect(allows(moved, HAITANG, providers)).toBe(false);
    // Not known is not the same as moved: riftd has the last word.
    expect(allows(moved, HAITANG, null)).toBe(true);
  });

  it('holds only for the tasks riftd says it does', () => {
    const list = [cat(limit([LOGIN])), cat(undefined, { id: 'personal' })];
    const mine = aTask({ provider_id: 'pine' });
    expect(limitsOn(mine, list)).toEqual([]);
    expect(barred(pick('pine'), mine, limitsOn(mine, list), place)).toBe(
      undefined,
    );
    const theirs = aTask({ kept_by: ['work', 'personal'] });
    const limits = limitsOn(theirs, list);
    expect(limits.map((c) => c.id)).toEqual(['work']);
    expect(barred(pick('pine'), theirs, limits, place)).toMatchObject({
      short: '不在小北的名单里',
      category: 'work',
    });
    expect(barred(pick('pine'), theirs, limits, place)?.note).toContain(
      '可以自己新开一个，不受名单限制',
    );
    expect(barred(pick('', 'agy'), theirs, limits, place)?.short).toBe(
      '不在小北的名单里',
    );
    expect(barred(pick(''), theirs, limits, place)).toBeUndefined();
    const boss = aTask({ role: 'boss', kept_by: ['work'] });
    expect(barred(pick('pine'), boss, limits, place)?.note).toBe(
      '青松不在小北的名单里，小北用不了。',
    );
  });

  it('tells of a task that cannot go on, and with what it can', () => {
    const limits = [cat(limit([LOGIN], [HAITANG]))];
    const on = { status: 'interrupted' as const, provider_id: 'pine' };
    expect(halted(aTask(on), limits, place)).toMatchObject({
      title: '停下了：青松不在小北的名单里',
      nextName: '海棠云 Large',
      next: { provider_id: 'haitang', model: 'haitang-large' },
      // Whoever goes on with it gets all of the conversation, which is said first (decision 0267).
      text: '没有再发给它。改过的文件和对话都在；换过去后，前面的对话会发给「海棠云」（api.haitang.example）',
    });
    // From a login nothing else can go on in the same conversation.
    const only = [cat(limit([HAITANG]))];
    const login = halted(aTask({ status: 'idle' }), only, place);
    expect(login?.next).toBeUndefined();
    expect(login?.text).toContain('自己新开一个任务');
    expect(login?.text).not.toContain('换一个 Agent');
    expect(
      halted(aTask({ status: 'idle' }), only, place, ['agy'])?.text,
    ).toContain('可以在模型里换一个 Agent');
    expect(halted(aTask({ ...on, status: 'running' }), limits, place)).toBe(
      undefined,
    );
    expect(
      halted(aTask({ ...on, provider_id: 'haitang' }), limits, place),
    ).toBeUndefined();
  });

  it('lists what there is to allow, with who gets it and what stands in the way', () => {
    const c = cat(
      limit([LOGIN], [HAITANG, 'elsewhere.example'], ['provider:gone']),
    );
    const rows = sourceRows({ c, own, providers, boss: aTask({}) });
    expect(rows.map((r) => [r.name, r.to, r.on, r.moved, !!r.fixed])).toEqual([
      ['Claude Code 登录的账号', 'Anthropic', true, false, true],
      ['海棠云', '海棠云', false, true, false],
      ['青松', '青松', false, false, false],
      ['一个已经删掉的供应商', '', true, false, false],
    ]);
    expect(rows[1].note).toContain('换了服务地址，重新打开才能用');
    expect(rows[2].note).toBe('只有“办公 Mac”连得上');
    // Antigravity is there once a device has it.
    const more = ownDevices(
      [
        device('d_mac', 'mac', {
          agents: [
            {
              kind: 'agy',
              installed: true,
              logged_in: true,
              card: { company: 'Google' },
            },
          ],
        }),
      ],
      '',
    );
    expect(
      sourceRows({ c, own: more, providers, boss: undefined }).map((r) => r.to),
    ).toContain('Google');
  });

  it('allows a source for where it is now, and keeps the others as they were', () => {
    const l = limit([HAITANG, 'old.example'], [LOGIN]);
    expect(withSource(l, { source: HAITANG }, true).sources).toEqual([
      { source: LOGIN },
      { source: HAITANG },
    ]);
    expect(withSource(l, { source: HAITANG }, false).sources).toEqual([
      { source: LOGIN },
    ]);
    expect(firstLimit(undefined, aTask({ provider_id: 'pine' }))).toEqual({
      on: true,
      sources: [{ source: PINE }],
    });
    expect(firstLimit({ ...l, on: false }, aTask({})).sources).toEqual(
      l.sources,
    );
  });

  it('finds the devices that would not keep to it', () => {
    const mixed = ownDevices(
      [
        device('d_mac', 'mac'),
        device('d_old', '旧的', { model_limits: false }),
      ],
      '',
    );
    expect(tooOld(cat(), mixed).map((o) => o.name)).toEqual(['旧的']);
    expect(tooOld(cat(undefined, { devices: ['d_mac'] }), mixed)).toEqual([]);
  });

  it('says before it lets more through where that gets to', () => {
    const c = cat(limit([LOGIN]));
    const row = sourceRows({ c, own, providers, boss: undefined }).find(
      (r) => r.source === PINE,
    );
    const w = widening(c, row, ['web-app', 'api']);
    expect(w.title).toBe('让小北也能用青松？');
    expect(w.body.join('')).toContain('发给青松。发出去的收不回来');
    expect(w.facts).toContainEqual(['涉及项目', 'web-app、api']);
    expect(widening(c, undefined, []).title).toContain('不再限制小北');
  });

  it('offers only what is allowed, and what is set all the same', () => {
    const c = cat(limit([HAITANG]));
    const groups = choiceGroups({
      c,
      info: null,
      providers,
      agents: ['claude-code', 'agy'],
    });
    expect(groups.map((g) => g.title)).toEqual(['海棠云']);
    const now = { agent: 'claude-code' as const, model: 'opus' };
    const all = choiceGroups({
      c,
      info: null,
      providers,
      agents: ['claude-code'],
      now,
    });
    expect(all[0].options[0].value).toBe(choiceValue(now));
    expect(choiceOf(choiceValue(now))).toEqual(now);
    expect(choiceOf('')).toEqual({});
    expect(crosses(aTask({}), { provider_id: 'pine' })).toBe(true);
    expect(
      crosses(
        aTask({ provider_id: 'haitang' }),
        choiceOf(groups[0].options[0].value),
      ),
    ).toBe(false);
  });

  it('has a boss ask before its words get to models it may not use', () => {
    const mine = cat(limit([LOGIN]));
    const free = cat(undefined, {
      id: 'personal',
      ways: { name: '阿满' },
    } as Partial<Category>);
    expect(reaches(cat(), free)).toBe('free');
    expect(reaches(mine, free)).toBe('ask');
    expect(newModels(mine, free)).toContain('有的不在小北的名单里');
    const said = (models?: ModelLimit) =>
      cat(limit([LOGIN]), {
        reach: { personal: { mode: 'free', devices: [], models } },
      });
    expect(reaches(said({ on: false, sources: [] }), free)).toBe('free');
    expect(reaches(said(limit([LOGIN], [PINE])), free)).toBe('ask');
    expect(reaches(said(), free)).toBe('ask');
  });

  it('says of a program on the device that only it knows who gets it, still as a source of its own', () => {
    const to = '127.0.0.1:8080';
    const own = ownDevices(
      [
        device('d_mac', '办公 Mac', {
          agents: [
            {
              kind: 'claude-code',
              installed: true,
              logged_in: true,
              sends_to: { to },
            },
          ],
        }),
      ],
      '',
    );
    const c = cat(limit([LOGIN]));
    const [mine, program] = sourceRows({
      c,
      own,
      providers: null,
      boss: undefined,
    });
    expect([mine.host, mine.on, program.host, program.on]).toEqual([
      '',
      true,
      to,
      false,
    ]);
    expect(program.label).toBe(
      `Claude Code 登录的账号（内容交给同一台设备上的转发程序，最后发给谁 Rift 不知道，${to}）`,
    );
    const w = widening(c, program, []);
    expect(w.body.join('')).toContain(
      `对话、代码和图片交给同一台设备上的转发程序（${to}），最后发给谁 Rift 不知道。发出去的收不回来。`,
    );
    expect(w.facts[0][1]).toBe(
      `同一台设备上的转发程序（${to}） · 最后发给谁 Rift 不知道 · “办公 Mac”`,
    );
    expect(withSource(c.models!, program, true).sources).toContainEqual({
      source: LOGIN,
      host: to,
    });
  });

  it('tells apart who gets what a login is told on each device', () => {
    const sends = (to?: string) => ({
      agents: [
        {
          kind: 'claude-code',
          installed: true,
          logged_in: true,
          sends_to: to ? { to } : {},
        },
      ],
    });
    const three = ownDevices(
      [
        device('d_mac', '办公 Mac'),
        device('d_box', '开发机', sends('b.example')),
        device('d_home', '家里的 Mac', sends()),
      ],
      '',
    );
    const on = (id: string) => three.find((o) => o.id === id)!;
    const c = cat(limit([LOGIN]));
    const boss = aTask({});
    const rows = sourceRows({
      c,
      own: three,
      providers: null,
      boss,
      home: on('d_mac'),
    });
    expect(rows.map((r) => [r.to, r.note, r.on, !!r.fixed])).toEqual([
      ['Anthropic', '“办公 Mac” · 小北自己在用', true, true],
      ['b.example', '“开发机”', false, false],
      ['', '“家里的 Mac”上的不知道内容会发给谁，不能用', false, false],
    ]);
    expect(rows[1].label).toBe('Claude Code 登录的账号（内容发给 b.example）');
    expect(widening(c, rows[1], []).body.join('')).toContain('发给 b.example');
    const more = withSource(c.models!, rows[1], true);
    expect(more.sources).toEqual([
      { source: LOGIN },
      { source: LOGIN, host: 'b.example' },
    ]);
    expect(withSource(more, rows[0], false).sources).toEqual([
      { source: LOGIN, host: 'b.example' },
    ]);
    // One that no device goes to any more can still be taken away.
    const gone = sourceRows({
      c: cat(more),
      own: [on('d_mac')],
      providers: null,
      boss,
      home: on('d_mac'),
    });
    expect(gone[1]).toMatchObject({ on: true, note: '现在没有设备发给它' });
    expect(firstLimit(undefined, boss, on('d_box')).sources).toEqual([
      { source: LOGIN, host: 'b.example' },
    ]);
    // In a task it goes by the device its agent is on.
    const at: PickPlace = {
      ...place,
      hosts: three.map((o) => ({ id: o.id, name: o.name, info: o.d.info })),
    };
    const theirs = aTask({ kept_by: ['work'], status: 'idle' });
    const limits = limitsOn(theirs, [c]);
    expect(barred(pick(''), theirs, limits, at)).toBeUndefined();
    expect(
      barred({ ...pick(''), host: 'd_box' }, theirs, limits, at)?.note,
    ).toContain('要用Claude Code 登录的账号（内容发给 b.example）');
    expect(
      barred({ ...pick(''), host: 'd_home' }, theirs, limits, at)?.note,
    ).toContain('（不知道内容会发给谁）');
    const there = { ...at, hosts: at.hosts.filter((h) => h.id === 'd_home') };
    expect(halted(theirs, limits, there)?.title).toBe(
      '停下了：Claude Code 登录的账号（不知道内容会发给谁）不在小北的名单里',
    );
  });
});
