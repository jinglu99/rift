import { type AgentHost, modelLabel, modelsOf } from './agentchoice';
import { agentName } from './format';
import { forClaude, leftOut } from './providers';
import type {
  AgentKind,
  AgentPrefs,
  CreateTaskRequest,
  Effort,
  Info,
  ModelRef,
  ProvidersView,
  SaveAgentPrefsRequest,
  Task,
} from './types';

// The levels a task may use, in menu order; '' is the agent's default (decision 0090).
export const efforts: (Effort | '')[] = [
  '',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
];

export const effortLabel: Record<Effort | '', string> = {
  '': '默认',
  low: '低',
  medium: '中',
  high: '高',
  xhigh: '很高',
  max: '最高',
};

// Only Claude Code takes a reasoning effort; agy's ACP mode has no such setting.
export const takesEffort = (agent: AgentKind) => agent === 'claude-code';

export const loginQuotaName = '设备上登录的账号';

export function modelText(model: string): string {
  return model || '默认模型';
}

// ModelPick is what the composer's menu chose (decision 0123): host is the device whose login runs the agent, '' the
// execution device; with a provider the provider is the quota and host stays ''.
export type ModelPick = {
  agent: AgentKind;
  host: string;
  provider_id: string;
  model: string;
  effort: Effort | '';
};

export type PickPlace = {
  // execName names the execution device in the menu.
  execName: string;
  // hosts are where the agent may run, the execution device first (agentHosts).
  hosts: AgentHost[];
  // Providers as the execution device sees them; null when they cannot be read.
  providers: ProvidersView | null;
  web: boolean;
};

export type Availability = { ok: boolean; note: string };

export type MenuModel = { id: string; label: string };

export type QuotaGroup = {
  key: string;
  title: string;
  host: string;
  provider_id: string;
  models: MenuModel[];
  usable: Availability;
  collapsed: boolean;
};

const ok: Availability = { ok: true, note: '' };

function hostAvailability(
  agent: AgentKind,
  host: AgentHost | undefined,
): Availability {
  if (!host) return { ok: false, note: '那台设备不在线' };
  if (agent === 'agy' && host.id !== '')
    return { ok: false, note: 'agy 跨设备暂不支持' };
  // A device whose info cannot be read (the web has no device of its own) is not known to lack agy.
  if (!host.info) return ok;
  const installed = !!host.info.agents?.find((a) => a.kind === agent)
    ?.installed;
  // Claude Code stays selectable so riftd can explain what is missing (decision 0082).
  if (!installed && agent === 'agy')
    return { ok: false, note: '未安装，去设置里安装' };
  return ok;
}

function providerAvailability(id: string, place: PickPlace): Availability {
  if (!place.providers)
    return {
      ok: false,
      note: place.web
        ? '你的设备都不在线，暂时看不到这个供应商能不能用'
        : '这台设备上用不了模型供应商',
    };
  const v = place.providers.providers.find((x) => x.provider.id === id);
  if (!v) return { ok: false, note: '供应商已删除' };
  if (!v.self.ready)
    return { ok: false, note: v.self.reason || '供应商暂时用不了' };
  return ok;
}

// pickAvailability says whether a pick can start a task at place, and why not in the user's words.
export function pickAvailability(p: ModelPick, place: PickPlace): Availability {
  if (p.provider_id) {
    if (p.agent !== 'claude-code')
      return { ok: false, note: '模型供应商目前只支持 Claude Code' };
    return providerAvailability(p.provider_id, place);
  }
  return hostAvailability(
    p.agent,
    place.hosts.find((h) => h.id === p.host),
  );
}

const hiddenIn = (prefs: AgentPrefs | undefined, providerId: string) =>
  new Set(
    (prefs?.hidden_models ?? [])
      .filter((m) => m.provider_id === providerId)
      .map((m) => m.model),
  );

