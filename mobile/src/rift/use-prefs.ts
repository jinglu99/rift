import { routes } from '@shared/routes';
import type {
  AgentKind,
  AgentPrefs,
  AgentPrefsResponse,
  SaveAgentPrefsRequest,
} from '@shared/types';
import { useCallback, useEffect, useState } from 'react';

import { RiftError } from './client';
import { useRiftClient } from './context';
import { local } from './local';
import { useUser } from './session';

// The last that was read, for while rift-server cannot be reached (decision 0123).
const COPY = 'rift.agentPrefs';

function copyOf(user: string): AgentPrefs[] {
  try {
    const v = JSON.parse(local.getItem(COPY) ?? 'null') as {
      user?: unknown;
      prefs?: unknown;
    } | null;
    return v?.user === user && Array.isArray(v.prefs)
      ? (v.prefs as AgentPrefs[])
      : [];
  } catch {
    return [];
  }
}

export type PrefsStore = {
  prefs: AgentPrefs[];
  // Why they cannot be changed now.
  error: string;
  loading: boolean;
  reload(): Promise<void>;
  // Resolves with why it did not work, or null.
  save(agent: AgentKind, req: SaveAgentPrefsRequest): Promise<string | null>;
};

// usePrefs are the account's model settings per agent.
export function usePrefs(): PrefsStore {
  const client = useRiftClient();
  const user = useUser() ?? '';
  const [prefs, setPrefs] = useState(() => copyOf(user));
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const reload = useCallback(async () => {
    if (!client) return;
    setLoading(true);
    try {
      const r = await client.run<AgentPrefsResponse>(
        routes.server('GET', 'agent-prefs')!,
      );
      const list = r.prefs ?? [];
      local.setItem(COPY, JSON.stringify({ user, prefs: list }));
      setPrefs(list);
      setError('');
    } catch (e) {
      const status = e instanceof RiftError ? e.status : 0;
      // The route has no 404 of its own, so one means an older rift-server.
      setError(
        status === 404
          ? '服务端版本太旧，升级 rift-server 后才能保存模型设置'
          : e instanceof Error
            ? e.message
            : String(e),
      );
    } finally {
      setLoading(false);
    }
  }, [client, user]);
  useEffect(() => void reload(), [reload]);
  const save = async (agent: AgentKind, req: SaveAgentPrefsRequest) => {
    if (!client) return '还没有连上 Rift';
    try {
      await client.run(routes.server('PUT', `agent-prefs/${agent}`, req)!);
      await reload();
      return null;
    } catch (e) {
      // Changed elsewhere meanwhile: what is there now is shown, for the user to choose again.
      if (e instanceof RiftError && e.status === 409) await reload();
      return e instanceof Error ? e.message : String(e);
    }
  };
  return { prefs, error, loading, reload, save };
}
