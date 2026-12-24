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
  const [away, setAway] = useState(false);
  const [unread, setUnread] = useState(false);

  const toBottom = useCallback(
    (smooth = false) => {
      follow.current = true;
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
    },
    [ref],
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
    if (follow.current) el.scrollTop = el.scrollHeight;
    else setUnread(true);
  }, [ref, content, head]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onScroll = () => {
      const bottom = atBottom(el);
      if (jumping.current && !bottom) return;
      jumping.current = false;
      follow.current = bottom;
      setAway(!bottom);
      if (bottom) setUnread(false);
    };
    const onEnd = () => {
      jumping.current = false;
      onScroll();
    };
    el.addEventListener('scroll', onScroll, { passive: true });
    el.addEventListener('scrollend', onEnd);
    return () => {
      el.removeEventListener('scroll', onScroll);
      el.removeEventListener('scrollend', onEnd);
    };
  }, [ref]);

  // stay stops following before a jump elsewhere in the feed, so new output cannot pull it back first.
  const stay = useCallback(() => {
    follow.current = false;
    setAway(true);
  }, []);

  return { away, unread, toBottom, stay };
}
