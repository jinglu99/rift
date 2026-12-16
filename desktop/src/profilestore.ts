import type {
  AgentProfile,
  AgentProfilesResponse,
  SaveAgentProfileRequest,
} from '../../shared/types';
import type { Reply } from './riftd';

// The last profile list read from rift-server, so a task can still start while the server is unreachable (decision 0086).
export const PROFILES_KEY = 'rift.agentProfiles';

type Store = Pick<Storage, 'getItem' | 'setItem'>;
type Server = <T>(
  method: 'GET' | 'POST' | 'PUT' | 'DELETE',
  rest: string,
  body?: unknown,
) => Promise<Reply<T>>;

export type ProfilesState =
  | { ok: true; profiles: AgentProfile[]; stale: boolean }
  | { ok: false; error: string };

// unreachable is riftd or rift-server not answering, as opposed to an answer that refuses the request.
const unreachable = (status: number) => status === 0 || status >= 500;

function readCopy(s: Store, user: string): AgentProfile[] | null {
  try {
    const v = JSON.parse(s.getItem(PROFILES_KEY) ?? 'null') as {
      user?: unknown;
      profiles?: unknown;
    } | null;
    if (!v || v.user !== user || !Array.isArray(v.profiles)) return null;
    return v.profiles as AgentProfile[];
  } catch {
    return null;
  }
}

function writeCopy(s: Store, user: string, profiles: AgentProfile[]) {
  try {
    s.setItem(PROFILES_KEY, JSON.stringify({ user, profiles }));
  } catch {
    // Without storage the list still works while the server answers.
  }
}

// loadProfiles reads the account's profiles; when the server cannot be reached it falls back to the copy kept for this user.
export async function loadProfiles(
  server: Server,
  s: Store,
  user: string,
): Promise<ProfilesState> {
  const r = await server<AgentProfilesResponse>('GET', 'agent-profiles');
  if (r.ok) {
    const profiles = r.data.profiles ?? [];
    writeCopy(s, user, profiles);
    return { ok: true, profiles, stale: false };
  }
  const copy = unreachable(r.status) ? readCopy(s, user) : null;
  if (copy) return { ok: true, profiles: copy, stale: true };
  // The list route has no 404 of its own, so one means a rift-server older than profiles.
  if (r.status === 404)
    return {
      ok: false,
      error: '服务端版本太旧，还不支持 Agent 配置，请先升级 rift-server',
    };
  return { ok: false, error: r.error };
}

export function saveProfile(
  server: Server,
  id: string | null,
  req: SaveAgentProfileRequest,
): Promise<Reply<AgentProfile>> {
  return id
    ? server<AgentProfile>(
        'PUT',
        `agent-profiles/${encodeURIComponent(id)}`,
        req,
      )
    : server<AgentProfile>('POST', 'agent-profiles', req);
}

export function deleteProfile(
  server: Server,
  id: string,
  revision: number,
): Promise<Reply<unknown>> {
  return server(
    'DELETE',
    `agent-profiles/${encodeURIComponent(id)}?revision=${Math.trunc(revision)}`,
  );
}
