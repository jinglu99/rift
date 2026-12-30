import type { BossRow, BossWork } from '@shared/bosswork';
import {
  type Mention,
  named,
  nextMention,
  overWith,
  settled,
  sought,
} from '@shared/mention';
import { calledAs, findWork } from '@shared/workquote';
import { type RefObject, useEffect, useState } from 'react';
import type { TextInputInstance } from 'react-native';

// useMention lets an "@" in a message to a boss find what it gave away (decision 0263); picking one quotes it and leaves
// its name in the sentence.
export function useMention(p: {
  // Missing where a message is not for a boss, or nothing can be sent now.
  work?: BossWork;
  text: string;
  setText(t: string): void;
  input: RefObject<TextInputInstance | null>;
  // Says whether it is quoted now.
  onPick(r: BossRow): boolean;
}) {
  const { work, text, setText, input } = p;
  // Where the cursor goes once the input has that text.
  const [caret, setCaret] = useState<{ at: number; of: string } | null>(null);
  useEffect(() => {
    if (!caret) return;
    setCaret(null);
    if (caret.of === text) input.current?.setSelection?.(caret.at, caret.at);
  }, [caret, text, input]);
  // of is the text it is in: once that is changed by anyone but the user typing, nothing is looked for.
  const [look, setLook] = useState<{ at: Mention; of: string } | null>(null);
  const at = work && look?.of === text ? look.at : null;
  const q = at ? sought(text, at) : '';
  // Letters may be a word that is still being chosen for: until it is, the list stays as it was.
  const exact = at && work ? findWork(work, q) : [];
  const word = exact.length > 0 ? q : settled(q);
  const rows =
    at && work && exact.length === 0 && word !== q
      ? findWork(work, word)
      : exact;
  const pick = (r: BossRow) => {
    setLook(null);
    if (!at || !p.onPick(r)) return;
    const next = named(text, at, calledAs(r));
    setText(next.text);
    setCaret({ at: next.at, of: next.text });
  };
  return {
    open: at !== null,
    q: word,
    rows,
    pick,
    typed: (next: string) => {
      const now = work ? nextMention(at, text, next) : null;
      const over =
        now &&
        work &&
        overWith(sought(next, now)) &&
        findWork(work, sought(next, now)).length === 0;
      setLook(now && !over ? { at: now, of: next } : null);
    },
    // begin is an "@" typed for the user, at the end.
    begin: () => {
      const next = `${text}@`;
      setText(next);
      setLook({ at: { from: text.length, to: next.length }, of: next });
    },
    // What Enter on a keyboard does instead of sending, while the list is there.
    enter:
      at === null ? undefined : () => (rows[0] ? pick(rows[0]) : setLook(null)),
  };
}
