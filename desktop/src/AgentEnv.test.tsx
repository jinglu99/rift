import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { DeviceAgentEnv } from '../../shared/types';
import { countScriptLines } from '../../shared/agentenv';
import {
  AgentEnvTestResult,
  createDeviceAgentEnvController,
  DeviceAgentEnvDrawer,
  ProjectAgentEnvSection,
} from './AgentEnv';

describe('countScriptLines', () => {
  it('ignores empty and whitespace-only scripts', () => {
    expect(countScriptLines('')).toBe(0);
    expect(countScriptLines('   \n\t  ')).toBe(0);
    expect(countScriptLines('export A=1\nexport B=2\n')).toBe(2);
  });
});

describe('AgentEnvTestResult', () => {
  it('renders added/changed/removed variable name chips, privacy lock, and OAuth warning', () => {
    const html = renderToStaticMarkup(
      <AgentEnvTestResult
        chained
        result={{
          ok: true,
          exit_code: 0,
          elapsed_ms: 180,
          added: ['HTTPS_PROXY', 'ANTHROPIC_BASE_URL'],
          changed: ['PATH'],
          removed: ['HTTP_PROXY'],
          warnings: ['检测到 ANTHROPIC_BASE_URL：OAuth 订阅模式会忽略该变量'],
        }}
      />,
    );
    expect(html).toContain('通过 · 退出码 0');
    expect(html).toContain('0.18s · 已串联设备默认');
    expect(html).toContain('仅显示变量名，不显示值');
    expect(html).toContain('+ HTTPS_PROXY');
    expect(html).toContain('~ PATH');
    expect(html).toContain('- HTTP_PROXY');
    expect(html).toContain('OAuth 订阅模式会忽略该变量');
  });

  it('renders no-change message when env did not differ', () => {
    const html = renderToStaticMarkup(
      <AgentEnvTestResult
        result={{ ok: true, exit_code: 0, elapsed_ms: 50 }}
      />,
    );
    expect(html).toContain('环境变量相比 riftd 默认环境没有变化');
  });

  it('renders failure exit code, truncated stderr, and sanitization note', () => {
    const html = renderToStaticMarkup(
      <AgentEnvTestResult
        result={{
          ok: false,
          exit_code: 2,
          elapsed_ms: 90,
          error: 'Agent 启动环境初始化失败（退出码 2）',
          stderr: 'zsh:1: no such file',
        }}
      />,
    );
    expect(html).toContain('失败 · 退出码 2');
    expect(html).toContain('仅主人测试可见');
    expect(html).toContain('zsh:1: no such file');
    expect(html).toContain('不会暴露脚本或输出内容');
  });

  it('renders timeout badge when timed_out is set', () => {
    const html = renderToStaticMarkup(
      <AgentEnvTestResult
        result={{
          ok: false,
          exit_code: -1,
          timed_out: true,
          error: 'Agent 启动环境初始化超时',
        }}
      />,
    );
    expect(html).toContain('超时');
    expect(html).toContain('Agent 启动环境初始化超时');
  });
});

describe('DeviceAgentEnvDrawer and ProjectAgentEnvSection', () => {
  it('renders device drawer with script textarea, save and test buttons', () => {
    const html = renderToStaticMarkup(
      <DeviceAgentEnvDrawer
        device=""
        agent="claude-code"
        label="Claude Code"
        savedScript="export HTTPS_PROXY=http://127.0.0.1:7890"
        onSave={async () => ({ ok: true, status: 200, data: { agents: {} } })}
      />,
    );
    expect(html).toContain('Claude Code 默认启动环境（Shell 脚本）');
    expect(html).toContain('export HTTPS_PROXY=http://127.0.0.1:7890');
    expect(html).toContain('保存');
    expect(html).toContain('测试');
  });

  it('disables editing and saving while device env is loading or failed to load', () => {
    const loadingHtml = renderToStaticMarkup(
      <DeviceAgentEnvDrawer
        device="dev-b"
        agent="claude-code"
        label="Claude Code"
        savedScript=""
        loadState="loading"
        onSave={async () => ({ ok: true, status: 200, data: { agents: {} } })}
      />,
    );
    expect(loadingHtml).toContain('正在加载设备启动环境');
    expect(loadingHtml).toMatch(/<textarea[^>]*disabled/);

    const errHtml = renderToStaticMarkup(
      <DeviceAgentEnvDrawer
        device="dev-b"
        agent="claude-code"
        label="Claude Code"
        savedScript=""
        loadState="error"
        loadError="network timeout"
        onRetryLoad={() => {}}
        onSave={async () => ({ ok: true, status: 200, data: { agents: {} } })}
      />,
    );
    expect(errHtml).toContain('network timeout');
    expect(errHtml).toContain('重试');
    expect(errHtml).toMatch(/<textarea[^>]*disabled/);
  });

  it('renders project section with agent tabs, inherit switch, and custom no_inherit badge', () => {
    const html = renderToStaticMarkup(
      <ProjectAgentEnvSection
        device=""
        deviceName="mbp"
        projectPath="/Users/chen/code/rift"
        value={{
          'claude-code': {
            script: 'export HTTPS_PROXY=http://10.0.0.2:8080',
            no_inherit: true,
          },
        }}
        onChange={() => {}}
      />,
    );
    expect(html).toContain('Agent 启动环境（每次拉起 Agent 前生效）');
    expect(html).toContain('Claude Code');
    expect(html).toContain('Antigravity');
    expect(html).toContain('继承设备默认');
    expect(html).toContain('仅用项目脚本（不继承）');
    expect(html).toContain('测试生效环境');
  });
});

