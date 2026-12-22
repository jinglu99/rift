import {
  type Place,
  placeKey,
  placesOf,
  sameProjects,
} from '../../shared/sameproject';
import type { ListedProject } from '../../shared/projects';
import type { ProjectGroup } from '../../shared/types';
import type { MenuEntry } from './Menu';

const sameName = (a: ListedProject, b: ListedProject) =>
  a.name.toLowerCase() === b.name.toLowerCase();

// groupSetting is what a project's page says and offers about who task lists show it together with (decision 0130).
export function groupSetting(p: {
  project: ListedProject;
  device: string;
  // The way to group chosen on the page, which may not be saved yet.
  group: ProjectGroup;
  projects: Record<string, ListedProject[] | undefined>;
  order: string[];
  // This device's own id, by which other devices store its projects.
  self: string;
  deviceName: (device: string) => string;
  onPick: (group: ProjectGroup) => void;
}): { label: string; hint: string; menu: MenuEntry[] } {
  const { project, group } = p;
  const places = placesOf([], {
    ...p.projects,
    [p.device]: p.projects[p.device]?.map((x) =>
      x.path === project.path ? { ...x, group } : x,
    ),
  });
  const key = (x: Place) => placeKey(x.device, x.path);
  const own = placeKey(p.device, project.path);
  const named = (x: Place) =>
    `${x.device ? `${p.deviceName(x.device)} ` : '本机'}的 ${x.project?.name}`;
  const and = (list: Place[]) =>
    `和${list[0].device ? ' ' : ''}${list.map(named).join('、')}`;
  const isTarget = (x: Place) =>
    group.mode === 'with' &&
    (x.device || p.self) === group.device_id &&
    x.path === group.path;
  const others = (
    sameProjects(places, p.order, p.self).get(own)?.places ?? []
  ).filter((x) => key(x) !== own);

  const target = places.find(isTarget);
  let label = '单独一组';
  if (group.mode === 'with')
    label = target
      ? `${and([target])} 一组`
      : '指定的项目找不到了，先按自动处理';
  if (group.mode === 'auto') {
    const more = others.length > 2 ? ` 等 ${others.length} 个项目` : ' ';
    label = others.length
      ? `自动：${and(others.slice(0, 2))}${more}一组`
      : '自动：没有和别的项目合成一组';
  }

  let why = '';
  if (group.mode === 'auto')
    why = project.repo
      ? `按 git 仓库 ${[project.repo, project.repo_dir].filter(Boolean).join('/')} 认出来的。`
      : '这个项目没有远程 git 仓库，按名称认。';
  if (group.mode === 'alone' && others.length)
    why = `${others.map(named).join('、')} 指定了和它一组。`;

  const likely = (x: Place) =>
    !!x.project &&
    (sameName(x.project, project) ||
      (!!project.repo &&
        x.project.repo === project.repo &&
        (x.project.repo_dir ?? '') === (project.repo_dir ?? '')));
  const choices = places
    .filter((x) => key(x) !== own && (x.device || p.self))
    .sort(
      (a, b) =>
        Number(likely(b)) - Number(likely(a)) ||
        p.order.indexOf(a.device) - p.order.indexOf(b.device) ||
        (a.project?.name ?? '').localeCompare(b.project?.name ?? ''),
    );
  return {
    label,
    hint: `${why}只影响列表怎么分组，每台设备的项目设置还是各管各的。`,
    menu: [
      {
        label: '自动',
        hint: '先看 git 仓库是不是同一个，看不出来的再比名称',
        checked: group.mode === 'auto',
        onPick: () => p.onPick({ mode: 'auto' }),
      },
      {
        label: '单独一组',
        hint: '不和任何项目合并',
        checked: group.mode === 'alone',
        onPick: () => p.onPick({ mode: 'alone' }),
      },
      ...(choices.length ? [{ heading: '指定和这个项目一组' }] : []),
      ...choices.map((x) => ({
        label: `${x.project?.name} · ${x.device ? p.deviceName(x.device) : '本机'}`,
        path: x.path,
        project: x.project?.name,
        checked: isTarget(x),
        onPick: () =>
          p.onPick({
            mode: 'with',
            device_id: x.device || p.self,
            path: x.path,
          }),
      })),
    ],
  };
}
