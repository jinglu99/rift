import { describe, expect, it } from 'vitest';
import {
  modelChoices,
  agentHosts,
  engines,
  modelsOf,
  taskAgentHost,
} from '../../shared/agentchoice';
import type { AgentInfo, Device, Info, Task } from '../../shared/types';

const load = { cpu: 0, mem_used: 0, mem_total: 0, disk: 0, running_tasks: 0 };

function info(id: string, name: string, agents: AgentInfo[] = []): Info {
  return {
    device_id: id,
    name,
    owner: 'me',
    platform: 'darwin/arm64',
    riftd_version: 'dev',
    service: { installed: false, managed_by: 'manual' },
    protocol: 2,
    workdirs: [],
    agents,
    load,
  } as Info;
}

function dev(i: Info, online = true, local = false): Device {
  return { info: i, online, local, mine: true };
}

const claude: AgentInfo = {
  kind: 'claude-code',
  installed: true,
  logged_in: true,
  models: [
    { id: 'claude-opus-4-6', name: 'Opus' },
    { id: 'claude-sonnet-4-6' },
  ],
};
const agy: AgentInfo = { kind: 'agy', installed: true, logged_in: true };

const local = info('d_local', '我的 Mac', [claude]);
const box = info('d_box', 'box', [claude, agy]);
const pi = info('d_pi', 'pi');
const devices = [dev(local, true, true), dev(box), dev(pi, false)];

describe('agentHosts', () => {
  it('offers the execution device first, then other online devices', () => {
    expect(agentHosts('', local, devices).map((h) => h.id)).toEqual([
      '',
      'd_box',
    ]);
    // On a remote execution device, this device becomes a choice and the execution device is not repeated.
    const onBox = agentHosts('d_box', local, devices);
    expect(onBox.map((h) => [h.id, h.name])).toEqual([
      ['', '同执行设备'],
      ['d_local', '我的 Mac（本机）'],
    ]);
    expect(onBox[0].info?.device_id).toBe('d_box');
  });

  it('offers nothing else while logged out', () => {
    const out = info('', '我的 Mac', [claude]);
    expect(
      agentHosts('', out, [dev(out, true, true)]).map((h) => h.id),
    ).toEqual(['']);
  });
});

describe('engines', () => {
  it('keeps agy to the execution device', () => {
    const [same, other] = agentHosts('', local, devices).slice(0, 2);
    expect(
      engines({ ...same, info: box }).find((e) => e.kind === 'agy'),
    ).toEqual({ kind: 'agy', enabled: true, note: '' });
    expect(engines(other).find((e) => e.kind === 'agy')).toEqual({
      kind: 'agy',
      enabled: false,
      note: '跨设备暂不支持',
    });
  });

  it('marks missing engines', () => {
    const host = { id: '', name: 'x', info: pi };
    expect(engines(host)).toEqual([
      { kind: 'claude-code', enabled: true, note: '未安装' },
      { kind: 'agy', enabled: false, note: '未安装' },
    ]);
  });
});

describe('models and task hosts', () => {
  it('lists the agent device models', () => {
    expect(modelsOf(box, 'claude-code').map((m) => m.id)).toEqual([
      'claude-opus-4-6',
      'claude-sonnet-4-6',
    ]);
    expect(modelsOf(box, 'agy')).toEqual([]);
    expect(modelsOf(null, 'claude-code')).toEqual([]);
  });

  it('names where a task agent runs', () => {
    const base = { agent: 'claude-code' } as Task;
    expect(taskAgentHost({ ...base, device: 'd_box' }, local, devices)).toEqual(
      {
        name: 'box',
        info: box,
        remote: false,
      },
    );
    expect(
      taskAgentHost(
        { ...base, device: 'd_box', agent_device_id: 'd_local' },
        local,
        devices,
      ),
    ).toEqual({ name: '我的 Mac（本机）', info: local, remote: true });
    expect(
      taskAgentHost(
        { ...base, device: '', agent_device_id: 'd_gone' },
        local,
        devices,
      ).name,
    ).toBe('另一台设备');
  });
});

describe('modelChoices', () => {
  const models = [
    { id: 'opus', name: 'Opus' },
    { id: 'sonnet', name: '' },
  ];
  it('offers the default only while the task uses it', () => {
    expect(modelChoices(models, undefined)).toEqual({
      choices: [
        { id: '', label: '默认模型' },
        { id: 'opus', label: 'Opus' },
        { id: 'sonnet', label: 'sonnet' },
      ],
      text: '默认模型',
    });
    expect(modelChoices(models, 'opus').text).toBe('Opus');
    expect(modelChoices(models, 'opus').choices).toHaveLength(2);
  });
  it('keeps a model the list no longer has', () => {
    const r = modelChoices(models, 'haiku');
    expect(r.choices[0]).toEqual({ id: 'haiku', label: 'haiku' });
    expect(r.text).toBe('haiku');
  });
});