describe('createDeviceAgentEnvController', () => {
  it('blocks saves until initial load succeeds and recovers on retry', async () => {
    const ctrl = createDeviceAgentEnvController(() => {});
    let saveCalls = 0;
    const saver = async (body: DeviceAgentEnv) => {
      saveCalls++;
      return { ok: true as const, status: 200, data: body };
    };

    // Before load finishes, save is refused without calling saver.
    const r0 = await ctrl.save('claude-code', 'export A=1', saver);
    expect(r0.ok).toBe(false);
    expect(saveCalls).toBe(0);

    // Failed load keeps save blocked so saved scripts on other agents cannot be wiped.
    await ctrl.load(async () => ({
      ok: false,
      status: 503,
      error: 'offline',
    }));
    expect(ctrl.snapshot().state).toBe('error');
    const r1 = await ctrl.save('claude-code', 'export A=1', saver);
    expect(r1.ok).toBe(false);
    expect(saveCalls).toBe(0);

    // Successful reload unblocks save and preserves other agents.
    await ctrl.load(async () => ({
      ok: true,
      status: 200,
      data: { agents: { agy: 'export AGY=1' } },
    }));
    expect(ctrl.snapshot().state).toBe('ready');
    const r2 = await ctrl.save('claude-code', 'export CLAUDE=1', saver);
    expect(r2.ok).toBe(true);
    expect(saveCalls).toBe(1);
    expect(ctrl.snapshot().agents).toEqual({
      agy: 'export AGY=1',
      'claude-code': 'export CLAUDE=1',
    });
  });

  it('serializes concurrent saves across agents so neither clobbers the other', async () => {
    const ctrl = createDeviceAgentEnvController(() => {});
    await ctrl.load(async () => ({
      ok: true,
      status: 200,
      data: { agents: {} },
    }));

    const payloads: Array<Record<string, string>> = [];
    let releaseFirst!: () => void;
    const firstGate = new Promise<void>((res) => {
      releaseFirst = res;
    });

    const p1 = ctrl.save('claude-code', 'export C=1', async (body) => {
      payloads.push({ ...body.agents });
      await firstGate;
      return { ok: true, status: 200, data: { agents: { ...body.agents } } };
    });
    const p2 = ctrl.save('agy', 'export A=2', async (body) => {
      payloads.push({ ...body.agents });
      return { ok: true, status: 200, data: { agents: { ...body.agents } } };
    });

    releaseFirst();
    const [r1, r2] = await Promise.all([p1, p2]);
    expect(r1.ok).toBe(true);
    expect(r2.ok).toBe(true);
    expect(payloads).toEqual([
      { 'claude-code': 'export C=1' },
      { 'claude-code': 'export C=1', agy: 'export A=2' },
    ]);
    expect(ctrl.snapshot().agents).toEqual({
      'claude-code': 'export C=1',
      agy: 'export A=2',
    });
  });

  it('ignores stale load results after dispose', async () => {
    const ctrl = createDeviceAgentEnvController(() => {});
    let resolveLoad!: () => void;
    const loadPromise = ctrl.load(
      () =>
        new Promise((res) => {
          resolveLoad = () =>
            res({
              ok: true,
              status: 200,
              data: { agents: { 'claude-code': 'export OLD=1' } },
            });
        }),
    );
    ctrl.dispose();
    resolveLoad();
    await loadPromise;
    expect(ctrl.snapshot().state).toBe('loading');
    expect(ctrl.snapshot().agents).toEqual({});
  });
});
