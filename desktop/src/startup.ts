import type { Connection } from './stream';
import type { InstallReason, ServiceState } from './service';

export type BootStep = {
  label: string;
  state: 'done' | 'active' | 'pending' | 'failed';
  note?: string;
};

export type Boot = {
  failed: boolean;
  title: string;
  subtitle: string;
  steps: BootStep[];
  detail?: string;
};

const action: Record<InstallReason, string> = {
  missing: '安装后台服务',
  moved: '重新登记后台服务',
  stopped: '启动后台服务',
  outdated: '换成新版后台服务',
};

const why = (reason: InstallReason, version: string) =>
  ({
    missing: '第一次在这台电脑上用 Rift，正在安装后台服务',
    moved: 'Rift 换了安装位置，正在重新登记后台服务',
    stopped: '后台服务没在运行，正在启动它',
    outdated: `Rift 刚升级到 ${version}，正在换上新版后台服务`,
  })[reason];

const seconds = (ms: number) => Math.floor(ms / 1000);

const FOUND = '找到后台服务';
const CONNECT = '连接本机';
const NEEDED = 'Rift 要靠这台电脑上的后台服务运行任务';

// boot describes the startup page, or null once this device's riftd has answered the event stream.
export function boot(o: {
  web: boolean;
  service: ServiceState;
  connection: Connection;
  everConnected: boolean;
  accountKnown: boolean;
  now: number;
}): Boot | null {
  const { service: s } = o;
  // The web waits for the account too: without it the app would show for a moment before the login page.
  if (s.state === 'ready' && o.everConnected && (!o.web || o.accountKnown))
    return null;
  if (o.web) {
    const down = s.state === 'ready' && o.connection === 'down';
    return down
      ? {
          failed: true,
          title: '连不上 Rift 服务端',
          subtitle: '请检查网络，Rift 会自动重连',
          steps: [],
        }
      : { failed: false, title: '正在连接 Rift', subtitle: '', steps: [] };
  }
  if (s.state === 'starting') {
    if (!s.install)
      return {
        failed: false,
        title: '正在启动 Rift',
        subtitle: '正在检查这台电脑上的后台服务',
        steps: [
          { label: FOUND, state: 'active' },
          { label: CONNECT, state: 'pending' },
        ],
      };
    const waited = seconds(o.now - s.install.since);
    return {
      failed: false,
      title: '正在启动 Rift',
      subtitle: why(s.install.reason, s.install.version),
      steps: [
        { label: FOUND, state: 'done' },
        {
          label: action[s.install.reason],
          state: 'active',
          note: waited >= 1 ? `已等待 ${waited} 秒` : undefined,
        },
        { label: CONNECT, state: 'pending' },
      ],
    };
  }
  if (s.state === 'failed') {
    const steps: BootStep[] = s.install
      ? [
          { label: FOUND, state: 'done' },
          {
            label: action[s.install.reason],
            state: 'failed',
            note:
              seconds(s.install.waited) >= 1
                ? `等了 ${seconds(s.install.waited)} 秒`
                : undefined,
          },
          { label: CONNECT, state: 'pending' },
        ]
      : [
          { label: FOUND, state: 'failed' },
          { label: CONNECT, state: 'pending' },
        ];
    return {
      failed: true,
      title: '后台服务没能启动',
      subtitle: NEEDED,
      steps,
      detail: s.message,
    };
  }
  if (o.connection === 'down')
    return {
      failed: true,
      title: '后台服务没能启动',
      subtitle: NEEDED,
      steps: [
        { label: FOUND, state: 'done' },
        { label: CONNECT, state: 'failed' },
      ],
      detail: '现在连不上它，Rift 会自动重连。',
    };
  return {
    failed: false,
    title: '正在启动 Rift',
    subtitle: '正在连接本机的后台服务',
    steps: [
      { label: FOUND, state: 'done' },
      { label: CONNECT, state: 'active' },
    ],
  };
}
