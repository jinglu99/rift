import type { BossRow, BossWork } from '@shared/bosswork';
import {
  type Mark,
  markOf,
  type Mention,
  named,
  nextMention,
  overWith,
  settled,
  sought,
} from '@shared/mention';
import { findOffers, type Offer, takenWhole } from '@shared/projectref';
import { slashKey } from '@shared/slash';
import { calledAs, findWork } from '@shared/workquote';
import { type RefObject, useEffect, useRef, useState } from 'react';
import type { TextInputInstance } from 'react-native';

// How long an input may take to show a text it was given.
const SETTLES = 500;

// useMention lets an "@" in a message to a boss find what it gave away (decision 0263) and a "#" the user's projects
// (decision 0294); picking one has the message be about it and leaves its name in the sentence.
export function useMention(p: {
  // Each is missing where a message is not for a boss, or nothing can be sent now.
  work?: BossWork;
  offers?: Offer[];
  // The names in the text that stand for projects.
  labels: string[];
  text: string;
  setText(t: string): void;
  input: RefObject<TextInputInstance | null>;
  // Says whether it is quoted now.
  onPick?(r: BossRow): boolean;
  // Has the message be about a project, or some of the repositories in a group. It says what that is called in the
  // sentence, or null when it cannot be.
  onRefer?(o: Offer, some?: string[]): string | null;
}) {
  const { work, offers, labels, text, setText, input } = p;
  // Where the cursor goes once the input has that text.
  const [caret, setCaret] = useState<{ at: number; of: string } | null>(null);
  // A text with tags gets to the input after the cursor was told where to go, and takes it along: it is told again when
  // it turns up elsewhere right after.
  const wanted = useRef<{ at: number; of: string; until: number } | null>(null);
  useEffect(() => {
    if (!caret) return;
    setCaret(null);
    if (caret.of !== text) return;
    wanted.current = { ...caret, until: Date.now() + SETTLES };
    input.current?.setSelection?.(caret.at, caret.at);
  }, [caret, text, input]);
  // of is the text it is in: once that is changed by anyone but the user typing, nothing is looked for.
  const [look, setLook] = useState<{ at: Mention; of: string } | null>(null);
  // Where the keys of a keyboard are in the list; null until one was pressed.
  const [index, setIndex] = useState<number | null>(null);
  // Where the cursor was last seen.
  const [seen, setSeen] = useState(0);
  // The group some of whose repositories are being picked.
  const [group, setGroup] = useState<Offer | null>(null);
  const marks: Mark[] = [
    ...(work ? ['@' as const] : []),
    ...(offers ? ['#' as const] : []),
  ];
  const mark = look?.of === text ? markOf(text, look.at) : null;
  const at = mark && marks.includes(mark) ? look!.at : null;
  const found = (of: Mark, q: string) => ({
    tasks: of === '@' && work ? findWork(work, q) : [],
    projects: of === '#' && offers ? findOffers(offers, q) : [],
  });
  const countOf = (f: ReturnType<typeof found>) =>
    f.tasks.length + f.projects.length;
  const q = at ? sought(text, at) : '';
  // Letters may be a word that is still being chosen for: until it is, the list stays as it was.
  const exact = at && mark ? found(mark, q) : { tasks: [], projects: [] };
  const word = countOf(exact) > 0 ? q : settled(q);
  const rows =
    at && mark && countOf(exact) === 0 && word !== q
      ? found(mark, word)
      : exact;
  const count = countOf(rows);
  const selected = index === null ? null : Math.min(index, count - 1);
  const put = (name: string | null) => {
    setLook(null);
    setGroup(null);
    if (!at || name === null) return;
    const next = named(text, at, name);
    setText(next.text);
    setCaret({ at: next.at, of: next.text });
  };
  const pick = (r: BossRow) => put(p.onPick?.(r) ? calledAs(r) : null);
  const refer = (o: Offer, some?: string[]) =>
    put(p.onRefer?.(o, some) ?? null);
  const enter = () => {
    const i = selected ?? 0;
    if (rows.projects[i]) refer(rows.projects[i]);
    else if (rows.tasks[i]) pick(rows.tasks[i]);
    else setLook(null);
  };
  // Elsewhere in the text the key moves the cursor, as always.
  const opens = at && seen === at.to ? rows.projects[selected ?? 0] : undefined;
  return {
    open: at !== null,
    mark: at && mark,
    q: word,
    rows,
    selected,
    pick,
    refer,
    group: at && group,
    into: setGroup,
    // typed says whether it was enough: what is left of a name that one key took from goes as well.
    typed: (next: string): boolean => {
      wanted.current = null;
      const whole = takenWhole(text, next, labels);
      if (whole) {
        setLook(null);
        setText(whole.text);
        setCaret({ at: whole.at, of: whole.text });
        return true;
      }
      const now = marks.length ? nextMention(at, text, next, marks) : null;
      const q = now && sought(next, now);
      const over =
        now && q && overWith(q) && countOf(found(markOf(next, now), q)) === 0;
      setLook(now && !over ? { at: now, of: next } : null);
      setIndex(null);
      return false;
    },
    moved: (to: number) => {
      const w = wanted.current;
      if (w && w.of === text && w.at !== to && Date.now() < w.until)
        input.current?.setSelection?.(w.at, w.at);
      else setSeen(to);
    },
    // begin is a mark typed for the user, at the end.
    begin: (what: Mark) => {
      const next = `${text}${what}`;
      setText(next);
      setLook({ at: { from: text.length, to: next.length }, of: next });
      setIndex(null);
    },
    // What Enter on a keyboard does instead of sending, while the list is there.
    enter: at === null ? undefined : enter,
    keys:
      at === null
        ? []
        : [
            'Escape',
            ...(count ? ['ArrowUp', 'ArrowDown'] : []),
            ...(opens?.repos?.length ? ['ArrowRight'] : []),
          ],
    key: (key: string) => {
      if (key === 'ArrowRight') return opens && setGroup(opens);
      const a = slashKey(key, selected ?? (key === 'ArrowUp' ? 0 : -1), count);
      if (a?.kind === 'move') setIndex(a.index);
      else if (a?.kind === 'close') setLook(null);
    },
  };
}
