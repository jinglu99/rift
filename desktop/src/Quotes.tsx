import './quote.css';
import {
  type RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { bytesOf } from '../../shared/attachments';
import { clockTime } from '../../shared/format';
import {
  askedQuote,
  moveImages,
  type Quote,
  quoteFrom,
  quoteLook,
  quoteText,
  quoteWhen,
} from '../../shared/quote';
import type { AskedWords, AttachmentRef } from '../../shared/types';
import { fileOf } from '../../shared/wholechat';
import { fetchAttachment } from './AttachmentViews';
import { Icon, type IconName } from './Icon';
import { Markdown } from './Markdown';

// Home is the conversation a quote is written in, which has its pictures.
export type Home = { device: string; id: string };

const pictureOf = (id: string): AttachmentRef => ({
  id,
  name: '图片',
  mime: '',
  size: 0,
  kind: 'image',
});

function Thumb({ home, id }: { home: Home; id: string }) {
  const { device, id: task } = home;
  const [src, setSrc] = useState('');
  useEffect(() => {
    let live = true;
    void fetchAttachment(device, task, pictureOf(id)).then((r) => {
      if (live && r.data?.kind === 'image') setSrc(r.data.src);
    });
    return () => {
      live = false;
    };
  }, [device, task, id]);
  return src ? <img className="q-pic" src={src} alt="" /> : null;
}

const inWords = (q: Quote) => q.kind === 'project';

const iconOf = (q: Quote): IconName =>
  q.kind === 'approval'
    ? 'shield-ask'
    : q.chat && q.kind !== 'work'
      ? 'messages'
      : q.kind === 'task'
        ? 'message'
        : 'quote';

function Lines({ q, home, also }: { q: Quote; home: Home; also?: string }) {
  const look = quoteLook(q);
  const at = quoteWhen(q, new Date());
  return (
    <>
      <span className="q-ic">
        <Icon name={iconOf(q)} />
      </span>
      {q.images?.[0] && <Thumb home={home} id={q.images[0]} />}
      <span className="q-w">
        <small>
          <b>{quoteFrom(q)}</b>
          {[at, look.more, also].filter(Boolean).map((s) => ` · ${s}`)}
        </small>
        <span className={`q-t${look.shape === 'code' ? ' mono' : ''}`}>
          {look.line}
        </span>
      </span>
    </>
  );
}

// QuoteStrip shows what a message being written quotes.
export function QuoteStrip(props: {
  quotes: Quote[];
  home: Home;
  disabled?: boolean;
  onRemove: (i: number) => void;
}) {
  const [open, setOpen] = useState<Quote | null>(null);
  const close = useCallback(() => setOpen(null), []);
  // The sentence itself names the projects.
  if (props.quotes.every(inWords)) return null;
  return (
    <div className="qs" role="list" aria-label="引用">
      {props.quotes.map((q, i) =>
        inWords(q) ? null : (
          <div key={i} role="listitem" className="q">
            <button
              type="button"
              className="q-open"
              title="看全文"
              onClick={() => setOpen(q)}
            >
              <Lines q={q} home={props.home} />
            </button>
            <button
              type="button"
              className="q-x"
              aria-label="取消引用"
              title="取消引用"
              disabled={props.disabled}
              onClick={() => props.onRemove(i)}
            >
              <Icon name="close" size={13} />
            </button>
          </div>
        ),
      )}
      {open && <QuotedText q={open} onClose={close} />}
    </div>
  );
}

// QuoteCards are those of a message that was sent; a click leads to where it was said.
export function QuoteCards(props: {
  quotes?: Quote[];
  home: Home;
  onOpen?: (q: Quote) => void;
}) {
  const quotes = props.quotes?.filter((q) => !inWords(q));
  if (!quotes?.length) return null;
  return (
    <div className="qs" role="list" aria-label="引用">
      {quotes.map((q, i) => (
        <div key={i} role="listitem" className="q">
          <button
            type="button"
            className="q-open"
            title={
              q.kind === 'approval'
                ? '看引用的内容'
                : q.kind === 'work'
                  ? '打开这个任务'
                  : '看原来的消息'
            }
            disabled={!props.onOpen}
            onClick={() => props.onOpen?.(q)}
          >
            <Lines q={q} home={props.home} />
          </button>
        </div>
      ))}
    </div>
  );
}

// AskedCards is what the user asked for, above what came of it (decision 0257). When they said more, it lists all of that
// first, each leading to where it was said.
export function AskedCards(props: {
  words: AskedWords[];
  home: Home;
  onOpen?: (q: Quote) => void;
}) {
  const { words, home, onOpen } = props;
  const [open, setOpen] = useState(false);
  const several = words.length > 1;
  return (
    <div className="asked">
      {several && !open ? (
        <div className="qs">
          <div className="q">
            <button
              type="button"
              className="q-open"
              aria-expanded={false}
              title="看你说过的每一句"
              onClick={() => setOpen(true)}
            >
              <Lines
                q={askedQuote(words[0])}
                home={home}
                also={`后来又补充 ${words.length - 1} 句`}
              />
            </button>
          </div>
        </div>
      ) : (
        <QuoteCards
          quotes={words.map(askedQuote)}
          home={home}
          onOpen={onOpen}
        />
      )}
      {several && open && (
        <button
          type="button"
          className="asked-less"
          aria-expanded
          onClick={() => setOpen(false)}
        >
          收起
        </button>
      )}
    </div>
  );
}

// QuotedText is the whole of a quote, as it was when it was quoted; why says what keeps the original from being shown.
// onFile opens the full text that went along with an outline.
export function QuotedText(props: {
  q: Quote;
  why?: string;
  onFile?: () => void;
  onClose: () => void;
}) {
  const { q, onClose } = props;
  const text = quoteText(q);
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);
  return createPortal(
    <div
      className="lb-mask"
      role="dialog"
      aria-modal="true"
      aria-label="引用的内容"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="lb-card q-whole">
        <div className="lb-head">
          <span className="lb-title">{quoteFrom(q)}</span>
          <span className="grow">
            {q.at && (
              <span className="lb-size tnum">
                {clockTime(q.at, new Date())}
              </span>
            )}
          </span>
          {q.file && props.onFile && (
            <button
              type="button"
              className="btn secondary sm"
              onClick={props.onFile}
            >
              看完整原文
            </button>
          )}
          <button
            type="button"
            className="btn secondary sm"
            onClick={() =>
              void window.rift.copy(text).then(() => setCopied(true))
            }
          >
            {copied ? '已复制' : '复制'}
          </button>
          <button
            type="button"
            className="ibtn"
            aria-label="关闭"
            onClick={onClose}
          >
            <Icon name="close" size={14} />
          </button>
        </div>
        {props.why && (
          <p className="q-why" role="status">
            {props.why}
          </p>
        )}
        <div className="lb-body md">
          <Markdown text={text} />
        </div>
      </div>
    </div>,
    document.body,
  );
}

