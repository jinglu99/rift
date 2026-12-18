import { describe, expect, it, vi } from 'vitest';
import type { AgentPrefs } from '../../shared/types';
import {
  LAST_PICK_KEY,
  PREFS_KEY,
  loadAgentPrefs,
  readLastPick,
  rememberPick,
  saveAgentPrefs,
} from './agentprefs';

const cc: AgentPrefs = {
  agent: 'claude-code',
  default_provider_id: '',
  default_model: 'sonnet',
  default_effort: 'high',
  hidden_models: [],
  revision: 2,
};

function memory(init: Record<string, string> = {}) {
  const m = new Map(Object.entries(init));
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    m,
  };
}

const answer = (r: unknown) => vi.fn(async () => r) as never;

describe('loadAgentPrefs', () => {
  it('returns the server list and keeps a copy for this user', async () => {
    const s = memory();
    const got = await loadAgentPrefs(
      answer({ ok: true, status: 200, data: { prefs: [cc] } }),
      s,
      'u_1',
    );
    expect(got).toEqual({ ok: true, prefs: [cc], stale: false });
    expect(JSON.parse(s.m.get(PREFS_KEY)!)).toEqual({
      user: 'u_1',
      prefs: [cc],
    });
  });

  it.each([0, 502])(
    'falls back to the copy when the server cannot be reached (%i)',
    async (status) => {
      const s = memory({
        [PREFS_KEY]: JSON.stringify({ user: 'u_1', prefs: [cc] }),
      });
      const got = await loadAgentPrefs(
        answer({ ok: false, status, error: 'x' }),
        s,
        'u_1',
      );
      expect(got).toEqual({ ok: true, prefs: [cc], stale: true });
    },
  );

  it("never shows another user's copy", async () => {
    const s = memory({
      [PREFS_KEY]: JSON.stringify({ user: 'u_2', prefs: [cc] }),
    });
    const got = await loadAgentPrefs(
      answer({ ok: false, status: 0, error: '连不上' }),
      s,
      'u_1',
    );
    expect(got).toEqual({ ok: false, error: '连不上' });
  });

  it('says the server is too old on 404', async () => {
    const got = await loadAgentPrefs(
      answer({ ok: false, status: 404, error: 'x' }),
      memory(),
      'u_1',
    );
    expect(got).toEqual({
      ok: false,
      error: '服务端版本太旧，升级 rift-server 后才能保存模型设置',
    });
  });
});

describe('saveAgentPrefs', () => {
  it('puts one agent by name', async () => {
    const server = vi.fn(async () => ({ ok: true, status: 200, data: cc }));
    await saveAgentPrefs(server as never, 'claude-code', {
      default_provider_id: '',
      default_model: 'm',
      default_effort: '',
      hidden_models: [],
      revision: 2,
    });
    expect(server).toHaveBeenCalledWith(
      'PUT',
      'agent-prefs/claude-code',
      expect.objectContaining({ revision: 2 }),
    );
  });
});

describe('last pick', () => {
  it('reads back what was remembered', () => {
    const s = memory();
    const p = {
      agent: 'claude-code' as const,
      host: 'd_1',
      provider_id: '',
      model: 'opus',
      effort: 'max' as const,
    };
    rememberPick(s, p);
    expect(readLastPick(s)).toEqual(p);
  });

  it.each([
    ['nothing', null],
    ['not json', '{'],
    [
      'unknown agent',
      JSON.stringify({
        agent: 'codex',
        host: '',
        provider_id: '',
        model: '',
        effort: '',
      }),
    ],
    [
      'unknown effort',
      JSON.stringify({
        agent: 'agy',
        host: '',
        provider_id: '',
        model: '',
        effort: 'ultra',
      }),
    ],
    [
      'wrong types',
      JSON.stringify({
        agent: 'agy',
        host: 1,
        provider_id: '',
        model: '',
        effort: '',
      }),
    ],
  ])('ignores %s', (_n, v) => {
    expect(
      readLastPick(memory(v === null ? {} : { [LAST_PICK_KEY]: v })),
    ).toBeNull();
  });
});
