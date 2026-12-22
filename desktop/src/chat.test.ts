import { describe, expect, it } from 'vitest';
import {
  CHAT,
  chatArchivePrompt,
  chatFolderUsers,
  chatGroup,
  chatReadOnly,
  defaultPick,
  taskPlace,
} from '../../shared/chat';
import { groupTasks, type DeviceTask } from '../../shared/state';
import type { Project, Task } from '../../shared/types';

const task = (
  device: string,
  id: string,
  workdir: string,
  updated: string,
  extra: Partial<Task> = {},
): DeviceTask => ({
  id,
  title: id,
  agent: 'claude-code',
  workdir,
  permission_mode: 'ask',
  status: 'idle',
  agent_session_id: '',
  model: '',
  created_at: `2026-12-14T${updated}:00Z`,
  updated_at: `2026-12-14T${updated}:00Z`,
  last_seq: 0,
  last_error: '',
  device,
  key: device ? `${device}/${id}` : id,
  ...extra,
});

const names: Record<string, string> = { '': '本机', nA: 'mbp' };
const name = (d: string) => names[d] ?? d;
const chat = (device: string, id: string, updated: string, extra = {}) =>
  task(device, id, `/home/u/Rift/对话/${id}`, updated, {
    chat: true,
    ...extra,
  });

describe('chatGroup', () => {
  it('gathers chats from every device, newest first, with device names', () => {
    const g = chatGroup(
      [
        chat('', 'c1', '08:00'),
        task('', 't1', '/w', '09:00'),
        chat('nA', 'c2', '10:00', { status: 'waiting' }),
      ],
      name,
    );
    expect(g?.name).toBe('对话');
    expect(g?.tasks.map((t) => [t.id, t.deviceName])).toEqual([
      ['c2', 'mbp'],
      ['c1', '本机'],
    ]);
    expect(g?.waiting).toBe(1);
  });

  it('is absent without chats', () => {
    expect(chatGroup([task('', 't1', '/w', '09:00')], name)).toBeNull();
  });
});

describe('groupTasks leaves chats out', () => {
  it('keeps chats out of device and project groups, even under a project folder', () => {
    const groups = groupTasks(
      [
        task('', 't1', '/home/u', '09:00'),
        task('', 'c1', '/home/u', '10:00', { chat: true }),
        chat('nA', 'c2', '10:00'),
      ],
      [],
      name,
      (_d, w) => (w === '/home/u' ? '主目录' : undefined),
    );
    expect(
      groups.map((g) => [g.name, g.dirs.map((d) => d.tasks.map((t) => t.id))]),
    ).toEqual([['本机', [['t1']]]]);
  });
});

describe('defaultPick', () => {
  const projects: Project[] = [
    {
      name: 'rift',
      path: '/w/rift',
      last_used_at: '2026-12-14T09:00:00Z',
    } as Project,
  ];
  it('picks the chat when the latest new task on that device was a chat', () => {
    expect(
      defaultPick(
        [task('', 't1', '/w/rift', '09:00'), chat('', 'c1', '10:00')],
        '',
        projects,
      ),
    ).toBe(CHAT);
  });
  it('picks the recent project when it was used after the last chat', () => {
    expect(
      defaultPick(
        [chat('', 'c1', '08:00'), chat('nA', 'c2', '11:00')],
        '',
        projects,
      ),
    ).toBe('/w/rift');
  });
  it('picks the recent project when the device has no tasks', () => {
    expect(defaultPick([], '', projects)).toBe('/w/rift');
  });
  it('picks the chat when the device has no projects', () => {
    expect(defaultPick([], '', [])).toBe(CHAT);
  });
});

describe('chat archive and read-only', () => {
  it('warns that the folder goes away', () => {
    expect(chatArchivePrompt('/home/u/Rift/对话/x')).toBe(
      '归档会删除这个对话的文件夹（/home/u/Rift/对话/x），Agent 做出来的文件会一起删掉。归档后只能查看聊天记录，不能再发消息。',
    );
  });
  it('keeps a folder other chats still use', () => {
    expect(chatArchivePrompt('/home/u/Rift/chats/x', '2 个对话')).toBe(
      '还有 2 个对话在用这个文件夹（/home/u/Rift/chats/x），文件夹会保留。归档后只能查看聊天记录，不能再发消息。',
    );
  });
  it('says who else on the same device needs the folder', () => {
    const src = chat('', 'src', '08:00', { workdir: '/r/c1' });
    const chats = [
      src,
      chat('', 'fork', '08:01', { workdir: '/r/c1' }),
      chat('', 'old fork', '08:02', { workdir: '/r/c1', archived: true }),
      chat('', 'other', '08:03', { workdir: '/r/c2' }),
      chat('nB', 'elsewhere', '08:04', { workdir: '/r/c1' }),
    ];
    const projects = [
      task('', 'in it', '/r/c1', '08:05'),
      task('', 'inside it', '/r/c1/app', '08:06'),
      task('', 'worktree of it', '/w/1', '08:07', { worktree_of: '/r/c1' }),
      task('', 'archived', '/r/c1', '08:08', { archived: true }),
      task('', 'only looks like it', '/r/c10', '08:09'),
      task('nB', 'elsewhere too', '/r/c1', '08:10'),
    ];
    expect(chatFolderUsers([src], src)).toBe('');
    expect(chatFolderUsers(chats, src)).toBe('1 个对话');
    expect(chatFolderUsers([src, ...projects], src)).toBe('3 个任务');
    expect(chatFolderUsers([...chats, ...projects], src)).toBe(
      '1 个对话和 3 个任务',
    );
  });
  it('is read-only only for archived chats', () => {
    expect(chatReadOnly(chat('', 'c', '08:00', { archived: true }))).toBe(true);
    expect(chatReadOnly(chat('', 'c', '08:00'))).toBe(false);
    expect(chatReadOnly(task('', 't', '/w', '08:00', { archived: true }))).toBe(
      false,
    );
  });
});

describe('taskPlace', () => {
  it('labels chats with the device and projects with device and project', () => {
    expect(taskPlace(chat('nA', 'c', '08:00'), name)).toBe('对话 · mbp');
    expect(
      taskPlace(task('nA', 't', '/w/rift', '08:00'), name, () => 'rift'),
    ).toBe('mbp · rift');
    expect(taskPlace(task('', 't', '/w/other', '08:00'), name)).toBe(
      '本机 · other',
    );
  });
});
