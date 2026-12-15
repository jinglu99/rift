import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from 'react';
import { AppState } from 'react-native';

import { type Fetch, httpClient, type RiftClient } from './client';
import { RiftContext } from './context';
import { type JoinLink, joinLinkString } from './join-link';
import { nodeErrorMessage, type RiftNode } from './node';

export type SessionStatus =
  | { status: 'starting' }
  | { status: 'needs-join' }
  | { status: 'joining' }
  | { status: 'ready' }
  | { status: 'error'; error: string };

type Session = SessionStatus & {
  // Resolves with an error message for the join screen, or null once joined.
  join(link: JoinLink): Promise<string | null>;
  retry(): void;
};

const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
  const s = useContext(SessionContext);
  if (!s) throw new Error('useSession outside RiftProvider');
  return s;
}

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

  const connect = useCallback(
    async (link: string) => {
      const addr = await node.start(link);
      setClient(httpClient(addr.url, addr.secret, doFetch));
      setStatus({ status: 'ready' });
    },
    [node, doFetch],
  );

  const comeOnline = useCallback(() => {
    setStatus({ status: 'starting' });
    connect('').catch((e) =>
      setStatus({ status: 'error', error: nodeErrorMessage(e) }),
    );
  }, [connect]);

  useEffect(() => {
    if (node.joined()) comeOnline();
    else setStatus({ status: 'needs-join' });
  }, [node, comeOnline]);

  useEffect(() => {
    // Connections pooled before the app was suspended may be dead (prototype C).
    const sub = AppState.addEventListener('change', (s) => {
      if (s === 'active') node.resume();
    });
    return () => sub.remove();
  }, [node]);

  const join = useCallback(
    async (link: JoinLink) => {
      setStatus({ status: 'joining' });
      try {
        await connect(joinLinkString(link));
        return null;
      } catch (e) {
        setStatus({ status: 'needs-join' });
        return nodeErrorMessage(e);
      }
    },
    [connect],
  );

  const session = useMemo(
    () => ({ ...status, join, retry: comeOnline }),
    [status, join, comeOnline],
  );
  return (
    <SessionContext.Provider value={session}>
      <RiftContext.Provider value={client}>{children}</RiftContext.Provider>
    </SessionContext.Provider>
  );
}
