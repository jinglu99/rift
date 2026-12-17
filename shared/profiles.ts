import type { AgentHost } from './agentchoice';
import { agentName } from './format';
import type {
  AgentProfile,
  CreateTaskRequest,
  Effort,
  ProvidersView,
  SaveAgentProfileRequest,
  Task,
} from './types';

// The levels a profile or a task may use, in menu order; '' is the agent's default (decision 0090).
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
export const takesEffort = (agent: AgentProfile['agent']) =>
  agent === 'claude-code';

export const loginQuotaName = '设备上登录的账号';

export function providerName(
  p: Pick<AgentProfile, 'provider_id'>,
  providers: ProvidersView | null,
): string {
  if (!p.provider_id) return loginQuotaName;
  return (
    providers?.providers.find((v) => v.provider.id === p.provider_id)?.provider
      .name ?? '模型供应商'
  );
}

export function modelText(model: string): string {
  return model || '默认模型';
}

// profileLabel is the profile's name, or what it runs when it has none.
export function profileLabel(p: AgentProfile): string {
  if (p.name.trim()) return p.name.trim();
  const parts = [agentName[p.agent], modelText(p.model)];
  if (p.effort) parts.push(effortLabel[p.effort]);
  return parts.join(' · ');
}

// profileSummary spells out every field, for tooltips and the settings list.
export function profileSummary(
  p: AgentProfile,
  providers: ProvidersView | null,
): string {
  const parts = [
    agentName[p.agent],
    providerName(p, providers),
    modelText(p.model),
  ];
  if (takesEffort(p.agent)) parts.push(`推理强度${effortLabel[p.effort]}`);
  return parts.join(' · ');
}

export type ProfilePlace = {
  // The device the agent would run on; for a provider profile the provider decides instead.
  host: AgentHost;
  // Providers as the execution device sees them; null when they cannot be read: a shared device, or the web while every
  // computer and server of the account is offline (decision 0110).
  providers: ProvidersView | null;
  web: boolean;
};

export type Availability = { ok: boolean; note: string };

// availability says whether a profile can start a task at place, and why not in the user's words.
export function availability(
  p: AgentProfile,
  place: ProfilePlace,
): Availability {
  if (p.provider_id) {
    if (!place.providers)
      return {
        ok: false,
        note: place.web
          ? '你的设备都不在线，暂时看不到这个供应商能不能用'
          : '这台设备上用不了模型供应商',
      };
    const v = place.providers.providers.find(
      (x) => x.provider.id === p.provider_id,
    );
    if (!v) return { ok: false, note: '供应商已删除' };
    if (!v.self.ready)
      return { ok: false, note: v.self.reason || '供应商暂时用不了' };
    return { ok: true, note: '' };
  }
  if (p.agent === 'agy' && place.host.id !== '')
    return { ok: false, note: 'agy 跨设备暂不支持' };
  // A device whose info cannot be read (the web has no device of its own) is not known to lack agy.
  if (!place.host.info) return { ok: true, note: '' };
  const installed = !!place.host.info.agents?.find((a) => a.kind === p.agent)
    ?.installed;
  // Claude Code stays selectable so riftd can explain what is missing, as the engine menu did (decision 0082).
  if (!installed && p.agent === 'agy')
    return { ok: false, note: '未安装，去设置里安装' };
  return { ok: true, note: '' };
}

// profileSetup is what the profile's agent still needs on place's device before it can sign in to the account's quota;
// null when nothing, or when the device cannot be read (decision 0099).
export function profileSetup(
  p: AgentProfile,
  place: ProfilePlace,
): { need: 'install' | 'login'; note: string } | null {
  if (p.provider_id || !place.host.info) return null;
  const a = place.host.info.agents?.find((x) => x.kind === p.agent);
  if (!a?.installed)
    return { need: 'install', note: `${agentName[p.agent]} 未安装` };
  if (!a.logged_in)
    return { need: 'login', note: `${agentName[p.agent]} 未登录` };
  return null;
}

// pickProfile keeps the chosen profile even when it cannot run here, since swapping in another could spend the wrong
// account; only a missing one falls back to the first usable. Null when none can start a task here.
export function pickProfile(
  profiles: AgentProfile[],
  usable: (p: AgentProfile) => boolean,
  chosenId: string,
): AgentProfile | null {
  const chosen = profiles.find((p) => p.id === chosenId);
  if (chosen) return chosen;
  return profiles.find(usable) ?? null;
}

export function unusableProfile(p: AgentProfile, note: string): string {
  return `「${profileLabel(p)}」现在用不了：${note || '请换一条'}`;
}

// profileTaskFields is what a new task gets from a profile; a provider profile without a model takes the provider's first.
export function profileTaskFields(
  p: AgentProfile,
  providers: ProvidersView | null,
  effort: Effort | '',
): Pick<
  CreateTaskRequest,
  'agent' | 'provider_id' | 'model' | 'effort' | 'profile_id'
> {
  let model = p.model;
  if (p.provider_id && !model)
    model =
      providers?.providers.find((v) => v.provider.id === p.provider_id)
        ?.provider.models[0]?.id ?? '';
  const out: ReturnType<typeof profileTaskFields> = {
    agent: p.agent,
    profile_id: p.id,
  };
  if (p.provider_id) out.provider_id = p.provider_id;
  if (model) out.model = model;
  if (effort && takesEffort(p.agent)) out.effort = effort;
  return out;
}

// switchableTo: a running task keeps its agent and quota, so only profiles with the same two can be switched to (decision 0090).
export function switchableTo(task: Task, p: AgentProfile): Availability {
  if (
    p.agent !== task.agent ||
    (p.provider_id || '') !== (task.provider_id || '')
  )
    return { ok: false, note: '换 Agent 或额度要新开任务' };
  return { ok: true, note: '' };
}

// taskProfile is the profile a task shows: the one it started from while it still runs the same agent, quota and model,
// else the first that does. Effort is left out: the menu changes it for this conversation only.
export function taskProfile(
  task: Task,
  profiles: AgentProfile[],
): AgentProfile | null {
  const same = (p: AgentProfile) =>
    p.agent === task.agent &&
    (p.provider_id || '') === (task.provider_id || '') &&
    p.model === (task.model || '');
  const own = profiles.find((p) => p.id === task.profile_id);
  if (own && same(own)) return own;
  return profiles.find(same) ?? null;
}

export function emptyProfileForm(): SaveAgentProfileRequest {
  return {
    name: '',
    agent: 'claude-code',
    provider_id: '',
    model: '',
    effort: '',
    revision: 0,
  };
}

export function profileForm(p: AgentProfile): SaveAgentProfileRequest {
  return {
    name: p.name,
    agent: p.agent,
    provider_id: p.provider_id,
    model: p.model,
    effort: p.effort,
    revision: p.revision,
  };
}

// withAgent and withQuota reset what no longer fits: another agent or quota has other models, and agy takes no effort or provider.
export function withAgent(
  f: SaveAgentProfileRequest,
  agent: SaveAgentProfileRequest['agent'],
): SaveAgentProfileRequest {
  if (agent === f.agent) return f;
  return {
    ...f,
    agent,
    model: '',
    provider_id: agent === 'claude-code' ? f.provider_id : '',
    effort: takesEffort(agent) ? f.effort : '',
  };
}

export function withQuota(
  f: SaveAgentProfileRequest,
  providerId: string,
): SaveAgentProfileRequest {
  if (providerId === f.provider_id) return f;
  return { ...f, provider_id: providerId, model: '' };
}
