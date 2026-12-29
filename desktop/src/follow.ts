import {
  type RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';

// Within this distance of the bottom the feed counts as "at the bottom" and keeps following new
// output; same threshold as the phone.
export const followSlack = 48;

export type ScrollBox = {
  scrollTop: number;
  scrollHeight: number;
  clientHeight: number;
};

export const atBottom = (el: ScrollBox) =>
  el.scrollHeight - el.scrollTop - el.clientHeight <= followSlack;

const belowTop = (el: HTMLElement, at: HTMLElement) =>
  at.getBoundingClientRect().top - el.getBoundingClientRect().top;

// Noted is where a feed was and how large, and whether that was its end.
export type Noted = {
  top: number;
  width: number;
  height: number;
  bottom: boolean;
};

// resized is whether el has another size than noted, and then whether it was at its end before that: 'end', or 'moved'.
// What is in it may have changed since it was noted, and is as tall as before the change unless it wraps elsewhere now.
export function resized(
  was: Noted,
  el: ScrollBox & { clientWidth: number },
): 'end' | 'moved' | null {
  if (el.clientWidth === was.width && el.clientHeight === was.height)
    return null;
  const ended =
    el.clientWidth === was.width
      ? atBottom({
          scrollTop: el.scrollTop,
          scrollHeight: el.scrollHeight,
          clientHeight: was.height,
        })
      : was.bottom;
  return ended ? 'end' : 'moved';
}

// What the reader scrolls with; anything else that moves the feed is not them.
const reading = ['wheel', 'touchmove', 'pointerdown'] as const;
const readingKeys = new Set([
  'PageUp',
  'PageDown',
  'Home',
  'End',
  'ArrowUp',
  'ArrowDown',
  ' ',
]);

// useFollow keeps a scrolling feed pinned to its newest output only while the reader is at the
// bottom; scrolling up stops it, and coming back down (or toBottom) resumes it.
export function useFollow(
  ref: RefObject<HTMLElement | null>,
  content: unknown,
  reset: unknown,
  // Identifies what is first on screen: a page added above it must not look like new output.
  head?: unknown,
) {
  const follow = useRef(true);
  const firstHead = useRef<unknown>(head);
  // A smooth jump passes through positions away from the bottom; those must not stop following.
  const jumping = useRef(false);
  // The reader was led to a place and has not moved since: even at the bottom, what comes in does not take them along.
  const placed = useRef(false);
  // What they were led to, how far below the top of the feed it is, and how tall all of it is then.
  const mark = useRef<{ at: HTMLElement; below: number; tall: number } | null>(
    null,
  );
  // Where it was last, and how large, which tells the reader scrolling up from the window changing.
  const was = useRef<Noted>({ top: 0, width: 0, height: 0, bottom: true });
  const [away, setAway] = useState(false);
  const [unread, setUnread] = useState(false);

  const note = useCallback((el: HTMLElement) => {
    was.current = {
      top: el.scrollTop,
      width: el.clientWidth,
      height: el.clientHeight,
      bottom: atBottom(el),
    };
  }, []);

  const pin = useCallback(
    (el: HTMLElement) => {
      el.scrollTop = el.scrollHeight;
      note(el);
    },
    [note],
  );

  // keep puts back what they were led to: the browser may take something else to hold still, further down.
  const keep = useCallback((el: HTMLElement) => {
    const m = mark.current;
    if (!placed.current || !m?.at.isConnected) return;
    const off = belowTop(el, m.at) - m.below;
    if (Math.abs(off) > 1) el.scrollTop += off;
    mark.current = {
      at: m.at,
      below: belowTop(el, m.at),
      tall: el.scrollHeight,
    };
  }, []);

  const toBottom = useCallback(
    (smooth = false) => {
      follow.current = true;
      placed.current = false;
      setAway(false);
      setUnread(false);
      firstHead.current = undefined;
      const el = ref.current;
      if (!el) return;
      jumping.current = smooth;
      el.scrollTo({
        top: el.scrollHeight,
        behavior: smooth ? 'smooth' : 'instant',
      });
      note(el);
    },
    [ref, note],
  );

  useLayoutEffect(() => toBottom(), [reset, toBottom]);

  useLayoutEffect(() => {
    const prepended =
      head !== undefined &&
      firstHead.current !== undefined &&
      firstHead.current !== head;
    firstHead.current = head;
    if (prepended) return;
    const el = ref.current;
    if (!el) return;
    if (follow.current) return pin(el);
    keep(el);
    setUnread(true);
    // The new size of the window can be there before anything tells of it.
    if (resized(was.current, el) === 'end') pin(el);
    else note(el);
    setAway(!atBottom(el));
  }, [ref, content, head, pin, note, keep]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onScroll = () => {
      const bottom = atBottom(el);
      const m = mark.current;
      // It moved with nothing new in it, as when the browser finds a word: that is where they want to be.
      if (
        m &&
        el.scrollHeight === m.tall &&
        Math.abs(belowTop(el, m.at) - m.below) > 1
      )
        mark.current = null;
      const size = resized(was.current, el);
      const theirs = el.scrollTop < was.current.top - 1 && !size;
      // It can be told of before the window that changed is.
      if (size === 'end' && !jumping.current) return pin(el);
      note(el);
      if (jumping.current && !bottom) return;
      jumping.current = false;
      if (placed.current) return setAway(!bottom);
      if (follow.current && !bottom && !theirs) return pin(el);
      follow.current = bottom;
      setAway(!bottom);
      if (bottom) setUnread(false);
    };
    const onEnd = () => {
      jumping.current = false;
      onScroll();
    };
    const onRead = () => {
      placed.current = false;
      jumping.current = false;
    };
    const onKey = (e: KeyboardEvent) => {
      if (readingKeys.has(e.key)) onRead();
    };
    // A window that is resized wraps the text elsewhere and shows more or less of it, without anybody scrolling.
    // What is in it can change its height too, which leaves the reader where they are but maybe no longer at the end, or
    // there at last.
    const size = new ResizeObserver((all) => {
      const own = all.some((e) => e.target === el);
      if (own && (follow.current || resized(was.current, el) === 'end'))
        return pin(el);
      if (follow.current) return;
      keep(el);
      note(el);
      setAway(!atBottom(el));
    });
    size.observe(el);
    const inside = el.firstElementChild;
    if (inside) size.observe(inside, { box: 'border-box' });
    el.addEventListener('scroll', onScroll, { passive: true });
    el.addEventListener('scrollend', onEnd);
    for (const e of reading) el.addEventListener(e, onRead, { passive: true });
    window.addEventListener('keydown', onKey);
    return () => {
      size.disconnect();
      el.removeEventListener('scroll', onScroll);
      el.removeEventListener('scrollend', onEnd);
      for (const e of reading) el.removeEventListener(e, onRead);
      window.removeEventListener('keydown', onKey);
    };
  }, [ref, note, pin, keep]);

  // stay stops following before a jump elsewhere in the feed, until the reader moves on their own: new output neither
  // pulls it back first nor takes them along once there, near the end as it may be.
  const stay = useCallback(() => {
    follow.current = false;
    placed.current = true;
    mark.current = null;
    jumping.current = false;
    setAway(true);
  }, []);

  // lead puts the reader at top, for the sake of what is given, and there they stay until they move on their own.
  const lead = useCallback(
    (top: number, at?: HTMLElement) => {
      const el = ref.current;
      if (!el) return;
      follow.current = false;
      placed.current = true;
      jumping.current = false;
      el.scrollTop = top;
      mark.current = at
        ? { at, below: belowTop(el, at), tall: el.scrollHeight }
        : null;
      note(el);
      setAway(!atBottom(el));
      setUnread(true);
    },
    [ref, note],
  );

  // led is whether the reader still is where they were led to.
  const led = useCallback(() => placed.current, []);

  return { away, unread, toBottom, stay, lead, led };
}
