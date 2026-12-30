import {
  type ChangeEvent,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { type About, panelRow } from '../../shared/bosspanel';
import type { BossRow, BossWork } from '../../shared/bosswork';
import {
  type Mention,
  named,
  nextMention,
  overWith,
  parted,
  sought,
} from '../../shared/mention';
import { slashKey } from '../../shared/slash';
import {
  calledAs,
  findWork,
  nothingFound,
  standing,
} from '../../shared/workquote';
import { LookIcon } from './panels/BossPanel';

// useMention lets an "@" in a message to a boss find what it gave away (decision 0262); picking one quotes it and leaves
// its name in the sentence.
export function useMention(p: {
  // Missing where a message is not for a boss, or nothing can be quoted now.
  work?: BossWork;
  text: string;
  setText: (t: string) => void;
  input: RefObject<HTMLTextAreaElement | null>;
  // Says whether it is quoted now.
  onPick: (r: BossRow) => boolean;
}) {
  const { work, text, setText, input } = p;
  const [at, setAt] = useState<Mention | null>(null);
  const [index, setIndex] = useState(0);
  // The text without what an input method is still composing.
  const settled = useRef(text);
  const composing = useRef(false);
  const [caret, setCaret] = useState<number | null>(null);

  // Whoever else changes the text, such as a sent message or another conversation, looks for nothing.
  useEffect(() => {
    if (composing.current || settled.current === text) return;
    settled.current = text;
    setAt(null);
  }, [text]);
  useLayoutEffect(() => {
    if (caret === null) return;
    input.current?.setSelectionRange(caret, caret);
    setCaret(null);
  }, [caret, input]);

  const look = (now: string) => {
    const was = settled.current;
    settled.current = now;
    if (!work) return;
    const next = nextMention(at, was, now);
    const q = next && sought(now, next);
    setAt(q && overWith(q) && findWork(work, q).length === 0 ? null : next);
    setIndex(0);
  };
  const q = at && work ? sought(settled.current, at) : '';
  const rows = at && work ? findWork(work, q) : [];
  const selected = Math.min(index, rows.length - 1);

  const pick = (r: BossRow) => {
    setAt(null);
    if (!at || !p.onPick(r)) return;
    // What is still being composed goes with it.
    const to = at.to + text.length - settled.current.length;
    const next = named(text, { ...at, to }, calledAs(r));
    settled.current = next.text;
    setText(next.text);
    setCaret(next.at);
  };

  return {
    open: at !== null && !!work,
    q,
    rows,
    selected,
    pick,
    input: {
      onChange: (e: ChangeEvent<HTMLTextAreaElement>) => {
        setText(e.target.value);
        if (!composing.current) look(e.target.value);
      },
      onCompositionStart: () => {
        composing.current = true;
      },
      onCompositionEnd: (e: { currentTarget: HTMLTextAreaElement }) => {
        composing.current = false;
        look(e.currentTarget.value);
      },
      // With the cursor elsewhere, what is typed is something else.
      onSelect: (e: { currentTarget: HTMLTextAreaElement }) => {
        const { selectionStart: here } = e.currentTarget;
        if (at && !composing.current && (here <= at.from || here > at.to))
          setAt(null);
      },
    },
    onKeyDown: (e: React.KeyboardEvent): boolean => {
      if (!at || !work || e.nativeEvent.isComposing) return false;
      if (e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return false;
      // With nothing to pick, Enter does not send half a sentence.
      const a =
        rows.length > 0
          ? slashKey(e.key, selected, rows.length)
          : ['Enter', 'Tab', 'Escape'].includes(e.key)
            ? { kind: 'close' as const }
            : null;
      if (!a) return false;
      e.preventDefault();
      e.stopPropagation();
      if (a.kind === 'move') setIndex(a.index);
      else if (a.kind === 'pick') pick(rows[selected]);
      else setAt(null);
      return true;
    },
  };
}

export function MentionMenu(props: {
  mention: ReturnType<typeof useMention>;
  facts: About;
  away: string[];
}) {
  const { open, q, rows, selected, pick } = props.mention;
  const { facts } = props;
  const box = useRef<HTMLDivElement>(null);
  const first = rows[0]?.task.key;
  // Only when the selection moves, as in SlashMenu.
  useEffect(() => {
    box.current
      ?.querySelector('[aria-selected="true"]')
      ?.scrollIntoView({ block: 'nearest' });
  }, [selected, first]);
  if (!open) return null;
  const none =
    rows.length === 0
      ? q.trim()
        ? nothingFound(q, facts.boss.name, props.away)
        : { text: `${facts.boss.name}还没有派出去的任务`, note: '' }
      : null;
  return (
    <div className="slash mention">
      <div role="listbox" aria-label="引用任务" ref={box}>
        {rows.map((r, i) => {
          const row = panelRow(r, facts);
          const [before, found, after] = parted(r.name, q);
          return (
            <div
              key={r.task.key}
              role="option"
              aria-selected={i === selected}
              className={`slash-row${i === selected ? ' on' : ''}`}
              // Keeps focus in the textarea.
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => pick(r)}
            >
              <LookIcon look={row.look} />
              <span className="slash-name" title={r.name}>
                {before}
                {found && <mark>{found}</mark>}
                {after}
              </span>
              <span className="slash-desc">{standing(row)}</span>
            </div>
          );
        })}
      </div>
      {none ? (
        <p className="mention-none" role="status">
          {none.text}
          {none.note && <small>{none.note}</small>}
        </p>
      ) : (
        !q.trim() && (
          <p className="mention-more">接着打字按名字找，更早结束的也能找到</p>
        )
      )}
    </div>
  );
}
