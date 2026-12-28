import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useMemo,
  useState,
} from 'react';
import ReactMarkdown, {
  type Components,
  defaultUrlTransform,
  type UrlTransform,
} from 'react-markdown';
import remarkCjkFriendly from 'remark-cjk-friendly';
import remarkGfm from 'remark-gfm';
import { useCopied } from './Addresses';
import { DiffViews } from './diffview';
import { Icon } from './Icon';
import { externalUrl, remarkTrimAddresses } from './links';
import { type Element, quoteText } from './quotetext';
import { SideBySide, ViewSwitch } from './SideBySide';
import { diffAfter, diffLines } from '../../shared/diffblock';
import {
  attachmentId,
  type ImageLoader,
  projectImagePath,
} from '../../shared/mdimage';
import {
  type ExistsLoader,
  type Kind,
  type PathRef,
  pathRef,
  previewTitle,
  remarkPathLinks,
} from '../../shared/pathlinks';

// external is true when the user asked for the system browser (Cmd, Ctrl, Shift or middle click).
type Open = (url: string, external?: boolean) => void;

const openExternal: Open = (url) => void window.rift.openExternal(url);

// MdLink opens http and https links in the browser through the main process; anything else is plain text.
export function MdLink(props: {
  href?: string;
  children?: ReactNode;
  open: Open;
}) {
  const url = externalUrl(props.href);
  if (!url) return <span>{props.children}</span>;
  return (
    <a
      href={url}
      title={url}
      onClick={(e) => {
        e.preventDefault();
        props.open(url, Boolean(e.metaKey || e.ctrlKey || e.shiftKey));
      }}
      onAuxClick={(e) => {
        if (e.button !== 1) return;
        e.preventDefault();
        props.open(url, true);
      }}
    >
      {props.children}
    </a>
  );
}

// MdImages lets a task's conversation show images from its project (decision 0065) and the images
// its agent delivered as attachments (decision 0066).
export const MdImages = createContext<{
  workdir: string;
  loader: ImageLoader;
  // Rises when the agent may have changed files, so project images are read again.
  gen?: number;
  attachments?: ImageLoader;
  openAttachment?: (id: string, alt: string) => void;
} | null>(null);

// MdLinks makes project paths in a task's replies open in the files panel, and its URLs in the
// browser panel (decision 0067).
export const MdLinks = createContext<{
  workdir: string;
  exists: ExistsLoader;
  // Rises when the agent may have changed files, so missing paths are looked for again.
  gen?: number;
  openPath: (ref: PathRef & { kind: Kind }) => void;
  openUrl: Open;
} | null>(null);

// Within a quote, what it quotes in turn is copied with it.
const InQuote = createContext(false);

// Copyable puts a button on a block of an answer that copies all of it.
function Copyable(props: {
  what: string;
  text: string;
  className: string;
  // The same once a change it shows is made.
  after?: string;
  children: ReactNode;
}) {
  const [copied, copy] = useCopied();
  const done = copied === props.text && props.text !== '';
  const { after } = props;
  return (
    <div className={`md-copy ${props.className}`}>
      {props.children}
      {props.text.trim() !== '' && (
        <div className="md-acts">
          {after !== undefined && <ViewSwitch />}
          {after && (
            <button
              type="button"
              className={copied === after ? 'done' : ''}
              title="不带加减号，只要改完以后的"
              onClick={() => copy(after)}
            >
              {copied === after ? '已复制' : '复制改后的'}
            </button>
          )}
          <button
            type="button"
            className={done ? 'done' : ''}
            aria-label={done ? '已复制' : `复制${props.what}`}
            title={done ? '已复制' : `复制${props.what}`}
            onClick={() => copy(props.text)}
          >
            <Icon name={done ? 'check' : 'copy'} size={13} />
          </button>
        </div>
      )}
    </div>
  );
}

// Code is a block of code; one that shows a change has what went and what came in its colors.
function Code(props: { node?: Element; children?: ReactNode }) {
  const { node } = props;
  const { view } = useContext(DiffViews);
  const text = node ? quoteText({ ...node, children: [node] }) : '';
  const code = node?.children[0];
  const names = code?.type === 'element' ? code.properties.className : [];
  const lang = Array.isArray(names)
    ? names.map(String).find((n) => n.startsWith('language-'))
    : undefined;
  const diff = diffLines(text, lang?.slice('language-'.length));
  return (
    <Copyable
      what="代码"
      text={text}
      after={diff && diffAfter(diff)}
      className="of-code"
    >
      {diff && view === 'two' ? (
        <div className="md-two">
          <SideBySide lines={diff} />
        </div>
      ) : diff ? (
        <pre className="md-diff">
          <code>
            {diff.map((l, i) => (
              <span key={i} className={lineClass[l.mark]}>
                <i>{l.mark === '-' ? '−' : l.mark === '@' ? '' : l.mark}</i>
                {l.text}
                {'\n'}
              </span>
            ))}
          </code>
        </pre>
      ) : (
        <pre>{props.children}</pre>
      )}
    </Copyable>
  );
}

