import type { DeviceSettings, UpdateBusy, UpdateStatus } from './types';

// How a device updates itself, and what is said of it on every client (decision 0172).
export const autoUpdates = (s: DeviceSettings) => s.auto_update !== false;

export const wayLabel = '更新方式';
export const ways = [
  { value: 'auto', label: '空闲时自动更新' },
  { value: 'manual', label: '手动更新' },
] as const;

// updateText is the line about the version a device runs and the one it could run.
export function updateText(version: string, u: UpdateStatus): string {
  const rest = {
    off: '',
    checking: '正在检查',
    current: '已是最新',
    available: `有新版本 ${u.latest}${u.size ? `（${Math.max(1, Math.round(u.size / 1e6))} MB）` : ''}`,
    downloading: `正在下载 ${u.latest}`,
    waiting: u.busy
      ? `${u.latest} 已准备好，等手上的事做完`
      : `${u.latest} 已准备好`,
    ready: `${u.latest} 已准备好`,
    installing: `正在更新到 ${u.latest}`,
    failed: u.error,
  }[u.state];
  return rest ? `${version} · ${rest}` : version;
}

// Only a phone asks before it downloads, on a network where that costs the user data.
export type UpdateAction = 'check' | 'download' | 'install' | 'retry';

export const actionLabel: Record<UpdateAction, string> = {
  check: '检查更新',
  download: '下载',
  install: '立即更新',
  retry: '重试',
};

export function updateAction(u: UpdateStatus): UpdateAction | null {
  switch (u.state) {
    case 'current':
      return 'check';
    case 'available':
      return 'download';
    case 'waiting':
    case 'ready':
      return 'install';
    case 'failed':
      return 'retry';
    default:
      return null;
  }
}

export const cutOffTitle = '现在更新会中断正在进行的事';

// busyText lists what updating now would cut off; empty when nothing would be.
export function busyText(b: UpdateBusy): string {
  return [
    b.tasks && `${b.tasks} 个任务没做完`,
    b.background && `${b.background} 个后台命令或子 Agent 在运行`,
    b.side_questions && `${b.side_questions} 个侧边追问还没答完`,
    b.hosted && '其他设备正在用这台的 Agent',
    b.relays && '正在替其他设备转发模型请求',
    b.installs && '正在安装 Agent',
    b.clones && `${b.clones} 个仓库正在下载`,
    b.terminals && `${b.terminals} 个终端开着`,
  ]
    .filter(Boolean)
    .join('，');
}

// Updating is an update a device said it is at: it goes away for a moment, which is no failure.
export type Updating = { to: string; since: number };

// updatingFrom is what an answer of the device says of that; one that is not installing is not, or no longer, updating.
export const updatingFrom = (u: UpdateStatus, now: number): Updating | null =>
  u.state === 'installing' ? { to: u.latest ?? '', since: now } : null;

export function stillUpdating(
  at: Updating | null,
  version: string | undefined,
  now: number,
): boolean {
  return !!at && version !== at.to && now - at.since <= 120_000;
}
