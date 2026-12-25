import { ownMachines } from './devices';
import type {
  AgentKind,
  Device,
  DeviceSettings,
  ProviderView,
  ProxyMode,
  ProxySetting,
} from './types';

// agentSource names the account an agent is signed in with, where a provider goes by its ID (decision 0202).
export const agentSource = (kind: AgentKind) => `agent:${kind}`;

export const proxyModes: (readonly [ProxyMode, string])[] = [
  ['follow', '跟随启动环境'],
  ['none', '不用代理'],
  ['custom', '用这个代理'],
];

export const proxyHint: Record<ProxyMode, string> = {
  follow: '用「Agent 配置」启动环境里的代理，没有就直接连接。',
  none: '直接连接，不管启动环境里写了什么。',
  custom: '代理连不上时会报错，不会改成直接连接。',
};

// agentProxyNote is said where the proxy of an agent's own account is set.
export const agentProxyNote =
  '只用于连接模型和登录，Agent 运行的命令仍按启动环境联网。已经在运行的任务，下次启动 Agent 时生效。';

export const proxyExample = 'http://127.0.0.1:7890';

// What a form holds: the address stays while another way is tried.
export type ProxyDraft = { mode: ProxyMode; url: string };

export const proxyDraft = (p?: ProxySetting): ProxyDraft => ({
  mode: p?.mode ?? 'follow',
  url: p?.url ?? '',
});

export const proxySetting = (d: ProxyDraft): ProxySetting =>
  d.mode === 'custom' ? { mode: d.mode, url: d.url.trim() } : { mode: d.mode };

const address =
  /^(?:(?:https?|socks5h?):\/\/)?(?:([^@/\s]*)@)?(?:\[[^\]\s]+\]|[^:/@\s]+):\d{1,5}\/?$/;

// proxyProblem says why a draft cannot be saved yet; web is where no password may be typed (decision 0110).
export function proxyProblem(d: ProxyDraft, web = false): string {
  if (d.mode !== 'custom') return '';
  const url = d.url.trim();
  if (!url) return '请填写代理地址';
  if (/^\w+:\/\//.test(url) && !/^(https?|socks5h?):\/\//.test(url))
    return '代理地址要以 http://、https:// 或 socks5:// 开头';
  const m = address.exec(url);
  if (!m) return `代理地址要写上端口，例如 ${proxyExample}`;
  if (web && m[1]?.includes(':'))
    return '网页版不能填写代理密码，请在桌面端或手机上填写';
  return '';
}

export function proxyText(p?: ProxySetting): string {
  if (p?.mode === 'none') return '不用代理';
  if (p?.mode !== 'custom') return '跟随启动环境';
  return `经 ${(p.url ?? '').replace(/^\w+:\/\//, '').replace(/^.*@/, '')}`;
}

// knowsProxies: a riftd from before them leaves the field out.
export const knowsProxies = (s?: DeviceSettings) => !!s?.proxies;

export const proxyTooOld = '这些设备上的 Rift 版本太旧，更新后才能设置代理';

// proxySummary is one line for what several devices use.
export function proxySummary(
  list: { name: string; set?: ProxySetting }[],
): string {
  const texts = list.map((x) => proxyText(x.set));
  if (new Set(texts).size <= 1) return texts[0] ?? proxyText();
  const own = list.flatMap((x, i) =>
    x.set && x.set.mode !== 'follow' ? [`${x.name} ${texts[i]}`] : [],
  );
  return own.length < list.length
    ? `${own.join('；')}；其他跟随启动环境`
    : own.join('；');
}

// sendingDevices are the user's own devices online that send requests to a provider themselves: the others go through
// one of these, and so through its proxy.
export function sendingDevices(v: ProviderView, devices: Device[]): Device[] {
  const direct = new Set(
    [v.self, ...v.devices]
      .filter((d) => d.mode === 'direct')
      .map((d) => d.device_id),
  );
  return ownMachines(devices).filter(
    (d) =>
      d.online &&
      (direct.has(d.info.device_id) ||
        // Nobody is logged in, so the provider is this device's own.
        (d.local && direct.has('local'))),
  );
}
