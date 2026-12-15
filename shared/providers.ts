import type {
  CreateTaskRequest,
  ModelInfo,
  ProviderDeviceState,
  ProviderKind,
  ProviderView,
  ProvidersView,
  SaveProviderRequest,
} from './types';

export const providerKindLabel: Record<ProviderKind, string> = {
  api_anthropic: '第三方 API（兼容 Anthropic）',
  local_model: '本机模型（如 Ollama）',
};

export type ProviderForm = {
  kind: ProviderKind;
  name: string;
  baseUrl: string;
  // One model ID per line or separated by commas.
  models: string;
  apiKey: string;
  clearKey: boolean;
};

export function emptyProviderForm(): ProviderForm {
  return {
    kind: 'api_anthropic',
    name: '',
    baseUrl: '',
    models: '',
    apiKey: '',
    clearKey: false,
  };
}

export function formOf(v: ProviderView): ProviderForm {
  return {
    kind: v.provider.kind,
    name: v.provider.name,
    baseUrl: v.provider.base_url,
    models: v.provider.models.map((m) => m.id).join('\n'),
    apiKey: '',
    clearKey: false,
  };
}

export function parseModels(text: string): string[] {
  return text
    .split(/[\s,，]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

const loopbackHosts = ['localhost', '127.0.0.1', '[::1]'];

function isLoopbackHost(host: string): boolean {
  return loopbackHosts.includes(host) || /^127\.\d+\.\d+\.\d+$/.test(host);
}

// checkProviderForm mirrors riftd's checks so mistakes show before saving; riftd checks again.
export function checkProviderForm(f: ProviderForm, creating: boolean): string {
  if (!f.name.trim()) return '给这个供应商起个名字';
  if ([...f.name.trim()].length > 40) return '名字最多 40 个字';
  let u: URL;
  try {
    u = new URL(f.baseUrl.trim());
  } catch {
    return '服务地址要以 http:// 或 https:// 开头';
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:')
    return '服务地址要以 http:// 或 https:// 开头';
  if (u.username || u.password || u.search || u.hash)
    return '服务地址里不要带账号、密码或问号后面的参数，密钥请填在下面';
  const loop = isLoopbackHost(u.hostname);
  if (f.kind === 'local_model' && !loop)
    return '本机模型只能填这台电脑上的地址，例如 http://127.0.0.1:11434';
  if (f.kind === 'api_anthropic' && !loop && u.protocol !== 'https:')
    return '第三方 API 的地址要用 https://';
  const models = parseModels(f.models);
  if (models.length === 0) return '至少填一个模型';
  if (models.length > 50) return '模型最多 50 个';
  if (new Set(models).size !== models.length) return '模型不能重复';
  if (creating && f.kind === 'api_anthropic' && !f.apiKey.trim())
    return '填写这个服务的密钥';
  return '';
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
    models: parseModels(f.models).map((id) => ({ id })),
    ...(key && !f.clearKey ? { api_key: key } : {}),
    ...(f.clearKey ? { clear_key: true } : {}),
    revision,
  };
}

// routeLabel says how a device reaches a provider; name looks up device names.
export function routeLabel(
  st: ProviderDeviceState,
  name: (id: string) => string,
): string {
  const how =
    st.mode === 'direct'
      ? '直接连接'
      : st.mode === 'via'
        ? `借用 ${name(st.via_device_id ?? '')} 的连接`
        : '不使用';
  return st.explicit ? how : `${how}（自动）`;
}

// The choice in the route menu: '' follows the automatic rule, 'via:<id>' borrows that device.
export function routeValue(st: ProviderDeviceState): string {
  if (!st.explicit) return '';
  return st.mode === 'via' ? `via:${st.via_device_id ?? ''}` : st.mode;
}

export function routeOf(value: string): {
  mode: '' | 'direct' | 'off' | 'via';
  via_device_id?: string;
} {
  if (value.startsWith('via:'))
    return { mode: 'via', via_device_id: value.slice(4) };
  return { mode: value as '' | 'direct' | 'off' };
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
  for (const v of view?.providers ?? [])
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

// providerTaskFields replaces the agent device and engine choice: the provider's route decides where the agent runs.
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
