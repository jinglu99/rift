import type { Speaker } from '@shared/agentswitch';
import { plainMessage } from '@shared/pasted';
import { type Offer, referTo } from '@shared/projectref';
import {
  pictures,
  type Quote,
  quoteOf,
  replyQuote,
  timed,
  TOO_MANY_QUOTES,
  turnReplies,
  withQuotes,
} from '@shared/quote';
import type { Block } from '@shared/state';
import type { TurnEnd } from '@shared/turns';
import { useCallback, useEffect, useMemo, useState } from 'react';

import { useKept } from './kept';

// useQuotes are what the message being written in a conversation quotes, wherever that is asked for.
export function useQuotes(key: string) {
  const [quotes, set] = useKept<Quote[]>(`quotes:${key}`, () => []);
  const [problem, setProblem] = useKept(`quotes-problem:${key}`, () => '');
  // add says whether they are all among what the message quotes now.
  const add = useCallback(
    (more: Quote[]): boolean => {
      const next = withQuotes(quotes, more);
      setProblem(next ? '' : TOO_MANY_QUOTES);
      if (next) set(next);
      return next !== null;
    },
    [quotes, set, setProblem],
  );
  return {
    quotes,
    problem,
    set,
    setProblem,
    add,
    // refer has the message be about a project, or some of the repositories in a group; it says what that is called in the
    // sentence, or null when it does not go.
    refer: (o: Offer, some?: string[]): string | null => {
      const got = referTo(quotes, o, some);
      setProblem(got.problem);
      if (got.problem) return null;
      set(got.quotes);
      return got.label;
    },
    remove: (i: number) => {
      set((all) => all.filter((_, j) => j !== i));
      setProblem('');
    },
    sent: (what: Quote[]) => set((all) => all.filter((q) => !what.includes(q))),
  };
}

// useQuoting turns what the user points at in a conversation into quotes.
export function useQuoting(p: {
  key: string;
  items: Block[];
  ends: Map<string, TurnEnd>;
  times: Map<string, string>;
  complete: boolean;
  loadEarlier: () => void;
  // Why an older page could not be loaded.
  stuck: string;
  agent: Speaker;
}) {
  const { items, ends, times, complete, agent, loadEarlier, stuck } = p;
  const { add, setProblem } = useQuotes(p.key);
  // The turn whose answer is to be quoted once all of it is loaded, by the event that ended it.
  const [wanted, setWanted] = useState<number | null>(null);
  const replies = useMemo(
    () => turnReplies(items, ends, complete),
    [items, ends, complete],
  );
  useEffect(() => {
    if (wanted === null) return;
    const r = replies.get(wanted);
    if (r && !r.whole && !stuck) return loadEarlier();
    setWanted(null);
    if (r?.whole) add([timed(replyQuote(r, agent), times)]);
    else if (r) setProblem(`这次回复还没有全部加载，没能引用：${stuck}`);
  }, [wanted, replies, loadEarlier, stuck, add, setProblem, agent, times]);
  return {
    has: (endSeq: number) => replies.has(endSeq),
    loading: wanted,
    turn: setWanted,
    // The quote of a message, or of a part of it.
    of: (b: Block, part?: string): Quote | null => {
      const q = quoteOf(b, agent, plainMessage);
      if (!q || part === undefined) return q && timed(q, times);
      const { images: _, ...rest } = q;
      return timed({ ...rest, ...pictures(part), text: part }, times);
    },
    add,
  };
}
