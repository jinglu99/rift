import { describe, expect, it } from 'vitest';
import type { DeviceTask } from '../../shared/state';
import type { Task } from '../../shared/types';
import { type BulkCalls, runBulk } from '../../shared/bulkrun';
import type { DeleteOptions } from '../../shared/routes';
import { aTask } from './testtask';

const t = (id: string, over: Partial<Task> = {}, device = ''): DeviceTask => ({
  ...aTask({ id, title: id, workdir: `/w/${id}`, ...over }),
  device,
  key: device ? `${device}/${id}` : id,
});

type Answer = Awaited<ReturnType<BulkCalls['deleteTask']>>;
const gone: Answer = { ok: true, status: 200, data: {} };

// fake answers every request the way answers says by task id, and writes down what was asked.
function fake(answers: Record<string, Answer> = {}) {
  const asked: string[] = [];
  const calls: BulkCalls = {
    deleteTask: async (device, id, opt?: DeleteOptions) => {
      asked.push(`delete ${device}/${id} ${JSON.stringify(opt)}`);
      return answers[id] ?? gone;
    },
    setArchived: async (device, id, archived, deleteWorktree) => {
      asked.push(`archive ${device}/${id} ${archived} ${deleteWorktree}`);
      return id in answers && !answers[id].ok
        ? answers[id]
        : { ok: true, status: 200, data: aTask({ id }) };
    },
  };
  return { asked, calls };
}

describe('runBulk', () => {
  it('deletes each one, with its worktree only where that was agreed, and never the changes in it', async () => {
    const { asked, calls } = fake();
    const tree = t('2', { worktree_of: '/me/rift' }, 'd1');
    const steps: number[] = [];
    const r = await runBulk(
      calls,
      'delete',
      { take: [t('1'), tree], skipped: ['正在运行'] },
      (x) => x === tree,
      (n) => steps.push(n),
    );
    expect(asked.sort()).toEqual([
      'delete /1 {"worktree":false,"keepDirty":true}',
      'delete d1/2 {"worktree":true,"keepDirty":true}',
    ]);
    expect(steps).toEqual([1, 2]);
    // What was left out was said before.
    expect(r).toEqual({
      verb: 'delete',
      text: '删掉了 2 个。',
      done: ['1', 'd1/2'],
      failed: {},
      left: [],
    });
  });

  it('goes on past what fails and says why, by task', async () => {
    const { calls } = fake({
      busy: {
        ok: false,
        status: 409,
        error: '后台还有命令',
        data: { error: '后台还有命令', code: 'background_running' },
      },
      // Another client was first.
      gone: { ok: false, status: 404, error: '任务不存在' },
      old: { ok: false, status: 405, error: 'Method Not Allowed' },
    });
    const r = await runBulk(
      calls,
      'delete',
      { take: ['busy', 'gone', 'old', 'fine'].map((id) => t(id)), skipped: [] },
      () => false,
      () => {},
    );
    expect(r.done.sort()).toEqual(['fine', 'gone']);
    expect(r.failed).toEqual({
      busy: '后台还有命令在运行',
      old: '这台设备的 Rift 版本太旧，更新后才能用',
    });
    expect(r.text).toBe(
      '删掉了 2 个，2 个没删掉：后台还有命令在运行（1 个），这台设备的 Rift 版本太旧，更新后才能用（1 个）。',
    );
  });

  it('names the folders that are still there', async () => {
    const { calls } = fake({
      '1': {
        ok: true,
        status: 200,
        data: { worktree: { state: 'kept', reason: '里面有没提交的改动' } },
      },
    });
    const r = await runBulk(
      calls,
      'delete',
      { take: [t('1', { worktree_of: '/r' }), t('2')], skipped: [] },
      () => true,
      () => {},
    );
    expect(r.left).toEqual([
      '「1」删掉了，worktree 目录 /w/1 留着：里面有没提交的改动',
    ]);
  });

  // Every fork of a chat works in its folder, and riftd deletes them one after the other.
  it.each([
    ['last', ['kept', 'kept', 'deleted']],
    ['before the other answers', ['deleted', 'kept', 'kept']],
  ] as const)(
    'says nothing of a folder that went with one of them: %s',
    async (_, states) => {
      const kept = { state: 'kept', reason: '还有 1 个对话在用' } as const;
      const { calls } = fake(
        Object.fromEntries(
          states.map((s, i) => [
            `${i}`,
            {
              ok: true,
              status: 200,
              data: {
                chat_folder: s === 'kept' ? kept : { state: 'deleted' },
              },
            },
          ]),
        ),
      );
      const chat = (id: string, device = '') =>
        t(id, { chat: true, workdir: '/me/chats/1' }, device);
      const run = (take: DeviceTask[]) =>
        runBulk(
          calls,
          'delete',
          { take, skipped: [] },
          () => false,
          () => {},
        );
      const forks = states.map((_, i) => chat(`${i}`));
      expect((await run(forks)).left).toEqual([]);
      // The same path on another device is another folder, named once however many used it.
      const stays = states.findIndex((s) => s === 'kept');
      expect(
        (await run([...forks, chat(`${stays}`, 'd1'), chat('1', 'd1')])).left,
      ).toHaveLength(1);
    },
  );

  it('archives and brings back without touching worktrees, and says what it skipped', async () => {
    const { asked, calls } = fake({
      '2': { ok: false, status: 409, error: '正在运行' },
    });
    const r = await runBulk(
      calls,
      'archive',
      { take: [t('1', { worktree_of: '/r' }), t('2')], skipped: ['已经归档'] },
      () => true,
      () => {},
    );
    expect(asked).toEqual([
      'archive /1 true undefined',
      'archive /2 true undefined',
    ]);
    expect(r).toEqual({
      verb: 'archive',
      text: '归档了 1 个，1 个没归档：正在运行。跳过 1 个：已经归档。',
      done: ['1'],
      failed: { '2': '正在运行' },
      left: [],
    });
    await runBulk(
      calls,
      'unarchive',
      { take: [t('3')], skipped: [] },
      () => true,
      () => {},
    );
    expect(asked[2]).toBe('archive /3 false undefined');
  });
});