const lineClass = {
  '+': 'd-add',
  '-': 'd-del',
  ' ': '',
  '@': 'd-at',
} as const;

function Quote(props: { text: string; children?: ReactNode }) {
  const inside = useContext(InQuote);
  const quote = <blockquote>{props.children}</blockquote>;
  if (inside) return quote;
  return (
    <InQuote.Provider value={true}>
      <Copyable what="引用" text={props.text} className="of-quote">
        {quote}
      </Copyable>
    </InQuote.Provider>
  );
}

function PathLink(props: { href?: string; children?: ReactNode }) {
  const ctx = useContext(MdLinks);
  const ref = ctx && props.href ? pathRef(props.href, ctx.workdir) : null;
  const rel = ref?.rel ?? '';
  const exists = ctx?.exists;
  const gen = ctx?.gen;
  const [kind, setKind] = useState(() => (rel ? exists?.peek(rel) : null));
  useEffect(() => {
    if (!rel || !exists) {
      setKind(null);
      return;
    }
    let live = true;
    setKind(exists.peek(rel));
    void exists.check(rel, gen).then((k) => {
      if (live) setKind(k);
    });
    return () => {
      live = false;
    };
  }, [rel, exists, gen]);
  if (!ctx || !ref || !kind || (ref.dir && kind !== 'dir'))
    return <span>{props.children}</span>;
  const where = ref.line ? `${rel}:${ref.line}` : rel;
  return (
    <a
      href="#"
      className="path-link"
      title={
        kind === 'dir'
          ? `在文件浏览器里展开 ${where}`
          : `在文件浏览器里打开 ${where}`
      }
      onClick={(e) => {
        e.preventDefault();
        ctx.openPath({ ...ref, kind });
      }}
    >
      {props.children}
    </a>
  );
}

function MdImage(props: { src?: string; alt?: string; title?: string }) {
  const ctx = useContext(MdImages);
  const src = props.src ?? '';
  const aid = attachmentId(src);
  const loader = aid ? ctx?.attachments : ctx?.loader;
  const key = !ctx ? '' : aid || projectImagePath(src, ctx.workdir);
  // Delivered attachments never change; project files can.
  const gen = aid ? 0 : (ctx?.gen ?? 0);
  const [url, setUrl] = useState(() => (key ? loader?.peek(key) : null));
  useEffect(() => {
    if (!key || !loader) {
      setUrl(null);
      return;
    }
    let live = true;
    setUrl(loader.peek(key));
    void loader.load(key, gen).then((v) => {
      if (live) setUrl(v);
    });
    return () => {
      live = false;
    };
  }, [key, loader, gen]);
  const preview = props.title === previewTitle;
  if (!url) return preview ? null : <span>{props.alt}</span>;
  const open = aid ? ctx?.openAttachment : undefined;
  return (
    <img
      className={open ? 'md-img zoom' : 'md-img'}
      src={url}
      alt={props.alt ?? ''}
      onClick={open ? () => open(aid, props.alt ?? '') : undefined}
    />
  );
}

// Image and path addresses reach their renderers unchanged: those only ever put http(s) or data:
// URLs into the page. Anything with a real scheme keeps the default filter.
const urlTransform: UrlTransform = (url, key, node) => {
  if (node.tagName === 'img' && key === 'src') return url;
  if (
    key === 'href' &&
    (/^file:\/\//i.test(url) || !/^[a-z][a-z0-9+.-]*:(\/\/|[^\d])/i.test(url))
  )
    return url;
  return defaultUrlTransform(url);
};

// Markdown renders an agent reply; raw HTML is dropped. Images load only from the task's project or
// its attachments, never from the network.
export function Markdown(props: { text: string; open?: Open }) {
  const links = useContext(MdLinks);
  // Must keep its identity between renders: a new one remounts every link and image.
  const open = props.open ?? links?.openUrl ?? openExternal;
  const workdir = links?.workdir ?? '';
  const plugins = useMemo(
    () =>
      workdir
        ? [
            remarkGfm,
            remarkCjkFriendly,
            remarkTrimAddresses,
            remarkPathLinks(workdir),
          ]
        : [remarkGfm, remarkCjkFriendly, remarkTrimAddresses],
    [workdir],
  );
  const components = useMemo<Components>(
    () => ({
      a: ({ href, children }) =>
        externalUrl(href) ? (
          <MdLink href={href} open={open}>
            {children}
          </MdLink>
        ) : (
          <PathLink href={href}>{children}</PathLink>
        ),
      pre: ({ node, children }) => <Code node={node}>{children}</Code>,
      blockquote: ({ node, children }) => (
        <Quote text={node ? quoteText(node) : ''}>{children}</Quote>
      ),
      img: ({ src, alt, title }) => (
        <MdImage
          src={typeof src === 'string' ? src : undefined}
          alt={alt}
          title={title}
        />
      ),
    }),
    [open],
  );
  return (
    <ReactMarkdown
      remarkPlugins={plugins}
      skipHtml
      components={components}
      urlTransform={urlTransform}
    >
      {props.text}
    </ReactMarkdown>
  );
}
