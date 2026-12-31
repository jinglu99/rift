import { describe, expect, it } from 'vitest';
import type { Boss } from '../../shared/bosses';
import {
  type Asked,
  askedSaid,
  awaySaid,
  taskFrom,
  unheard,
  unsentFiles,
  whomIn,
} from '../../shared/newaway';
import type { DeviceTask } from '../../shared/state';
import type { CreateTaskRequest, Device } from '../../shared/types';
import { choices, pickedOf } from './NewTask';
import { aTask } from './testtask';

const dev = (id: string, name: string, online: boolean): Device =>
  ({ info: { device_id: id, name }, online, local: false }) as Device;

describe('a device that was chosen', () => {
  const list = (online: boolean) => [
    dev('home', '家里的电脑', online),
    dev('box', '小服务器', true),
  ];
  const picked = (id: string, online: boolean, local = true) =>
    pickedOf(id, choices(null, list(online), local), list(online));

  it('stays chosen while it is away', () => {
    expect(picked('home', false)).toMatchObject({
      id: 'home',
      name: '家里的电脑',
      away: true,
    });
    expect(picked('home', true)?.away).toBeUndefined();
    expect(picked('home', false, false)?.away).toBe(true);
  });

  it('is nothing once it left the account', () => {
    expect(picked('gone', true)).toBeUndefined();
    expect(picked('', true)?.id).toBe('');
    expect(picked('', true, false)).toBeUndefined();
  });
});

describe('what is said while it is away', () => {
  it('names the device, and what a change does to the files', () => {
    const p = { device: '家里的电脑', other: '工作电脑' };
    expect(awaySaid({ ...p, files: 1 })).toEqual({
      title: '「家里的电脑」离线了',
      hold: '先发不出去',
      text: '写的字和附件都留着，连上后能接着发。换到「工作电脑」的话，附件会自动重新传。',
      go: '换到「工作电脑」',
      brief: '换一台',
    });
    expect(awaySaid({ ...p, files: 0 }).text).toBe(
      '写的都留着，连上后能接着发。',
    );
  });

  it('offers a new agent instead of a boss', () => {
    const s = awaySaid({
      device: '家里的电脑',
      boss: '小北',
      other: '',
      files: 1,
    });
    expect(s.title).toBe('小北在「家里的电脑」上，那台离线了');
    expect(s.text).toContain('改给新的 Agent 的话，附件会自动重新传');
    expect(s.go).toBe('改给新的 Agent');
  });

  it('offers nothing where nothing helps', () => {
    const all = awaySaid({ device: '家里的电脑', files: 0 });
    expect(all.title).toBe('你的设备都离线了');
    expect(all.go).toBeUndefined();
    const thing = awaySaid({
      device: '家里的电脑',
      thing: true,
      other: '工作电脑',
      files: 0,
    });
    expect(thing.text).toContain('现在换哪台都开始不了');
    expect(thing.go).toBeUndefined();
  });
});

describe('the bosses something new can be for', () => {
  const boss = (key: string, device: string, category_id: string, has = true) =>
    ({
      key,
      device,
      category: has ? { id: category_id } : undefined,
      task: { category_id },
    }) as unknown as Boss;
  const names = (list: Boss[], ...on: string[]) =>
    whomIn(list, (d) => on.includes(d)).map((b) => b.key);

  it('has those on a device that is away, but not where another one took over', () => {
    const list = [
      boss('a', 'home', 'work'),
      boss('b', 'box', 'personal'),
      boss('c', 'home', 'old', false),
    ];
    expect(names(list, 'box')).toEqual(['a', 'b']);
    const moved = [boss('a', 'home', 'work'), boss('a2', 'box', 'work')];
    expect(names(moved, 'box')).toEqual(['a2']);
    expect(names(moved)).toEqual(['a']);
    expect(names(moved, 'home', 'box')).toEqual(['a', 'a2']);
  });
});

describe('a request nobody heard the answer to', () => {
  it('may have arrived unless the device answered or was known to be off', () => {
    expect(unheard(0, 'Network request failed')).toBe(true);
    expect(unheard(502, '连不上这台设备：EOF')).toBe(true);
    expect(unheard(504, '这台设备没有响应')).toBe(true);
    expect(unheard(502, '这台设备现在离线')).toBe(false);
    expect(unheard(400, '请先写下要做的事')).toBe(false);
    expect(unheard(409, '这个任务已经创建过了')).toBe(false);
  });

  const request = {
    workdir: '/w',
    agent: 'claude-code',
    prompt: '把首页的列表改成可以折叠\n参考附件',
  } as CreateTaskRequest;
  const asked: Asked = {
    id: 'm1',
    device: 'home',
    message: request.prompt,
    request,
    before: ['t_old'],
  };
  const task = (id: string, over: Partial<DeviceTask> = {}): DeviceTask => ({
    ...aTask({ id, title: '把首页的列表改成可以折叠', workdir: '/w' }),
    device: 'home',
    key: `home/${id}`,
    ...over,
  });

  it('is found by what it asked for among the tasks that are new there', () => {
    const it_ = (...tasks: DeviceTask[]) => taskFrom(tasks, asked)?.id;
    expect(it_(task('t_old'), task('t_1'))).toBe('t_1');
    expect(it_(task('t_1', { workdir: '/w/.wt', worktree_of: '/w' }))).toBe(
      't_1',
    );
    for (const other of [
      task('t_old'),
      task('t_1', { device: 'box' }),
      task('t_1', { title: '别的事' }),
      task('t_1', { workdir: '/x' }),
      task('t_1', { agent: 'agy' }),
      task('t_1', { parent_task_id: 't_9' }),
    ])
      expect(it_(other)).toBeUndefined();
  });

  it('goes by the id where that is known, and by the start of a long title', () => {
    const known = { ...asked, task: 't_known' };
    expect(taskFrom([task('t_1')], known)).toBeUndefined();
    expect(taskFrom([task('t_known', { title: 'x' })], known)?.id).toBe(
      't_known',
    );
    const long = '很'.repeat(60);
    expect(
      taskFrom([task('t_1', { title: `${'很'.repeat(40)}…` })], {
        ...asked,
        request: { ...request, prompt: long },
      })?.id,
    ).toBe('t_1');
    expect(
      taskFrom([task('t_1')], { ...asked, request: undefined }),
    ).toBeUndefined();
  });

  it('is told of as far as is known', () => {
    const p = { device: '家里的电脑' };
    expect(askedSaid({ ...p, online: false }).title).toContain(
      '不知道收到没有',
    );
    expect(askedSaid({ ...p, online: true }).text).toContain('不会开出两份');
    expect(askedSaid({ ...p, online: false, found: true, had: true }).go).toBe(
      '打开任务',
    );
    expect(askedSaid({ ...p, online: true, had: true }).title).toContain(
      '已经收到过',
    );
    expect(askedSaid({ ...p, online: false, moved: true }).text).toContain(
      '可能会做两份',
    );
    expect(askedSaid({ ...p, online: true, boss: true }).text).toContain(
      '不会发两遍',
    );
  });
});

it('names the files that did not get there', () => {
  expect(unsentFiles([{ name: 'a.png', status: 'ready' }])).toBe('');
  expect(
    unsentFiles([
      { name: 'a.png', status: 'error' },
      { name: 'b.txt', status: 'ready' },
    ]),
  ).toBe('「a.png」没有传上去，重试或者移除后再开始');
});
