import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { DeviceTask } from '../../shared/state';
import type { TaskGit } from '../../shared/types';
import { Workplace } from './Workplace';

const task = (over: Partial<DeviceTask> = {}) =>
  ({
    id: 't1',
    key: '/t1',
    device: '',
    workdir: '/me/rift',
    ...over,
  }) as DeviceTask;
const show = (t: DeviceTask, git: TaskGit | null, here = true) =>
  renderToStaticMarkup(
    <Workplace
      task={t}
      deviceName="Work"
      git={git}
      here={here}
      disabled={false}
      onOpen={() => {}}
    />,
  );

describe('Workplace', () => {
  it('names the device, the project folder and its branch', () => {
    const out = show(task(), { branch: 'dev', worktree: false });
    expect(out).toContain('Work');
    expect(out).toContain('aria-label="打开项目目录 rift"');
    expect(out).toContain('当前分支：dev');
    expect(out).toContain('点击在访达中打开');
    expect(out).not.toContain('工作区');
  });

  it('marks a worktree, whether Rift made it or it was found on disk', () => {
    const dir = '/me/Rift/worktrees/rift-1a2b3c/fix-x';
    for (const out of [
      show(task({ workdir: dir, worktree_of: '/me/rift' }), null),
      show(task({ workdir: dir }), { branch: 'fix/x', worktree: true }),
    ]) {
      expect(out).toContain('aria-label="打开工作区 fix-x"');
      expect(out).toContain(`工作区：${dir}`);
    }
  });

  it('opens in the files panel when the folder is on another device', () => {
    expect(show(task(), null, false)).toContain('点击在右侧文件浏览器里打开');
  });

  it('shows no branch outside git, and the commit when on none', () => {
    expect(show(task(), { worktree: false })).not.toContain('分支');
    expect(show(task(), { commit: 'abc1234', worktree: false })).toContain(
      '不在分支上（abc1234）',
    );
    expect(show(task({ chat: true }), null)).toContain('打开对话文件夹 rift');
  });

  it("sums up the branches of a project group's repositories", () => {
    const out = show(task({ worktree_of: '/me/dev' }), {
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
