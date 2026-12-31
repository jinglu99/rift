import type { Speaker } from '../../shared/agentswitch';
import {
  type RefObject,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react';
import { plainMessage } from '../../shared/pasted';
import {
  type Offer,
  TOO_MANY_PROJECTS,
  withProject,
} from '../../shared/projectref';
import {
  MAX_QUOTES,
  pictures,
  type Quote,
  quotable,
  quoteOf,
  replyQuote,
  timed,
  TOO_MANY_QUOTES,
  turnReplies,
  withQuotes,
} from '../../shared/quote';
import type { Block } from '../../shared/state';
import type { TurnEnd } from '../../shared/turns';
import type { SetDraft } from './drafts';

// The messages a piece can be selected of to quote it.
export const quotableBlocks =
  '.me[data-key], .say[data-key], .answer[data-key], .fromcard[data-key]';

// useQuoting keeps what the message being written quotes, and turns what the user points at into quotes.
export function useQuoting(p: {
  // What the message quotes, kept with the rest of its draft.
  kept: [Quote[], SetDraft<Quote[]>];
  // Another conversation has nothing of this one's.
  reset: string;
  items: Block[];
  // Those out of sight, which the keyboard passes over.
  away: ReadonlySet<string>;
  ends: Map<string, TurnEnd>;
  times: Map<string, string>;
  complete: boolean;
  // loadEarlier loads the page before what is there.
  loadEarlier: () => void;
  // Why that could not be done.
  stuck: string;
  agent: Speaker;
  feed: RefObject<HTMLElement | null>;
  input: RefObject<HTMLTextAreaElement | null>;
  stay: () => void;
}) {
  const { items, away, ends, times, complete, agent, feed, input, stay } = p;
  const [quotes, set] = p.kept;
  const [problem, setProblem] = useState('');
  // The turn whose answer is to be quoted once all of it is loaded, by the event that ended it.
  const [wanted, setWanted] = useState<number | null>(null);
  // The line the keyboard is at while it picks one.
  const [aim, setAim] = useState<string | null>(null);

  useEffect(() => {
    setProblem('');
    setWanted(null);
    setAim(null);
  }, [p.reset]);

  // add says whether they are all among what the message quotes now.
  const add = useCallback(
    (more: Quote[]): boolean => {
      const next = withQuotes(quotes, more);
      setProblem(next ? '' : TOO_MANY_QUOTES);
      if (next) set(next);
      input.current?.focus();
      return next !== null;
    },
    [quotes, set, input],
  );

  // refer has the message be about a project, or some of the repositories in a group; it says what that is called in the
  // sentence, or null when it does not go.
  const refer = (o: Offer, some?: string[]): string | null => {
    const next = withProject(quotes, o, some, new Date());
    const problem = !next
      ? TOO_MANY_PROJECTS
      : next.quotes.length > MAX_QUOTES
        ? TOO_MANY_QUOTES
        : '';
    setProblem(problem);
    if (!next || problem) return null;
    set(next.quotes);
    return next.label;
  };

  const replies = useMemo(
    () => turnReplies(items, ends, complete),
    [items, ends, complete],
  );
  const { loadEarlier, stuck } = p;
  useEffect(() => {
    if (wanted === null) return;
    const r = replies.get(wanted);
    if (r && !r.whole && !stuck) return loadEarlier();
    setWanted(null);
    if (r && !r.whole)
      return setProblem(`这次回复还没有全部加载，没能引用：${stuck}`);
    if (r) add([timed(replyQuote(r, agent), times)]);
  }, [wanted, replies, loadEarlier, stuck, add, agent, times]);

  const ofBlock = (key: string, part?: string) => {
    const b = items.find((x) => x.key === key);
    const q = b && quoteOf(b, agent, plainMessage);
    if (!q) return;
    if (part === undefined) return add([timed(q, times)]);
    const { images: _, ...rest } = q;
    add([timed({ ...rest, ...pictures(part), text: part }, times)]);
  };

  const lines = useMemo(
    () =>
      aim === null
        ? []
        : quotable(items, ends, times, complete, agent, plainMessage).filter(
            (l) => !away.has(l.key),
          ),
    [aim, items, away, ends, times, complete, agent],
  );
  // What the keyboard is at stands out, and is in sight.
  useEffect(() => {
    if (!aim) return;
    const el = feed.current?.querySelector(`[data-key="${CSS.escape(aim)}"]`);
    if (!el) return;
    stay();
    el.scrollIntoView({ block: 'nearest' });
    el.classList.add('q-at');
    return () => el.classList.remove('q-at');
  }, [aim, feed, stay]);

  // onKeyDown takes the keys that pick a message, and says whether it did.
  const onKeyDown = (e: {
    key: string;
    altKey: boolean;
    preventDefault: () => void;
  }): boolean => {
    const up = e.key === 'ArrowUp';
    const down = e.key === 'ArrowDown';
    if (aim === null) {
      if (!up || !e.altKey) return false;
      const all = quotable(
        items,
        ends,
        times,
        complete,
        agent,
        plainMessage,
      ).filter((l) => !away.has(l.key));
      if (all.length === 0) return false;
      e.preventDefault();
      setAim(all[all.length - 1].key);
      return true;
    }
    e.preventDefault();
    const i = lines.findIndex((l) => l.key === aim);
    if (up || down) setAim(lines[i + (up ? -1 : 1)]?.key ?? aim);
    else if (e.key === 'Enter') {
      setAim(null);
      if (lines[i]) add([lines[i].quote]);
    } else if (e.key === 'Escape') setAim(null);
    return true;
  };

  return {
    quotes,
    set,
    problem,
    add,
    refer,
    remove: (i: number) => {
      set((all) => all.filter((_, j) => j !== i));
      setProblem('');
    },
    // More may have been quoted while the message was on its way.
    sent: (what: Quote[]) => set((all) => all.filter((q) => !what.includes(q))),
    replies,
    loading: wanted,
    quoteTurn: setWanted,
    quoteBlock: ofBlock,
    aiming: aim !== null,
    onKeyDown,
  };
}

export type Quoting = ReturnType<typeof useQuoting>;