// bringImages takes the pictures of a quote along into the conversation it is quoted in, and says what became of it.
export async function bringImages(
  q: Quote,
  from: Home,
  to: Home,
): Promise<{ quote: Quote; missed: number }> {
  if (!q.images?.length) return { quote: q, missed: 0 };
  const moved: Record<string, string> = {};
  await Promise.all(
    q.images.map(async (id) => {
      const got = await fetchAttachment(from.device, from.id, pictureOf(id));
      if (got.data?.kind !== 'image') return;
      const mime = got.data.mime;
      const r = await window.rift.uploadAttachment(to.device, to.id, {
        name: `引用的图片.${mime.split('/')[1]?.replace(/\+.*/, '') || 'png'}`,
        mime,
        data: bytesOf(got.data.src),
      });
      if (r.ok) moved[id] = r.data.id;
    }),
  );
  const images = q.images.flatMap((id) => moved[id] ?? []);
  const { images: had, ...rest } = q;
  return {
    quote: {
      ...rest,
      text: moveImages(q.text, moved),
      ...(images.length ? { images } : {}),
    },
    missed: had!.length - images.length,
  };
}

// sealed is a quote as it is sent: of all of a long conversation, the full text goes ahead as a file.
export async function sealed(
  q: Quote,
  to: Home,
): Promise<{ quote: Quote } | { error: string }> {
  const { raw, ...rest } = q;
  if (!raw) return { quote: rest };
  const r = await window.rift.uploadAttachment(to.device, to.id, {
    name: fileOf(q.chat ?? ''),
    mime: 'text/markdown',
    data: new TextEncoder().encode(raw),
  });
  return r.ok
    ? { quote: { ...rest, file: r.data.id } }
    : { error: `「${q.chat}」的原文没能带上：${r.error}` };
}

