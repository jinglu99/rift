import { useCallback, useLayoutEffect, useRef } from 'react';

// Longer than the taps of a double tap are apart.
const moment = 500;

// useSettled tells whether what is on screen, named by what, has been there for a moment. A tap before that was meant
// for what was there before.
export function useSettled(what: string): () => boolean {
  const shown = useRef({ what, at: 0 });
  useLayoutEffect(() => {
    shown.current = { what, at: performance.now() };
  }, [what]);
  return useCallback(() => performance.now() - shown.current.at >= moment, []);
}
