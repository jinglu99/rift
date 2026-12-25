import { type ProxyDraft, proxyProblem, proxySetting } from './netproxy';
import type {
  CreateTaskRequest,
  Device,
  KeyHeader,
  ModelInfo,
  ProbeProviderRequest,
  ProviderDeviceState,
  ProviderKind,
  ProviderTestResult,
  ProviderView,
  ProvidersResponse,
  ProvidersView,
  SaveProviderRequest,
  Sharing,
} from './types';

export const providerKindLabel: Record<ProviderKind, string> = {
  api_anthropic: '第三方 API（兼容 Anthropic）',
  local_model: '本地模型',
};

// The short tag on a provider card.
export const providerKindTag: Record<ProviderKind, string> = {
  api_anthropic: '第三方 API',
  local_model: '本地模型',
};

export const keyHeaderLabel: Record<KeyHeader, string> = {
  '': '自动',
  x_api_key: '仅 x-api-key',
  authorization: '仅 Authorization',
};

export const keyHeaderChoices = Object.keys(keyHeaderLabel) as KeyHeader[];

export const keyHeaderHelp =
  '一般不用改。如果提示不能同时用两种方式发送密钥，就换成其中一种。';

// riftd keeps at most this many models per provider.
export const maxProviderModels = 50;

export type ProviderForm = {
  kind: ProviderKind;
  name: string;
  baseUrl: string;
  // The chosen model IDs, in the order they were chosen.
  models: string[];
  apiKey: string;
  clearKey: boolean;
  keyHeader: KeyHeader;
  // '' for a provider from before there was a choice, which saving leaves as it is.
  sharing: Sharing;
  // How the device a new provider is set up on reaches it, once that device has said it knows proxies.
  proxy?: ProxyDraft;
};

export function emptyProviderForm(): ProviderForm {
  return {
    kind: 'api_anthropic',
    name: '',
    baseUrl: '',
    models: [],
    apiKey: '',
    clearKey: false,
    keyHeader: '',
    sharing: 'private',
  };
}

export function formOf(v: ProviderView): ProviderForm {
  return {
    kind: v.provider.kind,
    name: v.provider.name,
    baseUrl: v.provider.base_url,
    models: v.provider.models.map((m) => m.id),
    apiKey: '',
    clearKey: false,
    keyHeader: v.provider.key_header ?? '',
    sharing: v.provider.sharing ?? '',
  };
}

const loopbackHosts = ['localhost', '127.0.0.1', '[::1]'];

function isLoopbackHost(host: string): boolean {
  return loopbackHosts.includes(host) || /^127\.\d+\.\d+\.\d+$/.test(host);
}