// menuGroups is the right column of the composer's menu for agent: one group per quota, models the user hid left out
// except the current pick and the agent's default.
export function menuGroups(
  agent: AgentKind,
  place: PickPlace,
  prefs: AgentPrefs | undefined,
  current: ModelPick | null,
): QuotaGroup[] {
  const keep = (providerId: string, id: string) =>
    (current?.agent === agent &&
      current.provider_id === providerId &&
      current.model === id) ||
    (prefs?.default_provider_id === providerId && prefs.default_model === id);
  const visible = (providerId: string, list: MenuModel[]) => {
    const hidden = hiddenIn(prefs, providerId);
    return list.filter((m) => !hidden.has(m.id) || keep(providerId, m.id));
  };
  const isCurrent = (host: string, providerId: string) =>
    current?.agent === agent &&
    current.host === host &&
    current.provider_id === providerId;
  const out: QuotaGroup[] = [];
  const hosts = agent === 'agy' ? place.hosts.slice(0, 1) : place.hosts;
  hosts.forEach((h, i) => {
    let models: MenuModel[] = modelsOf(h.info, agent).map((m) => ({
      id: m.id,
      label: modelLabel(m),
    }));
    if (models.length === 0) models = [{ id: '', label: modelText('') }];
    models = visible('', models);
    if (models.length === 0) return;
    const name = i === 0 ? place.execName : h.name;
    out.push({
      key: `login:${h.id}`,
      title: `${name}${/[\x21-\x7e]$/.test(name) ? ' ' : ''}上登录的账号${loginNote(h.info, agent)}`,
      host: h.id,
      provider_id: '',
      models,
      usable: hostAvailability(agent, h),
      collapsed: i > 0 && !isCurrent(h.id, ''),
    });
  });
  if (agent === 'claude-code')
    for (const v of place.providers?.providers ?? []) {
      if ((leftOut(v) || !forClaude(v)) && !isCurrent('', v.provider.id))
        continue;
      const models = visible(
        v.provider.id,
        v.provider.models.map((m) => ({ id: m.id, label: modelLabel(m) })),
      );
      if (models.length === 0) continue;
      out.push({
        key: `provider:${v.provider.id}`,
        title: v.provider.name,
        host: '',
        provider_id: v.provider.id,
        models,
        usable: providerAvailability(v.provider.id, place),
        collapsed: false,
      });
    }
  return out;
}

function modelName(p: ModelPick, place: PickPlace): string {
  if (!p.model) return modelText('');
  const list = p.provider_id
    ? place.providers?.providers.find((v) => v.provider.id === p.provider_id)
        ?.provider.models
    : modelsOf(place.hosts.find((h) => h.id === p.host)?.info ?? null, p.agent);
  const m = list?.find((x) => x.id === p.model);
  return m ? modelLabel(m) : p.model;
}

// pickLabel is the composer button: agent and model, and the quota when it is not the execution device's own login.
// pickBrief is a pick where only its model and effort can change.
export function pickBrief(p: ModelPick, place: PickPlace): string {
  return [modelName(p, place), p.effort && effortLabel[p.effort]]
    .filter(Boolean)
    .join(' · ');
}

export function pickLabel(p: ModelPick, place: PickPlace): string {
  const parts = [agentName[p.agent], modelName(p, place)];
  if (p.provider_id)
    parts.push(
      place.providers?.providers.find((v) => v.provider.id === p.provider_id)
        ?.provider.name ?? '模型供应商',
    );
  else if (p.host)
    parts.push(place.hosts.find((h) => h.id === p.host)?.name ?? '另一台设备');
  return parts.join(' · ');
}

// initialPick is what a new task starts with: the last pick while it works, else the agent's default with a notice,
// else nothing; it never swaps in another quota on its own (decision 0123).
export function initialPick(
  last: ModelPick | null,
  prefs: AgentPrefs[],
  place: PickPlace,
  agent: AgentKind = last?.agent ?? 'claude-code',
): { pick: ModelPick | null; notice: string } {
  if (last && pickAvailability(last, place).ok)
    return { pick: last, notice: '' };
  const pr = prefs.find((p) => p.agent === agent);
  const def: ModelPick = {
    agent,
    host: '',
    provider_id: pr?.default_provider_id ?? '',
    model: pr?.default_model ?? '',
    effort: takesEffort(agent) ? (pr?.default_effort ?? '') : '',
  };
  const why = last ? pickAvailability(last, place).note : '';
  const was = last
    ? `上次用的「${pickLabel(last, place)}」现在用不了：${why}`
    : '';
  const d = pickAvailability(def, place);
  if (d.ok)
    return {
      pick: def,
      notice: last ? `${was}；已换成「${pickLabel(def, place)}」` : '',
    };
  const own = `默认的「${pickLabel(def, place)}」也用不了：${d.note}，请选一个模型`;
  return { pick: null, notice: last ? `${was}；${own}` : own };
}

// pickTaskFields is what a new task gets from a pick.
export function pickTaskFields(
  p: ModelPick,
): Pick<
  CreateTaskRequest,
  'agent' | 'provider_id' | 'model' | 'effort' | 'agent_device_id'
