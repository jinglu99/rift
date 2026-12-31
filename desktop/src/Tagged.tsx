import './refer.css';
import {
  type ReactNode,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { around, pieces, projectAbout } from '../../shared/projectref';
import type { Quote } from '../../shared/quote';

// Tagged shows the names of projects in a textarea as tags (decision 0294). A textarea has plain text only, so a layer
// of the same text lies over it, of which only the tags show; the brackets around a name are the room at its sides. All
// else is still drawn by the textarea itself, so that nothing lags behind an input method.
export function Tagged(props: {
  text: string;
  labels: string[];
  input: RefObject<HTMLTextAreaElement | null>;
  children: ReactNode;
}) {
  const { text, labels, input } = props;
  const layer = useRef<HTMLDivElement>(null);
  const parts = labels.length ? pieces(text, labels) : [];
  const tagged = parts.some((p) => p.label !== undefined);
  const now = useRef({ text, labels });
  now.current = { text, labels };

  useLayoutEffect(() => {
    const from = input.current;
    const to = layer.current;
    if (!tagged || !from || !to) return;
    const look = getComputedStyle(from);
    const follow = () => {
      to.style.font = look.font;
      to.style.padding = look.padding;
      to.style.top = `${from.offsetTop + from.clientTop}px`;
      to.style.left = `${from.offsetLeft + from.clientLeft}px`;
      // Without its scroll bar, where that takes room.
      to.style.width = `${from.clientWidth}px`;
      to.style.height = `${from.clientHeight}px`;
      to.scrollTop = from.scrollTop;
    };
    follow();
    const size = new ResizeObserver(follow);
    size.observe(from);
    from.addEventListener('scroll', follow, { passive: true });
    return () => {
      size.disconnect();
      from.removeEventListener('scroll', follow);
    };
  }, [tagged, text, input]);

  // A name is one thing: the cursor goes past it, and a key that takes out a character of it takes out all.
  useEffect(() => {
    const el = input.current;
    if (!tagged || !el) return;
    const named = () =>
      pieces(el.value, now.current.labels).filter((p) => p.label !== undefined);
    let composing = false;
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey)
        return;
      const at = el.selectionStart;
      if (at !== el.selectionEnd) return;
      const before = named().find((p) => p.at + p.text.length === at);
      const after = named().find((p) => p.at === at);
      if (e.key === 'Backspace' && before) el.setSelectionRange(before.at, at);
      else if (e.key === 'Delete' && after)
        el.setSelectionRange(at, at + after.text.length);
      else if (e.key === 'ArrowLeft' && before) {
        e.preventDefault();
        el.setSelectionRange(before.at, before.at);
      } else if (e.key === 'ArrowRight' && after) {
        e.preventDefault();
        const end = at + after.text.length;
        el.setSelectionRange(end, end);
      }
    };
    const onMove = () => {
      const at = el.selectionStart;
      if (composing || document.activeElement !== el || at !== el.selectionEnd)
        return;
      const p = around(el.value, now.current.labels, at);
      if (!p) return;
      const end = p.at + p.text.length;
      const to = at - p.at < end - at ? p.at : end;
      el.setSelectionRange(to, to);
    };
    const begins = () => (composing = true);
    const ends = () => (composing = false);
    el.addEventListener('keydown', onKey);
    el.addEventListener('compositionstart', begins);
    el.addEventListener('compositionend', ends);
    document.addEventListener('selectionchange', onMove);
    return () => {
      el.removeEventListener('keydown', onKey);
      el.removeEventListener('compositionstart', begins);
      el.removeEventListener('compositionend', ends);
      document.removeEventListener('selectionchange', onMove);
    };
  }, [tagged, input]);

  return (
    <div className="tagged">
      {props.children}
      {tagged && (
        <div className="tag-layer" aria-hidden ref={layer}>
          {parts.map((p) =>
            p.label === undefined ? (
              p.text
            ) : (
              <span key={p.at} className="tag-in">
                <i>「</i>
                <b>{p.label}</b>
                <i>」</i>
              </span>
            ),
          )}
          {/* A line break at the very end makes a line only with something after it. */}
          {'​'}
        </div>
      )}
    </div>
  );
}

// Words is a message as it was sent, with the projects it names as tags without their brackets.
export function Words({ text, labels }: { text: string; labels: string[] }) {
  if (!labels.length) return text;
  return pieces(text, labels).map((p) =>
    p.label === undefined ? (
      p.text
    ) : (
      <span key={p.at} className="hsh">
        {p.label}
      </span>
    ),
  );
}

// SaidWords is one in the conversation: a click on a project says which it is and where.
export function SaidWords(props: {
  text: string;
  labels: string[];
  quotes?: Quote[];
}) {
  const { text, labels, quotes } = props;
  const [open, setOpen] = useState<{ label: string; at: DOMRect } | null>(null);
  if (!labels.length) return text;
  return (
    <>
      {pieces(text, labels).map((p) =>
        p.label === undefined ? (
          p.text
        ) : (
          <button
            key={p.at}
            type="button"
            className="hsh"
            aria-haspopup="dialog"
            title="看是哪个项目、在哪台设备"
            onClick={(e) =>
              setOpen({
                label: p.label!,
                at: e.currentTarget.getBoundingClientRect(),
              })
            }
          >
            {p.label}
          </button>
        ),
      )}
      {open && (
        <ProjectCard
          label={open.label}
          at={open.at}
          lines={projectAbout(quotes, open.label)}
          onClose={() => setOpen(null)}
        />
      )}
    </>
  );
}

function ProjectCard(props: {
  label: string;
  lines: string[];
  at: DOMRect;
  onClose: () => void;
}) {
  const { at } = props;
  const box = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const top = at.bottom + 6;
    const over = top + el.offsetHeight > window.innerHeight - 8;
    el.style.top = `${Math.max(8, over ? at.top - el.offsetHeight - 6 : top)}px`;
    el.style.left = `${Math.max(8, Math.min(at.left, window.innerWidth - el.offsetWidth - 8))}px`;
    el.focus();
  }, [at]);
  useEffect(() => {
    const opener = document.activeElement;
    const down = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) close.current();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
      if (opener instanceof HTMLElement) opener.focus();
    };
    const gone = (e: Event) => {
      if (!box.current?.contains(e.target as Node)) close.current();
    };
    window.addEventListener('mousedown', down, true);
    window.addEventListener('keydown', key, true);
    window.addEventListener('wheel', gone, { capture: true, passive: true });
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', down, true);
      window.removeEventListener('keydown', key, true);
      window.removeEventListener('wheel', gone, true);
      window.removeEventListener('resize', gone);
    };
  }, []);
  return createPortal(
    <div
      ref={box}
      className="ref-card"
      role="dialog"
      aria-label={`项目 ${props.label}`}
      tabIndex={-1}
    >
      <b>{props.label}</b>
      {props.lines.map((l, i) => (
        <span key={i} className={l.startsWith('路径 ') ? 'mono' : undefined}>
          {l.replace(/^路径 /, '')}
        </span>
      ))}
    </div>,
    document.body,
  );
}
