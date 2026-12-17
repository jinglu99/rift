import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  AgentEnvTestResult,
  countScriptLines,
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