// checkProviderURL mirrors riftd's address rules; '' when the address is fine.
export function checkProviderURL(kind: ProviderKind, baseUrl: string): string {
  let u: URL;
  try {
    u = new URL(baseUrl.trim());
  } catch {
    return '服务地址要以 http:// 或 https:// 开头';
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:')
    return '服务地址要以 http:// 或 https:// 开头';
  if (u.username || u.password || u.search || u.hash)
    return '服务地址里不要带账号、密码或问号后面的参数，密钥请填在下面';
  const loop = isLoopbackHost(u.hostname);
  if (kind === 'local_model' && !loop)
    return '本地模型只能填这台电脑上的地址，例如 http://127.0.0.1:8080';
  if (kind === 'api_anthropic' && !loop && u.protocol !== 'https:')
    return '第三方 API 的地址要用 https://';
  return '';
}

// checkProviderForm mirrors riftd's checks so mistakes show before saving; riftd checks again.
export function checkProviderForm(f: ProviderForm, creating: boolean): string {
  if (!f.name.trim()) return '给这个供应商起个名字';
  if ([...f.name.trim()].length > 40) return '名字最多 40 个字';
  const bad = checkProviderURL(f.kind, f.baseUrl);
  if (bad) return bad;
  const models = f.models;
  if (models.length === 0) return '至少选一个模型';
  if (models.length > maxProviderModels)
    return `模型最多 ${maxProviderModels} 个`;
  if (new Set(models).size !== models.length) return '模型不能重复';
  if (creating && f.kind === 'api_anthropic' && !f.apiKey.trim())
    return '填写这个服务的密钥';
  if (f.sharing === 'shared' && !canShare(f.kind, f.baseUrl))
    return `${noShareNote}，「谁能用」不能选共享`;
  return f.proxy ? proxyProblem(f.proxy) : '';
}

export function providerRequest(
  f: ProviderForm,
  revision: number,
): SaveProviderRequest {
  const key = f.apiKey.trim();
  return {
    kind: f.kind,
    name: f.name.trim(),
    base_url: f.baseUrl.trim(),
    models: f.models.map((id) => ({ id })),
    ...(f.keyHeader ? { key_header: f.keyHeader } : {}),
    ...(f.sharing ? { sharing: f.sharing } : {}),
    ...(key && !f.clearKey ? { api_key: key } : {}),
    ...(f.clearKey ? { clear_key: true } : {}),
    revision,
  };
}

// ModelRow is one line of the model checklist; manual rows are chosen models the provider did not list.
export type ModelRow = {
  id: string;
  name: string;
  checked: boolean;
  manual: boolean;
};

// pickFetched chooses models after a fetch: a form with none takes the first 50 listed, one with some keeps exactly those.
export function pickFetched(
  chosen: string[],
  fetched: ModelInfo[],
): { models: string[]; capped: boolean } {
  if (chosen.length > 0) return { models: chosen, capped: false };
  return {
    models: fetched.slice(0, maxProviderModels).map((m) => m.id),
    capped: fetched.length > maxProviderModels,
  };
}

// modelRows is the checklist: chosen models the provider did not list first, then its list in its order.
// fetched is null when no list is known, so nothing can be called manual.
export function modelRows(
  chosen: string[],
  fetched: ModelInfo[] | null,
): ModelRow[] {
  const listed = new Set((fetched ?? []).map((m) => m.id));
  const extra = chosen
    .filter((id) => !listed.has(id))
    .map((id) => ({ id, name: '', checked: true, manual: fetched !== null }));
  const rows = (fetched ?? []).map((m) => ({
    id: m.id,
    name: m.name ?? '',
    checked: chosen.includes(m.id),
    manual: false,
  }));
  return [...extra, ...rows];
}

export function filterRows(rows: ModelRow[], query: string): ModelRow[] {
  const q = query.trim().toLowerCase();
  if (!q) return rows;
  return rows.filter(
    (r) => r.id.toLowerCase().includes(q) || r.name.toLowerCase().includes(q),
  );
}

// toggleModel checks or unchecks one model; checking past the limit does nothing.
export function toggleModel(
  chosen: string[],
  id: string,
  on: boolean,
): string[] {
  if (!on) return chosen.filter((x) => x !== id);
  if (chosen.includes(id) || chosen.length >= maxProviderModels) return chosen;
  return [...chosen, id];
}

// allChecked says whether 全选 would uncheck the visible rows instead.
export const allChecked = (visible: ModelRow[]) =>
  visible.length > 0 && visible.every((r) => r.checked);

// toggleAll checks every visible row (up to the limit), or unchecks them all when they already are.
export function toggleAll(chosen: string[], visible: ModelRow[]): string[] {
  if (allChecked(visible)) {
    const off = new Set(visible.map((r) => r.id));
    return chosen.filter((id) => !off.has(id));
  }
  let out = chosen;
  for (const r of visible) out = toggleModel(out, r.id, true);
  return out;
}

// addModel adds a typed model name, once; error explains a refusal.
export function addModel(
  chosen: string[],
  text: string,
): { models: string[]; error: string } {
  const id = text.trim();
  if (!id) return { models: chosen, error: '' };
  if (/[\s,，]/.test(id))
    return { models: chosen, error: '模型名不能带空格或逗号' };
  if (chosen.includes(id)) return { models: chosen, error: '' };
  if (chosen.length >= maxProviderModels)
    return { models: chosen, error: `最多选 ${maxProviderModels} 个模型` };
  return { models: [...chosen, id], error: '' };
}

// Saved is what riftd already has for the provider being edited.
export type SavedProvider = { id: string; baseUrl: string; hasKey: boolean };

// probeReady says whether models can be fetched or tested now: 'url' bad address, 'key' no key yet,
// 'moved' the address changed so the saved key may not be sent to it (decision 0084).
export function probeReady(
  f: ProviderForm,
  saved: SavedProvider | null,
): 'ok' | 'url' | 'key' | 'moved' {
  if (checkProviderURL(f.kind, f.baseUrl)) return 'url';
  // Half a proxy address would have it asked without one.
  if (f.proxy && proxyProblem(f.proxy)) return 'url';
  if (f.kind === 'local_model' || f.apiKey.trim()) return 'ok';
  if (!saved?.hasKey) return 'key';
  return saved.baseUrl.trim() === f.baseUrl.trim() ? 'ok' : 'moved';
}

// keyless is a save or probe request without its key fields, as the web sends it (decision 0110): riftd refuses a key
// that arrives from another device, and the web has none of its own to send.
export function keyless<T extends { api_key?: string; clear_key?: boolean }>(
  req: T,
): Omit<T, 'api_key' | 'clear_key'> {
  const out = { ...req } as T & Record<string, unknown>;
  delete out.api_key;
  delete out.clear_key;
  return out;
}

// probeRequest names the saved provider only when its saved key is the one to use.
export function probeRequest(
  f: ProviderForm,
  saved: SavedProvider | null,
  model?: string,
): ProbeProviderRequest {
  const key = f.apiKey.trim();
  const useSaved = saved && !key && saved.baseUrl.trim() === f.baseUrl.trim();
  return {
    ...(useSaved ? { provider_id: saved.id } : {}),
    kind: f.kind,
    base_url: f.baseUrl.trim(),
    ...(f.keyHeader ? { key_header: f.keyHeader } : {}),
    ...(key ? { api_key: key } : {}),
    ...(model ? { model } : {}),
    ...(f.proxy && f.proxy.mode !== 'follow' && !proxyProblem(f.proxy)
      ? { proxy: proxySetting(f.proxy) }
      : {}),
  };
}

// keptHere: nobody is logged in, so the list is this device's own (providers.LocalDeviceID, decision 0187).
export const keptHere = (l: ProvidersView | null | undefined) =>
  l?.self_device_id === 'local';

// probesHere: this device reaches the provider itself, so it holds the key (or runs the local model) to try it with.
export const probesHere = (v: ProviderView) =>
  v.provider.home_device_id === v.self.device_id || v.self.mode === 'direct';

// probeDevice is the device to fetch models and test on, '' for this one: whichever reaches the provider for this one, or
// its home while this one does not use it. A 127.0.0.1 address only answers there.
export function probeDevice(v: ProviderView): string {
  const at =
    v.self.mode === 'direct'
      ? v.self.device_id
      : v.self.mode === 'via' && v.self.via_device_id
        ? v.self.via_device_id
        : v.provider.home_device_id;
  return at === v.self.device_id ? '' : at;
}

// onLoopback: the address means whichever device uses it.
export function onLoopback(url: string): boolean {
  try {
    return isLoopbackHost(new URL(url.trim()).hostname);
  } catch {
    return false;
  }
}

export type SharingChoice = Exclude<Sharing, ''>;

export const sharingLabel: Record<SharingChoice, string> = {
  private: '私有',
  shared: '共享',
  relay: '转发',
  custom: '自定义',
};

export const sharingChoices = Object.keys(sharingLabel) as SharingChoice[];

// sharingShown is the choice a provider shows; one from before there was a choice is set device by device already.
export const sharingShown = (s: Sharing | undefined): SharingChoice =>
  s || 'custom';

// pickSharing is what choosing c over the saved sharing stores: going back to 自定义 leaves a provider from before alone.
export const pickSharing = (
  saved: Sharing | undefined,
  c: SharingChoice,
): Sharing => (c === 'custom' && !saved ? '' : c);

// perDevice: how each device uses the provider is chosen for that device.
export const perDevice = (s: Sharing | undefined) =>
  sharingShown(s) === 'custom';

// canShare: other devices can reach the address themselves.
export const canShare = (kind: ProviderKind, url: string) =>
  kind !== 'local_model' && !onLoopback(url);

export const noShareNote = '服务地址是本机地址，其他设备连不上';

// spaced sets a name into a sentence: a space only next to Latin letters and digits.
const spaced = (name: string) =>
  `${/^[\x21-\x7e]/.test(name) ? ' ' : ''}${name}${/[\x21-\x7e]$/.test(name) ? ' ' : ''}`;

// sharingUse says who can use a provider; home names the device it was set up on.
export function sharingUse(s: Sharing | undefined, home: string): string {
  return {
    private: `只有${spaced(home)}能用`,
    shared: '你的电脑和服务器都能用，各自直接连接',
    relay: `你的电脑和服务器都能用，其他设备经${spaced(home)}转发`,
    custom: '逐台选择怎么用，以后新加入的设备不使用',
    '': '逐台选择怎么用',
  }[s ?? ''];
}

const sharingKey: Record<Sharing, string> = {
  private: '密钥不同步到其他设备',
  shared: '密钥会同步过去',
  relay: '密钥不同步到其他设备',
  custom: '密钥同步到选了本机直连的设备',
  '': '密钥会同步到你的电脑和服务器',
};

// sharingNote adds where the key goes; a local model has none.
export const sharingNote = (
  s: Sharing | undefined,
  kind: ProviderKind,
  home: string,
): string =>
  kind === 'local_model'
    ? sharingUse(s, home)
    : `${sharingUse(s, home)}；${sharingKey[s ?? '']}`;

// forClaude: Claude Code can talk to it. A provider that says nothing about protocols speaks Anthropic Messages.
export const forClaude = (v: ProviderView) =>
  !v.provider.protocols?.length || v.provider.protocols.includes('anthropic');

// forwards: other devices may go through v's home, which can still refuse to.
export const forwards = (v: ProviderView) =>
  perDevice(v.provider.sharing) || v.provider.sharing === 'relay';

// leftOut: another device keeps the provider to itself, so nothing here offers it.
export const leftOut = (v: ProviderView) =>
  v.provider.sharing === 'private' && v.self.mode === 'off';

// setupProblem words a failed request to another device; old means its riftd predates being set up from elsewhere
// (decision 0199): it has no such route, or still refuses a typed key.
export function setupProblem(
  device: string,
  r: { status: number; error: string },
): { old: boolean; error: string } {
  if (
    r.status === 405 ||
    r.error === '密钥只能在设备上填写' ||
    r.error === '从其他设备或网页版只能获取或测试已添加的供应商'
  )
    return {
      old: true,
      error: `${device} 上的 Rift 版本太旧，升级后才能在这里给它设置供应商。`,
    };
  if (r.error === '这台设备现在离线')
    return { old: false, error: `${device} 现在离线` };
  return { old: false, error: r.error };
}

// splitMessage parts riftd's message into the sentence and the provider's own words on the next line.
export function splitMessage(msg: string): { main: string; detail: string } {
  const i = msg.indexOf('\n');
  return i < 0
    ? { main: msg, detail: '' }
    : { main: msg.slice(0, i), detail: msg.slice(i + 1) };
}

export const latencyText = (ms: number) => `${(ms / 1000).toFixed(1)} 秒`;

// testSummary is the card's one line after a test; by names the device that ran it, when that was another one.
export function testSummary(
  model: string,
  r: ProviderTestResult,
  by = '',
): string {
  const on = by && ` · 由 ${by} 测试`;
  if (r.ok) return `${model} 可用 · ${latencyText(r.latency_ms ?? 0)}${on}`;
  return `${model} 测试失败：${splitMessage(r.message ?? '').main}${on}`;
}

// routeLabel says how a device reaches a provider; name looks up device names.
export function routeLabel(
  st: ProviderDeviceState,
  name: (id: string) => string,
): string {
  return st.mode === 'direct'
    ? '本机直连'
    : st.mode === 'via'
      ? `经 ${name(st.via_device_id ?? '')} 转发`
      : '不使用';
}

// routeChoices is the menu of how st's device can reach a provider; the way in use is always on it.
export function routeChoices(
  st: ProviderDeviceState,
  devices: ProviderDeviceState[],
  name: (id: string) => string,
): { value: string; label: string }[] {
  const ids = devices
    .map((d) => d.device_id)
    .filter((id) => id !== st.device_id);
  if (st.via_device_id && !ids.includes(st.via_device_id))
    ids.push(st.via_device_id);
  return [
    { value: 'direct', label: '本机直连' },
    ...ids.map((id) => ({ value: `via:${id}`, label: `经 ${name(id)} 转发` })),
    { value: 'off', label: '不使用' },
  ];
}

// devicesOfflineNote is what the web says when no computer or server of the account is online to ask (decision 0110).
export const devicesOfflineNote =
  '你的设备都不在线，暂时看不到各设备能不能用，也不能修改。';

// standIn is an online computer or server of this account's own that answers; phones and devices out of reach do not.
const standIn = (d: Device) =>
  !!d.info.device_id &&
  d.online &&
  !d.error &&
  d.mine === true &&
  (d.kind === 'computer' || d.kind === 'server');

// providerReader picks which of the account's own computers or servers stands in for "this device" when the web reads
// and edits providers (decision 0110): the one most providers call home, when it is online; else the first one online.
export function providerReader(
  devices: Device[],
  homeIds: string[],
): string | null {
  const homes = (id: string) => homeIds.filter((h) => h === id).length;
  let best: Device | null = null;
  for (const d of devices) {
    if (!standIn(d)) continue;
    if (!best || homes(d.info.device_id) > homes(best.info.device_id)) best = d;
  }
  return best?.info.device_id ?? null;
}

// serverViews is what can be shown with no device online: what rift-server keeps about each provider, with no device's
// part, since has_key and readiness are each device's own to say.
export function serverViews(resp: ProvidersResponse): ProviderView[] {
  return resp.providers.map((provider) => ({
    provider,
    has_key: false,
    self: {
      device_id: '',
      mode: 'off',
      explicit: false,
      ready: false,
      reason: devicesOfflineNote,
    },
    devices: [],
  }));
}

// The choice in the route menu: 'via:<id>' goes through that device.
export const routeValue = (st: ProviderDeviceState): string =>
  st.mode === 'via' ? `via:${st.via_device_id ?? ''}` : st.mode;

export function routeOf(value: string): {
  mode: 'direct' | 'off' | 'via';
  via_device_id?: string;
} {
  if (value.startsWith('via:'))
    return { mode: 'via', via_device_id: value.slice(4) };
  return { mode: value as 'direct' | 'off' };
}

export type QuotaChoice = {
  // '' is the subscription signed in on the agent device.
  id: string;
  name: string;
  models: ModelInfo[];
  enabled: boolean;
  note: string;
};

// quotaChoices lists what a new task on the execution device can use: its own sign-in, then each provider as that device sees it.
export function quotaChoices(view: ProvidersView | null): QuotaChoice[] {
  const out: QuotaChoice[] = [
    {
      id: '',
      name: '设备上登录的账号',
      models: [],
      enabled: true,
      note: '',
    },
  ];
  for (const v of (view?.providers ?? []).filter((x) => !leftOut(x)))
    out.push({
      id: v.provider.id,
      name: v.provider.name,
      models: v.provider.models,
      enabled: v.self.ready,
      note: v.self.ready ? '' : (v.self.reason ?? '暂时用不了'),
    });
  return out;
}

// pickQuota keeps a chosen provider chosen even when it is not usable right now, so a task never silently falls back to the sign-in.
export function pickQuota(quotas: QuotaChoice[], id: string): QuotaChoice {
  const q = quotas.find((x) => x.id === id);
  if (q) return q;
  if (!id) return quotas[0];
  return {
    id,
    name: '选的模型供应商',
    models: [],
    enabled: false,
    note: '它已不在列表里，或者还没读到',
  };
}

// quotaProblem is why a task cannot start with q; '' when it can.
export function quotaProblem(q: QuotaChoice): string {
  if (!q.id || q.enabled) return '';
  return `「${q.name}」现在用不了：${q.note || '请换一个'}`;
}

// providerTaskFields replaces the agent device and engine choice: a provider task always runs its agent on the
// execution device (decision 0107), so no agent device is sent.
export function providerTaskFields(
  q: QuotaChoice,
  model: string,
): Pick<CreateTaskRequest, 'provider_id' | 'model' | 'agent'> {
  const m = q.models.some((x) => x.id === model)
    ? model
    : (q.models[0]?.id ?? '');
  return {
    provider_id: q.id,
    agent: 'claude-code',
    ...(m ? { model: m } : {}),
  };
}

// ModelFetch is where getting a provider's model list stands; a refetch keeps what was shown before.
export type ModelFetch =
  | { state: 'idle' }
  | { state: 'fetching'; host: string; keep?: ModelFetch }
  | { state: 'done'; models: ModelInfo[]; truncated: boolean }
  | { state: 'unsupported' }
  | { state: 'error'; message: string };

// startFetch keeps the previous result: collapsing the list into a spinner would move the 测试 button under a click that started the refetch.
export function startFetch(prev: ModelFetch, host: string): ModelFetch {
  if (prev.state === 'fetching') return { ...prev, host };
  if (prev.state === 'idle') return { state: 'fetching', host };
  return { state: 'fetching', host, keep: prev };
}

// shownFetch is what the model box shows: the kept result while a refetch runs.
export function shownFetch(f: ModelFetch): ModelFetch {
  if (f.state === 'fetching')
    return f.keep ?? { state: 'fetching', host: f.host };
  return f;
}
