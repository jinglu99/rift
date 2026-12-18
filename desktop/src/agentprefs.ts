import { useCallback, useEffect, useState } from 'react';
import { type ModelPick, efforts } from '../../shared/agentpick';
import type {
  AgentKind,
  AgentPrefs,
  AgentPrefsResponse,
  SaveAgentPrefsRequest,
} from '../../shared/types';
import type { Reply } from './riftd';

// The last agent prefs read from rift-server, shown while it cannot be reached (decision 0123).
export const PREFS_KEY = 'rift.agentPrefs';
// The model the last new task started with on this desktop, so the next one starts the same way.
export const LAST_PICK_KEY = 'rift.newTask.pick';

type Store = Pick<Storage, 'getItem' | 'setItem'>;
type Server = <T>(
  method: 'GET' | 'PUT',
  rest: string,
  body?: unknown,
) => Promise<Reply<T>>;

export type PrefsState =
  | { ok: true; prefs: AgentPrefs[]; stale: boolean }
  | { ok: false; error: string };

// unreachable is riftd or rift-server not answering, as opposed to an answer that refuses the request.
const unreachable = (status: number) => status === 0 || status >= 500;

function readCopy(s: Store, user: string): AgentPrefs[] | null {
  try {
    const v = JSON.parse(s.getItem(PREFS_KEY) ?? 'null') as {
      user?: unknown;
      prefs?: unknown;
    } | null;
    if (!v || v.user !== user || !Array.isArray(v.prefs)) return null;
    return v.prefs as AgentPrefs[];
  } catch {
    return null;
  }
}

function writeCopy(s: Store, user: string, prefs: AgentPrefs[]) {
  try {
    s.setItem(PREFS_KEY, JSON.stringify({ user, prefs }));
  } catch {
    // Without storage the settings still work while the server answers.
  }
}

// loadAgentPrefs reads the account's agent prefs; when the server cannot be reached it falls back to this user's copy.
export async function loadAgentPrefs(
  server: Server,
  s: Store,
  user: string,
): Promise<PrefsState> {
  const r = await server<AgentPrefsResponse>('GET', 'agent-prefs');
  if (r.ok) {
    const prefs = r.data.prefs ?? [];
    writeCopy(s, user, prefs);
    return { ok: true, prefs, stale: false };
  }
  const copy = unreachable(r.status) ? readCopy(s, user) : null;
  if (copy) return { ok: true, prefs: copy, stale: true };
  // The list route has no 404 of its own, so one means a rift-server older than agent prefs.
  if (r.status === 404)
    return {
      ok: false,
      error: '服务端版本太旧，升级 rift-server 后才能保存模型设置',
    };
  return { ok: false, error: r.error };
}

export function saveAgentPrefs(
  server: Server,
  agent: AgentKind,
  req: SaveAgentPrefsRequest,
): Promise<Reply<AgentPrefs>> {
  return server<AgentPrefs>('PUT', `agent-prefs/${agent}`, req);
}

// useAgentPrefs reads the account's agent prefs; user keys the copy kept for when the server cannot be reached.
export function useAgentPrefs(user: string) {
  const [state, setState] = useState<PrefsState | null>(null);
  const reload = useCallback(async () => {
    const s = await loadAgentPrefs(
      window.rift.server,
      window.localStorage,
      user,
    );
    setState(s);
    return s;
  }, [user]);
  useEffect(() => {
    void reload();
  }, [reload]);
  return { state, reload };
}

export const prefsList = (s: PrefsState | null): AgentPrefs[] =>
  s?.ok ? s.prefs : [];

const isAgent = (v: unknown): v is AgentKind =>
  v === 'claude-code' || v === 'agy';

export function readLastPick(s: Store): ModelPick | null {
  try {
    const v = JSON.parse(s.getItem(LAST_PICK_KEY) ?? 'null') as Record<
      string,
      unknown
    > | null;
    if (
      !v ||
      !isAgent(v.agent) ||
      typeof v.host !== 'string' ||
      typeof v.provider_id !== 'string' ||
      typeof v.model !== 'string' ||
      !efforts.includes(v.effort as never)
    )
      return null;
    return v as unknown as ModelPick;
  } catch {
    return null;
  }
}

export function rememberPick(s: Store, p: ModelPick) {
  try {
    s.setItem(LAST_PICK_KEY, JSON.stringify(p));
  } catch {
    // Without storage the agent's default is picked next time.
  }
}
