import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { DeviceTask } from '../../shared/state';
import type { TaskGit } from '../../shared/types';
import { placeLine, workplace } from '../../shared/workplace';
import { type PlaceFacts, PlaceText, Places, Workplace } from './Workplace';

const task = (over: Partial<DeviceTask> = {}) =>
  ({
    id: 't1',
    key: '/t1',
    device: '',
    workdir: '/me/rift',
    ...over,
  }) as DeviceTask;
const tree = task({
  workdir: '/me/Rift/worktrees/rift-1a2b3c/fix-x',
  worktree_of: '/me/rift',
  branch: 'fix/x',
});
const facts: PlaceFacts = {
  project: 'rift',
  deviceName: '书房 Mac',
  online: true,
  server: false,
  me: 'me',
};
type Ask = Parameters<typeof workplace>[0];
const where = (t: DeviceTask, over: Partial<Ask> = {}) =>
  workplace({ task: t, git: null, ...facts, here: t.device === '', ...over });
const acts = (t: DeviceTask, over: Partial<Ask> = {}) =>
  where(t, over).acts.map((a) => (a.why ? `(${a.label}：${a.why})` : a.label));

describe('where a task works', () => {
  it('is a folder of its own that was taken from the project', () => {
    expect(
      where(tree, { git: { branch: 'fix/x', worktree: true } }),
    ).toMatchObject({
      device: '书房 Mac',
      how: '这台电脑',
      project: 'rift',
      branch: 'fix/x',
      copy: 'fix/x',
      kind: '单独的文件夹',
      tag: 'worktree',
      about: '从 rift 另外拿出来的一份。改动先留在这里，合并后才进 rift。',
      path: tree.workdir,
    });
  });

  it('is the project itself, or one the user took out themselves', () => {
    expect(where(task())).toMatchObject({
      kind: '项目主文件夹',
      about: '直接改的就是 rift 本身，没有另外留一份。',
      branch: '',
    });
    expect(where(task()).tag).toBe(undefined);
    const own = where(task(), { git: { branch: 'x', worktree: true } });
    expect(own).toMatchObject({ kind: '单独的文件夹', tag: 'worktree' });
    expect(own.about).not.toContain('合并后');
  });

  it('is of no project for a conversation', () => {
    const w = where(task({ chat: true, workdir: '/me/chats/1' }));
    expect(w.kind).toBe('对话文件夹');
    expect('project' in w).toBe(false);
    expect(placeLine(w)).toEqual(['书房 Mac', '对话文件夹']);
  });

  it('says the branches of a group together, and that there is none', () => {
    const repos = [
      { name: 'api', branch: 'rift/x' },
      { name: 'web', branch: 'rift/x' },
    ];
    const group = where(tree, { git: { worktree: true, repos } });
    expect(group.branch).toBe('2 个仓库 · rift/x');
    expect(group.copy).toBe(undefined);
    const none = where(task(), { git: { commit: 'abc1234', worktree: false } });
    expect(none).toMatchObject({
      branch: '不在分支上（abc1234）',
      copy: 'abc1234',
    });
  });

  it('opens in the file manager only on this computer', () => {
    expect(acts(tree)).toEqual([
      '在访达中打开',
      '在右侧看文件',
      '在右侧打开终端',
    ]);
    const there = task({ device: 'box' });
    expect(where(there).how).toBe('另一台设备');
    expect(acts(there)).toEqual(['在右侧看文件', '在右侧打开终端']);
    expect(where(there, { web: true }).how).toBe('');
  });

  it('can be read but not opened while its device is away', () => {
    const there = task({ device: 'box' });
    const w = where(there, { online: false });
    expect(w).toMatchObject({ how: '离线', path: '/me/rift' });
    expect(acts(there, { online: false })).toEqual([
      '(在右侧看文件：设备离线)',
      '(在右侧打开终端：设备离线)',
    ]);
    expect(acts(there, { online: false, phone: true })).toEqual([
      '(看文件：设备离线，连上后才能看)',
      '(打开终端：设备离线，连上后才能用)',
    ]);
    expect(placeLine(w)).toEqual(['书房 Mac（离线）', 'rift', '项目主文件夹']);
  });

  it('is gone once a conversation is archived, with nothing left to open', () => {
    const over = task({ chat: true, archived: true, workdir: '/me/chats/1' });
    expect(where(over).about).toContain('文件夹已经不在了');
    expect(where(over).path).toBe('/me/chats/1');
    expect(acts(over)).toEqual([
      '(在右侧看文件：文件夹已经不在了)',
      '(在右侧打开终端：文件夹已经不在了)',
    ]);
  });

  it('gives no terminal for a task of somebody else', () => {
    expect(acts(task({ created_by: 'amy' }))).not.toContain('在右侧打开终端');
    expect(acts(task({ created_by: 'me' }))).toContain('在右侧打开终端');
  });
});

describe('the top of a task', () => {
  const show = (t: DeviceTask, git: TaskGit | null) =>
    renderToStaticMarkup(
      <Places.Provider value={{ of: () => facts, open: () => {} }}>
        <Workplace task={t} git={git} />
      </Places.Provider>,
    );

  it('names the device, the project and the kind of folder, then the branch', () => {
    const out = show(tree, { branch: 'fix/x', worktree: true });
    expect(out).toContain('在哪里做：书房 Mac，rift，单独的文件夹');
    expect(out).toContain('当前分支：fix/x');
    expect(out).not.toContain('工作区');
  });

  it('shows no branch outside git, and the commit when on none', () => {
    expect(show(task(), { worktree: false })).not.toContain('分支');
    expect(show(task(), { commit: 'abc1234', worktree: false })).toContain(
      '不在分支上（abc1234）',
    );
  });

  it("sums up the branches of a project group's repositories", () => {
    const out = show(tree, {
      worktree: true,
      repos: [
        { name: 'api', branch: 'rift/x' },
        { name: 'web', branch: 'rift/x' },
      ],
    });
    expect(out).toContain('2 个仓库 · rift/x');
    expect(out).not.toContain('当前分支');
  });
});

describe('the card', () => {
  const card = (over: Partial<Ask>, failed = '') =>
    renderToStaticMarkup(
      <PlaceText w={where(tree, over)} failed={failed} onAct={() => {}} />,
    );

  it('keeps the path to be copied while nothing can be opened', () => {
    const out = card({ here: false, online: false });
    expect(out).toContain(tree.workdir);
    expect(out).toMatch(/<button><svg[^>]*>.*?<\/svg>复制<\/button>/);
    expect(out.match(/disabled=""/g)).toHaveLength(2);
  });

  it('says that the folder is gone, with its path still there', () => {
    const out = card({}, '文件夹已经不在了');
    expect(out).toContain('文件夹已经不在了');
    expect(out).toContain(tree.workdir);
  });
});
