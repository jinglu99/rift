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
  // Where it was last, and how large, which tells the reader scrolling up from the window changing.
  const was = useRef({ top: 0, width: 0, height: 0 });
  const [away, setAway] = useState(false);
  const [unread, setUnread] = useState(false);

  const note = useCallback((el: HTMLElement) => {
    was.current = {
      top: el.scrollTop,
      width: el.clientWidth,
      height: el.clientHeight,
    };
  }, []);

  const pin = useCallback(
    (el: HTMLElement) => {
      el.scrollTop = el.scrollHeight;
      note(el);
    },
    [note],
  );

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
    setUnread(true);
    setAway(!atBottom(el));
  }, [ref, content, head, pin]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onScroll = () => {
      const bottom = atBottom(el);
      const { top, width, height } = was.current;
      const theirs =
        el.scrollTop < top - 1 &&
        el.clientWidth === width &&
        el.clientHeight === height;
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
    const size = new ResizeObserver(() => {
      if (follow.current) pin(el);
      else setAway(!atBottom(el));
    });
    size.observe(el);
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
  }, [ref, note, pin]);

  // stay stops following before a jump elsewhere in the feed, so new output cannot pull it back first.
  const stay = useCallback(() => {
    follow.current = false;
    placed.current = false;
    setAway(true);
  }, []);

  // lead puts the reader at top, and there they stay until they move on their own.
  const lead = useCallback(
    (top: number) => {
      const el = ref.current;
      if (!el) return;
      follow.current = false;
      placed.current = true;
      jumping.current = false;
      el.scrollTop = top;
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
