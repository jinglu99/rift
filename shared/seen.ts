import type { DeviceTask } from './state';
import type { SetSeenRequest } from './types';

// Seen is what the user has looked at on this client: of each task how it was then, by its updated_at, and when that was
// here (decision 0149). Comparing the device's times with one another leaves the difference between two clocks out.
// What they looked at on the others comes with the task (decision 0191).
export type Seen = {
  // Whose it is.
  user: string;
  // What has not changed since then counts as seen: from before this was kept, or too long ago to keep.
  since: number;
  // to is how far the user read when they left before the end of what was new; without it they saw all of it. It is only
  // for where the conversation opens: having been opened, the task counts as seen.
  at: Record<string, { up: number; on: number; to?: number }>;
};

const keepFor = 30 * 24 * 60 * 60 * 1000;

export const freshSeen = (user: string, now: number): Seen => ({
  user,
  since: now,
  at: {},
});

// asSeen takes what was stored, or starts over for another user or when it cannot be read.
export function asSeen(stored: unknown, user: string, now: number): Seen {
  const s = (stored ?? {}) as Partial<Seen>;
  if (s.user !== user || typeof s.since !== 'number' || !s.at)
    return freshSeen(user, now);
  const since = Math.max(s.since, now - keepFor);
  const at = Object.fromEntries(
    Object.entries(s.at).filter(([, v]) => v?.up > since || v?.on > since),
  );
  return { user, since, at };
}

const ended = (t: DeviceTask) =>
  t.status !== 'running' && t.status !== 'waiting';

const mine = (t: DeviceTask, me: string) =>
  !t.created_by || t.created_by === me;

const ms = (at?: string) => (at && Date.parse(at)) || 0;

// isUnseen: it came to an end, or changed after it had, and the user has not looked since. What others start is not
// news to them.
export function isUnseen(t: DeviceTask, me: string, seen?: Seen): boolean {
  if (!seen || !ended(t) || !mine(t, me)) return false;
  return (
    ms(t.updated_at) >
    Math.max(seen.at[t.key]?.up ?? 0, ms(t.seen_at), seen.since)
  );
}

// lastOpened is when the user last had it before them; for one they never opened, when it last changed.
export const lastOpened = (t: DeviceTask, me: string, seen?: Seen): number =>
  Math.max(
    seen?.at[t.key]?.on ?? 0,
    // Of somebody else's it says when they had it open.
    mine(t, me) ? ms(t.opened_at) : 0,
  ) || ms(t.updated_at);

// seenToTell is what the user looked at here that the task's device does not know yet, or null.
export function seenToTell(
  t: DeviceTask,
  me: string,
  seen: Seen,
): SetSeenRequest | null {
  const here = seen.at[t.key];
  if (!here || !mine(t, me)) return null;
  const up = ms(t.updated_at);
  const req: SetSeenRequest = {
    // While it runs every step changes it, and none of them is what they will want to know of.
    ...(ended(t) && here.up >= up && ms(t.seen_at) < up
      ? { seen_at: t.updated_at }
      : {}),
    ...(here.on > ms(t.opened_at)
      ? { opened_at: new Date(here.on).toISOString() }
      : {}),
  };
  return Object.keys(req).length ? req : null;
}

// seenTeller tells the devices what was looked at here, one after another and each thing once. tell resolves with
// whether the device answered at all: if so there is no use in saying it again, as an older riftd refuses it each time.
export function seenTeller(
  tell: (t: DeviceTask, req: SetSeenRequest) => Promise<boolean>,
) {
  const told = new Map<string, string>();
  let last: Promise<void> = Promise.resolve();
  return (
    tasks: DeviceTask[],
    me: string,
    seen: Seen,
    online: (device: string) => boolean,
  ) => {
    for (const t of tasks) {
      if (!online(t.device)) {
        told.delete(t.key);
        continue;
      }
      const req = seenToTell(t, me, seen);
      if (!req) continue;
      const what = JSON.stringify(req);
      if (told.get(t.key) === what) continue;
      told.set(t.key, what);
      last = last.then(async () => {
        const answered = await tell(t, req).catch(() => false);
        if (!answered && told.get(t.key) === what) told.delete(t.key);
      });
    }
  };
}

// see marks tasks as looked at; opened says they were, and not just told to be. own is how much longer changes are the
// user's own and no news to them. to is how far they read, when that is not all of it.
export function see(
  s: Seen,
  tasks: DeviceTask[],
  now: number,
  {
    opened = true,
    own = 0,
    to,
  }: { opened?: boolean; own?: number; to?: number } = {},
): Seen {
  const at = { ...s.at };
  for (const t of tasks) {
    const up = Date.parse(t.updated_at);
    const read = own ? at[t.key]?.to : to;
    at[t.key] = {
      up: Math.max(at[t.key]?.up ?? 0, own ? Math.max(up, now) + own : up),
      on: opened ? now : (at[t.key]?.on ?? 0),
      ...(read === undefined ? {} : { to: read }),
    };
  }
  return { ...s, at };
}
