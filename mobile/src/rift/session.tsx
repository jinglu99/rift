import type { LocalAccount, LocalLoginRequest } from '@shared/types';
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { AppState } from 'react-native';

import { type Fetch, httpClient, type RiftClient } from './client';
import { RiftContext } from './context';
import { keepFor } from './kept';
import { forgetLocal } from './local';
import {
  nodeErrorMessage,
  type Notifier,
  type RiftNode,
  type Updater,
} from './node';

export type SessionStatus =
  | { status: 'starting' }
  | { status: 'needs-login' }
  | { status: 'ready' }
  | { status: 'error'; error: string };

type Session = SessionStatus & {
  account: LocalAccount | null;
  // Rejects with the node's error (a RiftError) so the login screen can show it or ask to switch.
  login(req: LocalLoginRequest): Promise<void>;
  logout(): Promise<void>;
  // The node's client even before login, for the settings screen's server requests.
  client: RiftClient | null;
  notifier: Notifier | null;
  // null where the app cannot update itself.
  updater: Updater | null;
  retry(): void;
  // Reads the account again after a change to it.
  refresh(): Promise<void>;
};

export const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const s = useContext(SessionContext);
  if (!s) throw new Error('useSession outside RiftProvider');
  return s;
}

// Null outside RiftProvider, so screens rendered alone in tests still work.
export function useAccount(): LocalAccount | null {
  return useContext(SessionContext)?.account ?? null;
}

// Whose tasks this phone shows: undefined until known, '' when nobody is logged in.
export function useUser(): string | undefined {
  const s = useContext(SessionContext);
  if (s?.status === 'needs-login') return '';
  return s?.status === 'ready' ? s.account?.account?.user_id : undefined;
}

// The offline banner only needs to notice a lost server within a minute or so.
const pollMs = 15_000;

export function RiftProvider({
  node,
  fetch: doFetch,
  children,
}: {
  node: RiftNode;
  fetch?: Fetch;
  children: ReactNode;
}) {
  const [status, setStatus] = useState<SessionStatus>({ status: 'starting' });
  const [client, setClient] = useState<RiftClient | null>(null);
  const [account, setAccount] = useState<LocalAccount | null>(null);
  const active = useRef(true);

  const apply = useCallback((a: LocalAccount) => {
    keepFor((a.logged_in && a.account?.user_id) || '');
    setAccount(a);
    setStatus({ status: a.logged_in ? 'ready' : 'needs-login' });
  }, []);

  const start = useCallback(() => {
    setStatus({ status: 'starting' });
    (async () => {
      const addr = await node.start();
      const c = httpClient(addr.url, addr.secret, doFetch);
      setClient(c);
      apply(await c.account());
    })().catch((e) =>
      setStatus({ status: 'error', error: nodeErrorMessage(e) }),
    );
  }, [node, doFetch, apply]);

  useEffect(start, [start]);

  const refresh = useCallback(
    // A failed poll keeps the last account; the next one tries again.
    async () => client?.account().then(apply, () => {}),
    [client, apply],
  );

  useEffect(() => {
    // Connections pooled before the app was suspended may be dead (prototype C).
    const sub = AppState.addEventListener('change', (s) => {
      active.current = s === 'active';
      if (s === 'active') {
        node.resume();
        void refresh();
      }
    });
    return () => sub.remove();
  }, [node, refresh]);

  const loggedIn = status.status === 'ready';
  useEffect(() => {
    if (!loggedIn) return;
    const t = setInterval(() => {
      if (active.current) void refresh();
    }, pollMs);
    return () => clearInterval(t);
  }, [loggedIn, refresh]);

  const login = useCallback(
    async (req: LocalLoginRequest) => {
      if (!client) throw new Error('手机里的 Rift 还没有启动');
      apply(await client.login(req));
    },
    [client, apply],
  );

  const logout = useCallback(async () => {
    if (!client) return;
    await client.logout();
    keepFor('');
    forgetLocal();
    setAccount(null);
    setStatus({ status: 'needs-login' });
  }, [client]);

  const session = useMemo(
    () => ({
      ...status,
      account,
      login,
      logout,
      client,
      notifier: node.notifier ?? null,
      updater: node.updater ?? null,
      retry: start,
      refresh,
    }),
    [status, account, login, logout, client, node, start, refresh],
  );
  return (
    <SessionContext.Provider value={session}>
      <RiftContext.Provider value={loggedIn ? client : null}>
        {children}
      </RiftContext.Provider>
    </SessionContext.Provider>
  );
}
