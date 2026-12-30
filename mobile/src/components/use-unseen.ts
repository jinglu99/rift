import type { Block, DeviceTask } from '@shared/state';
import type { Event } from '@shared/types';
import {
  firstUnseen,
  lineAt,
  readOn,
  seenUntil,
  unseenIndex,
} from '@shared/unseen';
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';

import type { useFollow } from '@/components/use-follow';
import { useSeeing } from '@/components/use-seeing';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';

// How long after the user is back on a page that stayed open what they missed may still be coming in.
const CATCH_UP = 5000;

// How much of what came before stays in sight above what the reader is led to.
export const ABOVE = 80;

// How much the line above what is new takes, with the space below it.
const LINE = 18 + space.md;

// Visit is one time the page is on screen: what the user knew when it began, how far leading them on from there is, and
// how far they have read by now.
type Visit = {
  n: number;
  on: boolean;
  until: number;
  read: number;
  began: number;
  state: 'new' | 'looking' | 'over';
  // They were taken to the top, where it says why there is no more.
  told?: boolean;
  // The event the line above what is new goes before (lineAt).
  line?: number | null;
};

// useUnseen has the page start at the block the user has not seen first, each time it comes on screen: when it is
// opened, and when they come back to it from another page or another app. It keeps how far they read (useSeeing).
export function useUnseen(p: {
  task: DeviceTask | undefined;
  // All of them, and those that show.
  events: Event[] | undefined;
  visible: Event[];
  items: Block[];
  // The newest of the conversation is loaded, and whether that is all of it.
  ready: boolean;
  complete: boolean;
  // Neither that nor older pages can be loaded now.
  failed: boolean;
  // They come for something else in it.
  led: boolean;
  follow: ReturnType<typeof useFollow>;
  loadEarlier(): void;
}) {
  const { task } = p;
  const { me, seen } = useTaskStore();
  const { lead: leadTo, hold, view } = p.follow;
  const [target, setTarget] = useState<{ key: string; n: number }>();
  // The page has shown where it starts.
  const [placed, setPlaced] = useState(false);
  const targets = useRef(0);
  const ledTo = useRef(0);
  const visit = useRef<Visit>({
    n: 0,
    on: false,
    until: 0,
    read: 0,
    began: 0,
    state: 'over',
  });
  // Where each block ends, by its key.
  const ends = useRef(new Map<string, number>());
  const place = useCallback(
    (key: string, y: number, height: number) =>
      void ends.current.set(key, y + height),
    [],
  );

  const now = useRef(p);
  now.current = p;
  const read = useRef(() => {
    const v = visit.current;
    const { visible, items } = now.current;
    // On the way to where they start, they have read nothing of it.
    if (v.state === 'over' && ledTo.current === targets.current) {
      const { bottom, end } = view();
      v.read = readOn(visible, items, v.read, end, (key) => {
        const at = ends.current.get(key);
        return at !== undefined && at <= bottom + 1;
      });
    }
    const last = Date.parse(visible[visible.length - 1]?.ts ?? '');
    return v.read === Infinity || v.read >= last ? undefined : v.read;
  });
  const looking = useSeeing(task, p.events, read);
  // Before useSeeing marks it all as seen.
  if (visit.current.on !== looking) {
    const until = looking && task ? seenUntil(task, me, seen) : undefined;
    visit.current =
      until === undefined
        ? { ...visit.current, on: false }
        : {
            n: visit.current.n + 1,
            on: true,
            until,
            read: until,
            began: Date.now(),
            state: 'new',
          };
  }

  // Once it is known it stays there, whatever comes in. For one who is back, what they missed can still be on its way.
  const v = visit.current;
  if (v.line === undefined && looking && p.ready && task) {
    const late = v.n > 1 && Date.now() - v.began > CATCH_UP;
    const line = late
      ? null
      : lineAt(p.visible, v.until, p.complete, task.created_at);
    if (line !== null || v.n === 1 || late) v.line = line;
  }
  const { line } = v;
  const newFrom =
    typeof line === 'number' && p.visible.some((e) => e.seq === line)
      ? p.items[unseenIndex(p.items, line)]?.key
      : undefined;

  const settle = useCallback(() => {
    visit.current.state = 'over';
    setPlaced(true);
    hold(false);
  }, [hold]);
  // Out of sight, it stays where they left it.
  useEffect(() => {
    if (!looking) return;
    const { n } = visit.current;
    const timer =
      n > 1 &&
      setTimeout(() => {
        if (visit.current.n === n && visit.current.state === 'new') settle();
      }, CATCH_UP);
    return () => {
      if (timer) clearTimeout(timer);
      hold(true);
    };
  }, [looking, hold, settle]);

  useLayoutEffect(() => {
    const v = visit.current;
    if (!task || !looking || v.state === 'over') return;
    const again = v.n > 1;
    // Where they stopped reading, or were led, goes before it.
    if (again ? p.follow.away && v.state === 'new' : p.led) return settle();
    const show = (b: Block | undefined) => {
      if (b) setTarget({ key: b.key, n: ++targets.current });
      else settle();
    };
    if (!p.ready) return;
    const first = firstUnseen(p.visible, v.until, p.complete, task.created_at);
    if (!first) {
      const last = p.visible[p.visible.length - 1];
      const wrote = last?.type === 'user_message' && !last.from?.length;
      if (!again || (wrote && Date.parse(last.ts) >= v.began)) settle();
      return;
    }
    if (first.more) {
      v.state = 'looking';
      if (p.failed && !v.told) {
        v.told = true;
        show(p.items[0]);
      }
      return p.loadEarlier();
    }
    v.state = 'over';
    show(p.items[unseenIndex(p.items, first.seq)]);
  });

  const found = useCallback(
    (y: number) => {
      const n = target?.n ?? 0;
      if (ledTo.current === n) return;
      ledTo.current = n;
      setPlaced(true);
      const line = target?.key === newFrom ? LINE : 0;
      leadTo(Math.max(0, y - line - ABOVE));
    },
    [target, newFrom, leadTo],
  );
  // drop is for when they go somewhere by themselves.
  const drop = useCallback(() => {
    visit.current.state = 'over';
    setPlaced(true);
  }, []);
  const clear = useCallback(() => {
    drop();
    setTarget(undefined);
  }, [drop]);
  const noteRead = useCallback(() => void read.current(), []);
  return {
    target,
    found,
    place,
    noteRead,
    // The page is the one before the user, at the place where they start.
    looking: looking && placed,
    // Not known yet where it starts; nothing is to show before, which would only jump.
    unplaced: looking && !placed && !p.failed,
    searching: visit.current.state === 'looking' && !p.failed,
    // The block that what is new to them starts with, by its key.
    newFrom,
    drop,
    clear,
  };
}
