import { describe, expect, it } from 'vitest';
import { agentAction } from '../../shared/agentinstall';
import type { AgentInfo, AgentInstallState } from '../../shared/types';

const claude = (over: Partial<AgentInfo> = {}): AgentInfo => ({
  kind: 'claude-code',
  installed: false,
  logged_in: false,
  ...over,
});
const state = (over: Partial<AgentInstallState>): AgentInstallState => ({
  agent: 'claude-code',
  status: 'idle',
  ...over,
});

describe('agentAction', () => {
  it.each([
    ['not installed', claude(), undefined, { type: 'install' }],
    [
      'installing',
      claude(),
      state({ status: 'running', output: 'downloading' }),
      { type: 'installing', text: '正在安装…', output: 'downloading' },
    ],
    [
      'installed, waiting for the device to notice',
      claude(),
      state({ status: 'done', output: 'ok' }),
      { type: 'installing', text: '装好了，正在刷新状态…', output: 'ok' },
    ],
    [
      'download failed',
      claude(),
      state({
        status: 'failed',
        error: '下载不了',
        manual_command: 'curl -fsSL https://claude.ai/install.sh | bash',
        output: '',
      }),
      {
        type: 'failed',
        error: '下载不了',
        manual: 'curl -fsSL https://claude.ai/install.sh | bash',
        output: '',
      },
    ],
    [
      'installed, logged out',
      claude({ installed: true }),
      undefined,
      { type: 'login' },
    ],
    [
      'an old failure no longer matters once installed',
      claude({ installed: true }),
      state({ status: 'failed', error: 'x' }),
      { type: 'login' },
    ],
    [
      'ready',
      claude({ installed: true, logged_in: true }),
      undefined,
      { type: 'none' },
    ],
  ])('%s', (_name, a, st, want) => {
    expect(agentAction(a, st, true)).toEqual(want);
  });

  it('offers nothing on a device shared with me', () => {
    expect(agentAction(claude(), undefined, false)).toEqual({ type: 'none' });
    expect(agentAction(claude({ installed: true }), undefined, false)).toEqual({
      type: 'none',
    });
  });
});
