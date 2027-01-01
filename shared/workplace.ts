import { reposLabel } from './groupworktree';
import type { IconName } from './icons';
import type { DeviceTask } from './state';
import type { TaskGit } from './types';

// What can be done with the folder of a task; why is what keeps that from being done now.
export type PlaceAct = 'finder' | 'files' | 'terminal';
export type PlaceDo = {
  act: PlaceAct;
  label: string;
  icon: IconName;
  why?: string;
};

// Where a task works, in the words both clients use for it (decision 0293).
export type Workplace = {
  device: string;
  // How that device is: this very one, another, or away; '' where there is nothing to say.
  how: string;
  icon: IconName;
  // Missing for a conversation, which belongs to no project.
  project?: string;
  // '' while there is none, or it is not known.
  branch: string;
  // What to copy for it; missing where that is not one name.
  copy?: string;
  // What kind of folder it is, what those who know git call that, and what it means.
  kind: string;
  tag?: string;
  about: string;
  path: string;
  acts: PlaceDo[];
};

export const placeTitle = '在哪里做';
export const goneText = '文件夹已经不在了';

// knownGit is what is known of its branch before its device was asked: the one that was made for it.
export const knownGit = (t: DeviceTask): TaskGit | null =>
  t.branch ? { branch: t.branch, worktree: !!t.worktree_of } : null;

export const kindOf = (task: DeviceTask, git: TaskGit | null): string =>
  task.chat
    ? '对话文件夹'
    : git?.worktree || task.worktree_of
      ? '单独的文件夹'
      : '项目主文件夹';

// A conversation loses its folder when it is archived; of others it only shows once they are opened.
const isGone = (t: DeviceTask) => !!t.chat && !!t.archived;

const aboutOf = (task: DeviceTask, git: TaskGit | null, project: string) =>
  isGone(task)
    ? `${goneText}，归档时一起删掉的。`
    : task.chat
      ? '这段对话自己的文件夹，不属于哪个项目。'
      : task.worktree_of && task.work
        ? `工作「${task.work.title}」里改 ${project} 的那一份，几个任务共用，一次只有一个在改。合并后才进 ${project}。`
        : task.worktree_of
          ? `从 ${project} 另外拿出来的一份。改动先留在这里，合并后才进 ${project}。`
          : // The user made it one themselves: there is nothing it was taken from that Rift knows of.
            git?.worktree
            ? `${project} 本来就是另外拿出来的一份，直接改的就是它。`
            : `直接改的就是 ${project} 本身，没有另外留一份。`;

export function workplace(p: {
  task: DeviceTask;
  git: TaskGit | null;
  // What its project is called.
  project: string;
  deviceName: string;
  online: boolean;
  // The device is the one the client runs on; a phone and a browser run on none of them.
  here: boolean;
  server?: boolean;
  me: string;
  phone?: boolean;
  web?: boolean;
}): Workplace {
  const { task, git, online, phone } = p;
  const off = (what: string) =>
    isGone(task)
      ? { why: goneText }
      : online
        ? {}
        : { why: phone ? `设备离线，连上后才能${what}` : '设备离线' };
  // The terminal is for the device's owner only; riftd refuses anybody else.
  const own = !task.created_by || task.created_by === p.me;
  return {
    device: p.deviceName,
    how: p.here
      ? '这台电脑'
      : !online
        ? '离线'
        : phone || p.web
          ? ''
          : '另一台设备',
    icon: p.here || !p.server ? 'laptop' : 'server',
    ...(task.chat ? {} : { project: p.project }),
    branch: git?.repos?.length
      ? reposLabel(git.repos)
      : git?.commit
        ? `不在分支上（${git.commit}）`
        : (git?.branch ?? ''),
    ...(git?.branch || git?.commit ? { copy: git.branch || git.commit } : {}),
    kind: kindOf(task, git),
    ...(kindOf(task, git) === '单独的文件夹' ? { tag: 'worktree' } : {}),
    about: aboutOf(task, git, p.project),
    path: task.workdir,
    acts: [
      ...(p.here && !isGone(task)
        ? [{ act: 'finder', label: '在访达中打开', icon: 'folder' } as const]
        : []),
      {
        act: 'files',
        label: phone ? '看文件' : '在右侧看文件',
        icon: 'list',
        ...off('看'),
      },
      ...(own
        ? [
            {
              act: 'terminal',
              label: phone ? '打开终端' : '在右侧打开终端',
              icon: 'terminal',
              ...off('用'),
            } as const,
          ]
        : []),
    ],
  };
}

// placeLine names the parts of it from the outside in, for a line with little room.
export const placeLine = (w: Workplace): string[] => [
  w.how === '离线' ? `${w.device}（离线）` : w.device,
  ...(w.project === undefined ? [] : [w.project]),
  w.kind,
];