const elementOf = (n: Node | null) =>
  n instanceof Element ? n : (n?.parentElement ?? null);

// selectedIn is what is selected within one message of root, with the block it is in; null when nothing is, or when it
// runs over several.
export function selectedIn(
  root: HTMLElement,
  within: string,
): { key: string; text: string; rect: DOMRect } | null {
  const sel = window.getSelection();
  if (!sel || sel.isCollapsed || sel.rangeCount === 0) return null;
  const range = sel.getRangeAt(0);
  const from = elementOf(range.startContainer)?.closest<HTMLElement>(within);
  if (!from || !root.contains(from)) return null;
  // A paragraph selected by three clicks ends at the very start of what comes after it.
  const to = elementOf(range.endContainer)?.closest(within);
  if (to !== from && !(range.endOffset === 0 && from.contains(sel.anchorNode)))
    return null;
  let text = sel.toString().replaceAll('\r\n', '\n').trim();
  if (!text) return null;
  const code = elementOf(range.commonAncestorContainer)?.closest('pre');
  if (code && from.contains(code) && text.includes('\n'))
    text = `\`\`\`\n${text}\n\`\`\``;
  return {
    key: from.dataset.key ?? '',
    text,
    rect: range.getBoundingClientRect(),
  };
}

// SelectionBar comes up over a selected piece of a message, to quote or copy it.
export function SelectionBar(props: {
  root: RefObject<HTMLElement | null>;
  // Matches the messages that can be quoted; each has its key in data-key.
  within: string;
  onQuote: (key: string, text: string) => void;
}) {
  const { root, within } = props;
  const [at, setAt] = useState<ReturnType<typeof selectedIn>>(null);
  const bar = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = root.current;
    if (!el) return;
    let down = false;
    const look = () => setAt(down ? null : selectedIn(el, within));
    const onDown = (e: PointerEvent) => {
      if (bar.current?.contains(e.target as Node)) return;
      down = true;
      setAt(null);
    };
    const onUp = () => {
      if (!down) return;
      down = false;
      // The selection a click takes away is only gone after this.
      setTimeout(look);
    };
    const hide = () => setAt(null);
    document.addEventListener('pointerdown', onDown);
    document.addEventListener('pointerup', onUp);
    document.addEventListener('selectionchange', look);
    el.addEventListener('scroll', hide, { passive: true });
    window.addEventListener('resize', hide);
    return () => {
      document.removeEventListener('pointerdown', onDown);
      document.removeEventListener('pointerup', onUp);
      document.removeEventListener('selectionchange', look);
      el.removeEventListener('scroll', hide);
      window.removeEventListener('resize', hide);
    };
  }, [root, within]);
  useLayoutEffect(() => {
    const b = bar.current;
    if (!at || !b) return;
    const top = at.rect.top - b.offsetHeight - 6;
    b.style.top = `${top > 8 ? top : at.rect.bottom + 6}px`;
    b.style.left = `${Math.max(8, Math.min(at.rect.left, window.innerWidth - b.offsetWidth - 8))}px`;
  }, [at]);
  if (!at) return null;
  const done = () => {
    window.getSelection()?.removeAllRanges();
    setAt(null);
  };
  return createPortal(
    <div
      ref={bar}
      className="selbar"
      role="toolbar"
      aria-label="选中的文字"
      onMouseDown={(e) => e.preventDefault()}
    >
      <button
        type="button"
        onClick={() => {
          props.onQuote(at.key, at.text);
          done();
        }}
      >
        <Icon name="quote" size={13} />
        引用这段
      </button>
      <button
        type="button"
        onClick={() => void window.rift.copy(at.text).then(done)}
      >
        <Icon name="copy" size={13} />
        复制
      </button>
    </div>,
    document.body,
  );
}
