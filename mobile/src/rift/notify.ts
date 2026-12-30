import { loadEnabled, saveEnabled } from '@shared/notify';
import { needsYou } from '@shared/sessionlist';
import { useEffect, useState, useSyncExternalStore } from 'react';
import { AppState } from 'react-native';

import { local } from './local';
import { useSession, useUser } from './session';
import { useTaskStore } from './tasks';

const BACKGROUND = 'rift.notify.background';
const ASKED = 'rift.notify.asked';

export type NotifyPrefs = {
  enabled: boolean;
  // Also while the app is put away.
  background: boolean;
};

const listeners = new Set<() => void>();
const read = (): NotifyPrefs => ({
  enabled: loadEnabled(local),
  background: local.getItem(BACKGROUND) === 'true',
});
let now = read();
const current = () => {
  const next = read();
  if (next.enabled !== now.enabled || next.background !== now.background)
    now = next;
  return now;
};
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
};

export const useNotifyPrefs = () => useSyncExternalStore(subscribe, current);

export function setNotifyPrefs(part: Partial<NotifyPrefs>) {
  if (part.enabled !== undefined) saveEnabled(local, part.enabled);
  if (part.background !== undefined)
    local.setItem(BACKGROUND, String(part.background));
  for (const l of listeners) l();
}

// useActive is whether the app is on screen; what was opened over it is asked for again after it.
export function useActive(): boolean {
  const [active, setActive] = useState(AppState.currentState !== 'background');
  useEffect(() => {
    const sub = AppState.addEventListener('change', (s) =>
      setActive(s !== 'background'),
    );
    return () => sub.remove();
  }, []);
  return active;
}

// useNotifying keeps the node telling of tasks as the user wants it; viewing is the task on screen.
export function useNotifying(viewing: string | undefined) {
  const { notifier } = useSession();
  const user = useUser();
  const { enabled, background } = useNotifyPrefs();
  const active = useActive();
  const { state, me, deviceOnline, muted, markKeys } = useTaskStore();

  const seeing = (active && viewing) || '';
  // The node writes them down each time, and every word of a task makes them anew.
  const quiet = JSON.stringify({
    muted: [...muted],
    projects: Object.fromEntries(markKeys),
  });
  useEffect(() => {
    notifier?.set({ enabled, ...JSON.parse(quiet), viewing: seeing });
    if (seeing) notifier?.dismiss(seeing);
  }, [notifier, enabled, quiet, seeing]);

  // A service can only be started while the app is on screen, so it is there before the app is put away.
  const stays = background && !!notifier?.background;
  const on = !!user && enabled && (active || stays);
  useEffect(() => {
    if (!notifier || user === undefined) return;
    const apply = () => {
      (on ? notifier.watch(stays) : notifier.unwatch()).catch(() => {});
    };
    apply();
    if (!on) return;
    // Whatever could not be started, or the system ended while the app was put away, starts again on return.
    const sub = AppState.addEventListener('change', (s) => {
      if (s === 'active') apply();
    });
    return () => sub.remove();
  }, [notifier, user, on, stays]);

  // Asked once, when there is something to tell of.
  const busy = Object.values(state.tasks).some(
    (t) => t.status === 'running' || needsYou(t, me, deviceOnline),
  );
  useEffect(() => {
    if (!notifier || !on || !busy || local.getItem(ASKED)) return;
    local.setItem(ASKED, 'true');
    void notifier
      .mayNotify()
      .then((may) => (may ? undefined : notifier.askToNotify()))
      .catch(() => {});
  }, [notifier, on, busy]);
}
