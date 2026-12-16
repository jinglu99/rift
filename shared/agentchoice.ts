import { sortDevices } from './devices';
import type { AgentKind, Device, Info, ModelInfo, Task } from './types';

// AgentHost is a device that can run the agent; id '' means the execution device itself.
export type AgentHost = { id: string; name: string; info: Info | null };

function infoOf(
  id: string,
  local: Info | null,
  devices: Device[],
): Info | null {
  if (!id || id === local?.device_id) return local;
  return devices.find((d) => d.info.device_id === id)?.info ?? null;
}

// agentHosts lists where the agent may run for a task on execId ('' is this device): first the execution device, then
// every other online device. Other devices are addressed by server device ID, so a logged-out device offers only itself.
export function agentHosts(
  execId: string,
  local: Info | null,
  devices: Device[],
): AgentHost[] {
  const execDevice = execId || local?.device_id || '';
  const out: AgentHost[] = [
    { id: '', name: '同执行设备', info: infoOf(execId, local, devices) },
  ];
  if (!execDevice) return out;
  if (local?.device_id && local.device_id !== execDevice) {
    out.push({
      id: local.device_id,
      name: `${local.name}（本机）`,
      info: local,
    });
  }
  for (const d of sortDevices(devices)) {
    if (!d.online || d.local || d.info.device_id === execDevice) continue;
    out.push({ id: d.info.device_id, name: d.info.name, info: d.info });
  }
  return out;
}

export type EngineChoice = { kind: AgentKind; enabled: boolean; note: string };

// engines: agy runs only on the execution device for now; across devices only Claude Code (decision 0071).
export function engines(host: AgentHost): EngineChoice[] {
  return (['claude-code', 'agy'] as AgentKind[]).map((kind) => {
    if (kind === 'agy' && host.id !== '')
      return { kind, enabled: false, note: '跨设备暂不支持' };
    const installed = !!host.info?.agents?.find((x) => x.kind === kind)
      ?.installed;
    // Claude Code stays selectable so riftd can explain what is missing; agy is offered only once it is there.
    return {
      kind,
      enabled: installed || kind === 'claude-code',
      note: installed ? '' : '未安装',
    };
  });
}

export function modelsOf(info: Info | null, kind: AgentKind): ModelInfo[] {
  return info?.agents?.find((a) => a.kind === kind)?.models ?? [];
}

export function modelLabel(m: ModelInfo): string {
  return m.name || m.id;
}

// modelChoices lists what a task's model menu offers: the default only while it is in use, and a model the list no longer has.
export function modelChoices(
  models: ModelInfo[],
  current: string | undefined,
): { choices: { id: string; label: string }[]; text: string } {
  const choices = models.map((m) => ({ id: m.id, label: modelLabel(m) }));
  if (current && !models.some((m) => m.id === current))
    choices.unshift({ id: current, label: current });
  if (!current) choices.unshift({ id: '', label: '默认模型' });
  const text = choices.find((c) => c.id === (current ?? ''))!.label;
  return { choices, text };
}

// taskAgentHost is the device a task's agent runs on, as this device sees it; device '' is this device.
export function taskAgentHost(
  task: Task & { device: string },
  local: Info | null,
  devices: Device[],
): { name: string; info: Info | null; remote: boolean } {
  const id = task.agent_device_id ?? '';
  if (!id) {
    const info = infoOf(task.device, local, devices);
    return { name: info?.name ?? '执行设备', info, remote: false };
  }
  const info = infoOf(id, local, devices);
  const name =
    id === local?.device_id
      ? `${local.name}（本机）`
      : (info?.name ?? '另一台设备');
  return { name, info, remote: true };
}
