import { useEffect, useRef } from 'react';
import { AppState } from 'react-native';

// usePoll calls fn now and every ms while active, but not with the app put away, and at once when it is back.
export function usePoll(fn: () => void, ms: number, active: boolean) {
  const latest = useRef(fn);
  latest.current = fn;
  useEffect(() => {
    if (!active) return;
    latest.current();
    const timer = setInterval(() => {
      if (AppState.currentState !== 'background') latest.current();
    }, ms);
    const sub = AppState.addEventListener('change', (s) => {
      if (s === 'active') latest.current();
    });
    return () => {
      clearInterval(timer);
      sub.remove();
    };
  }, [ms, active]);
}
