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
  type Mark,
  markOf,
  type Mention,
  named,
  nextMention,
  overWith,
  parted,
  sought,
} from '../../shared/mention';
import { findOffers, type Offer } from '../../shared/projectref';
import { slashKey } from '../../shared/slash';
import {
  calledAs,
  findWork,
  nothingFound,
  standing,
} from '../../shared/workquote';
import { LookIcon } from './panels/BossPanel';

// useMention lets an "@" in a message to a boss find what it gave away (decision 0263) and a "#" the user's projects
// (decision 0294); picking one has the message be about it and leaves its name in the sentence.
export function useMention(p: {
  // Each is missing where a message is not for a boss, or nothing can be quoted now.
  work?: BossWork;
  offers?: Offer[];
  text: string;
  setText: (t: string) => void;
  input: RefObject<HTMLTextAreaElement | null>;
  // Says whether it is quoted now.
  onPick?: (r: BossRow) => boolean;
  // Has the message be about a project, or some of the repositories in a group. It says what that is called in the
  // sentence, or null when it cannot be.
  onRefer?: (o: Offer, some?: string[]) => string | null;
}) {
  const { work, offers, text, setText, input } = p;
  const [at, setAt] = useState<Mention | null>(null);
  const [index, setIndex] = useState(0);
  // The group some of whose repositories are being picked.
  const [group, setGroup] = useState<Offer | null>(null);
  // The text without what an input method is still composing.
  const settled = useRef(text);
  const composing = useRef(false);
  const [caret, setCaret] = useState<number | null>(null);
  const marks: Mark[] = [
    ...(work ? ['@' as const] : []),
    ...(offers ? ['#' as const] : []),
  ];

  // Whoever else changes the text, such as a sent message or another conversation, looks for nothing.
  useEffect(() => {
    if (composing.current || settled.current === text) return;
    settled.current = text;
    setAt(null);
    setGroup(null);
  }, [text]);
  useLayoutEffect(() => {
    if (caret === null) return;
    input.current?.focus();
    input.current?.setSelectionRange(caret, caret);
    setCaret(null);
  }, [caret, input]);

  const found = (mark: Mark, q: string) => ({
    tasks: mark === '@' && work ? findWork(work, q) : [],
    projects: mark === '#' && offers ? findOffers(offers, q) : [],
  });
  const countOf = (f: ReturnType<typeof found>) =>
    f.tasks.length + f.projects.length;

  const look = (now: string) => {
    const was = settled.current;
    settled.current = now;
    if (marks.length === 0) return;
    const next = nextMention(at, was, now, marks);
    const q = next && sought(now, next);
    const over =
      next && q && overWith(q) && countOf(found(markOf(now, next), q)) === 0;
    setAt(over ? null : next);
    setIndex(0);
  };
  const mark = at && markOf(settled.current, at);
  const open = mark !== null && marks.includes(mark);
  const q = at && open ? sought(settled.current, at) : '';
  const rows = open ? found(mark, q) : { tasks: [], projects: [] };
  const count = countOf(rows);
  const selected = Math.min(index, count - 1);

  const put = (name: string | null) => {
    setAt(null);
    setGroup(null);
    if (!at || name === null) return input.current?.focus();
    // What is still being composed goes with it.
    const to = at.to + text.length - settled.current.length;
    const next = named(text, { ...at, to }, name);
    settled.current = next.text;
    setText(next.text);
    setCaret(next.at);
  };
  const pick = (r: BossRow) => put(p.onPick?.(r) ? calledAs(r) : null);
  const refer = (o: Offer, some?: string[]) =>
    put(p.onRefer?.(o, some) ?? null);

  return {
    mark: open ? mark : null,
    q,
    rows,
    selected,
    pick,
    refer,
    group: open ? group : null,
    into: setGroup,
    // From the repositories of a group back to the list.
    back: () => {
      setGroup(null);
      if (at) setCaret(at.to);
    },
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
      onFocus: () => setGroup(null),
    },
    onKeyDown: (e: React.KeyboardEvent<HTMLTextAreaElement>): boolean => {
      if (!at || !open || e.nativeEvent.isComposing) return false;
      if (e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return false;
      const project = rows.projects[selected];
      const { selectionStart, selectionEnd } = e.currentTarget;
      // Elsewhere in what was typed the key moves the cursor, as always.
      if (
        e.key === 'ArrowRight' &&
        project?.repos?.length &&
        selectionStart === at.to &&
        selectionEnd === at.to
      ) {
        e.preventDefault();
        e.stopPropagation();
        setGroup(project);
        return true;
      }
      // With nothing to pick, Enter does not send half a sentence.
      const a =
        count > 0
          ? slashKey(e.key, selected, count)
          : ['Enter', 'Tab', 'Escape'].includes(e.key)
            ? { kind: 'close' as const }
            : null;
      if (!a) return false;
      e.preventDefault();
      e.stopPropagation();
      if (a.kind === 'move') setIndex(a.index);
      else if (a.kind === 'close') setAt(null);
      else if (project) refer(project);
      else pick(rows.tasks[selected]);
      return true;
    },
  };
}

export function MentionMenu(props: {
  mention: ReturnType<typeof useMention>;
  facts: About;
  away: string[];
}) {
  const { mark, q, selected, pick } = props.mention;
  const rows = props.mention.rows.tasks;
  const { facts } = props;
  const box = useRef<HTMLDivElement>(null);
  const first = rows[0]?.task.key;
  // Only when the selection moves, as in SlashMenu.
  useEffect(() => {
    box.current
      ?.querySelector('[aria-selected="true"]')
      ?.scrollIntoView({ block: 'nearest' });
  }, [selected, first]);
  if (mark !== '@') return null;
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
