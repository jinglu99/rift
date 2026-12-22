import { archiveAll } from '../../shared/archive';
import { type Place, placeKey, taskDir } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { MenuEntry, MenuItem } from './Menu';

export type ProjectMenu = {
  tasks: DeviceTask[];
  // The folders of the project that show, on whichever devices (decision 0130).
  places: Place[];
  me: string;
  web: boolean;
  online: (device: string) => boolean;
  deviceName: (device: string) => string;
  muted: ReadonlySet<string>;
  onSettings: (p: Place) => void;
  onNew: (p: Place) => void;
  onSearch: () => void;
  onShowInFinder: (p: Place) => void;
  onCopy: (p: Place) => void;
  onMute: (places: Place[], on: boolean) => void;
  onArchiveAll: () => void;
  onHide: (places: Place[]) => void;
};

// newIn is where a new task of the project goes at first: the device that is online and used it last.
export function newIn(
  p: Pick<ProjectMenu, 'tasks' | 'places' | 'online'>,
): Place | undefined {
  const last = (x: Place) =>
    Math.max(
      0,
      Date.parse(x.project?.last_used_at ?? '') || 0,
      ...p.tasks
        .filter((t) => t.device === x.device && taskDir(t) === x.path)
        .map((t) => Date.parse(t.created_at)),
    );
  return p.places
    .filter((x) => x.project && p.online(x.device))
    .sort((a, b) => last(b) - last(a))[0];
}

export const isMuted = (places: Place[], muted: ReadonlySet<string>) =>
  places.length > 0 &&
  places.every((p) => muted.has(placeKey(p.device, p.path)));

// projectMenu acts on the project on every device it shows; what differs between them asks which one first.
export function projectMenu(p: ProjectMenu): MenuEntry[] {
  const pick = (
    item: Omit<MenuItem, 'onPick' | 'sub'>,
    places: Place[],
    onPick: (x: Place) => void,
    blocked: (x: Place) => string | undefined = () => undefined,
  ): MenuItem => {
    if (places.length === 1) {
      const why = blocked(places[0]);
      return {
        ...item,
        onPick: () => onPick(places[0]),
        disabled: why !== undefined,
        hint: why,
      };
    }
    return {
      ...item,
      sub: places.map((x) => {
        const why = blocked(x);
        return {
          label: p.deviceName(x.device),
          icon: x.device ? 'server' : 'laptop',
          path: x.path,
          onPick: () => onPick(x),
          disabled: why !== undefined,
          hint: why,
        };
      }),
    };
  };
  const offline = (x: Place) => (p.online(x.device) ? undefined : '设备离线');
  const projects = p.places.filter((x) => x.project);
  const here = projects.filter((x) => x.device === '');
  const start = newIn(p);
  const muted = isMuted(p.places, p.muted);
  const all = archiveAll(p.tasks, p.places, p.me, p.online).tasks.length;
  const out: MenuEntry[] = [
    pick(
      { label: '项目设置', icon: 'settings' },
      projects,
      p.onSettings,
      offline,
    ),
    {
      label: '新建任务',
      icon: 'pen',
      onPick: () => start && p.onNew(start),
      disabled: !start,
      hint: start ? undefined : '设备离线',
    },
    { label: '搜索任务', icon: 'search', onPick: p.onSearch },
  ];
  if (!p.web)
    out.push(
      here.length
        ? pick(
            { label: '在访达中打开', icon: 'folder' },
            here,
            p.onShowInFinder,
          )
        : {
            label: '在访达中打开',
            icon: 'folder',
            disabled: true,
            hint: '项目在另一台设备上',
          },
    );
  out.push(
    pick({ label: '复制路径', icon: 'copy' }, p.places, p.onCopy),
    {
      label: muted ? '取消免打扰' : '消息免打扰',
      icon: muted ? 'bell' : 'bell-off',
      onPick: () => p.onMute(p.places, !muted),
    },
    {
      label: '归档所有任务',
      icon: 'archive',
      onPick: p.onArchiveAll,
      disabled: all === 0,
      hint: all === 0 ? '没有能归档的任务' : undefined,
    },
    {
      label: '隐藏项目',
      icon: 'eye-off',
      onPick: () => p.onHide(p.places),
    },
  );
  return out;
}