> {
  const out: ReturnType<typeof pickTaskFields> = { agent: p.agent };
  if (p.provider_id) out.provider_id = p.provider_id;
  if (p.model) out.model = p.model;
  if (p.effort && takesEffort(p.agent)) out.effort = p.effort;
  if (!p.provider_id && p.host) out.agent_device_id = p.host;
  return out;
}

export function taskPick(task: Task): ModelPick {
  return {
    agent: task.agent,
    host: task.provider_id ? '' : (task.agent_device_id ?? ''),
    provider_id: task.provider_id ?? '',
    model: task.model ?? '',
    effort: task.effort ?? '',
  };
}

// taskSwitch: a running task keeps its agent, and a login stays a login; between model providers it moves freely, as its
// agent never knows which one answers (decision 0137).
export function taskSwitch(task: Task, p: ModelPick): Availability {
  const t = taskPick(task);
  if (p.agent !== t.agent) return { ok: false, note: '换 Agent 要新开任务' };
  if (p.provider_id && t.provider_id) return ok;
  if (p.provider_id !== t.provider_id)
    return { ok: false, note: '登录的账号和模型供应商之间切换，要新开任务' };
  if (p.host !== t.host)
    return { ok: false, note: '换到别的设备上的账号，要新开任务' };
  return ok;
}

// switchTo: a running task can only change model and effort, and the default model cannot be chosen again once another is set.
export function switchTo(task: Task, p: ModelPick): Availability {
  const a = taskSwitch(task, p);
  if (!a.ok) return a;
  if (!p.model && task.model)
    return { ok: false, note: '对话中不能换回默认模型' };
  return a;
}

// loginNote says who a device's login sends conversations to when that is not the agent's maker (decision 0265).
export function loginNote(info: Info | null, agent: AgentKind): string {
  const to = info?.agents?.find((a) => a.kind === agent)?.sends_to;
  if (!to) return '';
  return to.to ? `（内容发给 ${to.to}）` : '（不知道内容会发给谁）';
}

export type PrefsGroup = {
  provider_id: string;
  title: string;
  models: MenuModel[];
};

// prefsGroups lists every model of agent by quota for its settings page; the login quota is whichever device runs it,
// so its models are read from info, the device the page shows.
export function prefsGroups(
  agent: AgentKind,
  info: Info | null,
  providers: ProvidersView | null,
): PrefsGroup[] {
  const own = modelsOf(info, agent).map((m) => ({
    id: m.id,
    label: modelLabel(m),
  }));
  const out: PrefsGroup[] = [
    {
      provider_id: '',
      title: loginQuotaName + loginNote(info, agent),
      models: own,
    },
  ];
  if (agent === 'claude-code')
    for (const v of (providers?.providers ?? []).filter(forClaude))
      out.push({
        provider_id: v.provider.id,
        title: v.provider.name,
        models: v.provider.models.map((m) => ({
          id: m.id,
          label: modelLabel(m),
        })),
      });
  return out;
}

const sameRef = (a: ModelRef, b: ModelRef) =>
  a.provider_id === b.provider_id && a.model === b.model;

export function isHidden(hidden: ModelRef[], ref: ModelRef): boolean {
  return hidden.some((h) => sameRef(h, ref));
}

export function withHidden(
  hidden: ModelRef[],
  ref: ModelRef,
  hide: boolean,
): ModelRef[] {
  const rest = hidden.filter((h) => !sameRef(h, ref));
  return hide ? [...rest, ref] : rest;
}

// groupShown is how much of one group of models the menu shows; a group without models shows none.
export function groupShown(
  hidden: ModelRef[],
  refs: ModelRef[],
): 'all' | 'some' | 'none' {
  const shown = refs.filter((r) => !isHidden(hidden, r)).length;
  if (!shown) return 'none';
  return shown === refs.length ? 'all' : 'some';
}

export function withGroupHidden(
  hidden: ModelRef[],
  refs: ModelRef[],
  hide: boolean,
): ModelRef[] {
  return refs.reduce((h, r) => withHidden(h, r, hide), hidden);
}

export function prefsForm(
  p: AgentPrefs | undefined,
  agent: AgentKind,
): SaveAgentPrefsRequest {
  return {
    default_provider_id: p?.default_provider_id ?? '',
    default_model: p?.default_model ?? '',
    default_effort: takesEffort(agent) ? (p?.default_effort ?? '') : '',
    hidden_models: p?.hidden_models ?? [],
    revision: p?.revision ?? 0,
  };
}
