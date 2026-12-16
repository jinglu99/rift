import { describe, expect, it, vi } from 'vitest';
import type { AgentProfile } from '../../shared/types';
import {
  deleteProfile,
  loadProfiles,
  PROFILES_KEY,
  saveProfile,
} from './profilestore';

const opus: AgentProfile = {
  id: 'ap_1',
  name: '日常',
  agent: 'claude-code',
  provider_id: '',
  model: 'claude-opus',
  effort: 'high',
  revision: 1,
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

describe('loadProfiles', () => {
  it('returns the server list and keeps a copy for this user', async () => {
    const s = memory();
    const got = await loadProfiles(
      answer({ ok: true, status: 200, data: { profiles: [opus] } }),
      s,
      'u_1',
    );
    expect(got).toEqual({ ok: true, profiles: [opus], stale: false });
    expect(JSON.parse(s.m.get(PROFILES_KEY)!)).toEqual({
      user: 'u_1',
      profiles: [opus],
    });
  });

  it.each([0, 502])(
    'falls back to the copy when the server cannot be reached (%i)',
    async (status) => {
      const s = memory({
        [PROFILES_KEY]: JSON.stringify({ user: 'u_1', profiles: [opus] }),
      });
      const got = await loadProfiles(
        answer({ ok: false, status, error: '服务端暂时连不上' }),
        s,
        'u_1',
      );
      expect(got).toEqual({ ok: true, profiles: [opus], stale: true });
    },
  );

  it('never shows another account’s copy', async () => {
    const s = memory({
      [PROFILES_KEY]: JSON.stringify({ user: 'u_other', profiles: [opus] }),
    });
    const got = await loadProfiles(
      answer({ ok: false, status: 502, error: '服务端暂时连不上' }),
      s,
      'u_1',
    );
    expect(got).toEqual({ ok: false, error: '服务端暂时连不上' });
  });

  it('reports a refusal instead of hiding it behind the copy', async () => {
    const s = memory({
      [PROFILES_KEY]: JSON.stringify({ user: 'u_1', profiles: [opus] }),
    });
    const got = await loadProfiles(
      answer({ ok: false, status: 409, error: '这台设备还没有登录' }),
      s,
      'u_1',
    );
    expect(got).toEqual({ ok: false, error: '这台设备还没有登录' });
  });

  it('says the server is too old when it has no profiles route', async () => {
    const got = await loadProfiles(
      answer({ ok: false, status: 404, error: '404 page not found' }),
      memory(),
      'u_1',
    );
    expect(got).toEqual({
      ok: false,
      error: '服务端版本太旧，还不支持 Agent 配置，请先升级 rift-server',
    });
  });

  it('ignores a broken copy', async () => {
    const s = memory({ [PROFILES_KEY]: '{not json' });
    const got = await loadProfiles(
      answer({ ok: false, status: 0, error: '连不上' }),
      s,
      'u_1',
    );
    expect(got.ok).toBe(false);
  });
});

describe('saveProfile / deleteProfile', () => {
  it('creates with POST, updates and deletes by id with the revision read', async () => {
    const server = vi.fn(async () => ({ ok: true, status: 200, data: opus }));
    const req = {
      name: '日常',
      agent: 'claude-code' as const,
      provider_id: '',
      model: '',
      effort: '' as const,
      revision: 0,
    };
    await saveProfile(server as never, null, req);
    await saveProfile(server as never, 'ap_1', { ...req, revision: 2 });
    await deleteProfile(server as never, 'ap_1', 3);
    expect(server.mock.calls).toEqual([
      ['POST', 'agent-profiles', req],
      ['PUT', 'agent-profiles/ap_1', { ...req, revision: 2 }],
      ['DELETE', 'agent-profiles/ap_1?revision=3'],
    ]);
  });
});
