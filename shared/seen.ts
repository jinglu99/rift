import type { DeviceTask } from './state';

// Seen is what the user has looked at on this client: of each task how it was then, by its updated_at, and when that was
// here (decision 0149). Comparing the device's times with one another leaves the difference between two clocks out.
export type Seen = {
  // Whose it is.
  user: string;
  // What has not changed since then counts as seen: from before this was kept, or too long ago to keep.
  since: number;
  at: Record<string, { up: number; on: number }>;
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

// isUnseen: it came to an end, or changed after it had, and the user has not looked since. What others start is not
// news to them.
export function isUnseen(t: DeviceTask, me: string, seen?: Seen): boolean {
  if (!seen || !ended(t) || (t.created_by && t.created_by !== me)) return false;
  return (
    Date.parse(t.updated_at) > Math.max(seen.at[t.key]?.up ?? 0, seen.since)
  );
}

// lastOpened is when the user last had it before them; for one they never opened, when it last changed.
export const lastOpened = (t: DeviceTask, seen?: Seen): number =>
  seen?.at[t.key]?.on || Date.parse(t.updated_at);

// see marks tasks as looked at; opened says they were, and not just told to be. own is how much longer changes are the
// user's own and no news to them.
export function see(
  s: Seen,
  tasks: DeviceTask[],
  now: number,
  { opened = true, own = 0 }: { opened?: boolean; own?: number } = {},
): Seen {
  const at = { ...s.at };
  for (const t of tasks) {
    const up = Date.parse(t.updated_at);
    at[t.key] = {
      up: Math.max(at[t.key]?.up ?? 0, own ? Math.max(up, now) + own : up),
      on: opened ? now : (at[t.key]?.on ?? 0),
    };
  }
  return { ...s, at };
}
