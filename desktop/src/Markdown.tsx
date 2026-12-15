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
import remarkGfm from 'remark-gfm';
import { externalUrl } from './links';
import { attachmentId, type ImageLoader, projectImagePath } from './mdimage';

type Open = (url: string) => void;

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
        props.open(url);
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
  attachments?: ImageLoader;
  openAttachment?: (id: string, alt: string) => void;
} | null>(null);

function MdImage(props: { src?: string; alt?: string }) {
  const ctx = useContext(MdImages);
  const src = props.src ?? '';
  const aid = attachmentId(src);
  const loader = aid ? ctx?.attachments : ctx?.loader;
  const key = !ctx ? '' : aid || projectImagePath(src, ctx.workdir);
  const [url, setUrl] = useState(() => (key ? loader?.peek(key) : null));
  useEffect(() => {
    if (!key || !loader) {
      setUrl(null);
      return;
    }
    let live = true;
    setUrl(loader.peek(key));
    void loader.load(key).then((v) => {
      if (live) setUrl(v);
    });
    return () => {
      live = false;
    };
  }, [key, loader]);
  if (!url) return <span>{props.alt}</span>;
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

// Image addresses reach MdImage unchanged: it only ever puts data: URLs into the page.
const urlTransform: UrlTransform = (url, key, node) =>
  node.tagName === 'img' && key === 'src' ? url : defaultUrlTransform(url);

// Markdown renders an agent reply; raw HTML is dropped. Images load only from the task's project or
// its attachments, never from the network.
export function Markdown(props: { text: string; open?: Open }) {
  const open =
    props.open ?? ((url: string) => void window.rift.openExternal(url));
  const components = useMemo<Components>(
    () => ({
      a: ({ href, children }) => (
        <MdLink href={href} open={open}>
          {children}
        </MdLink>
      ),
      img: ({ src, alt }) => (
        <MdImage src={typeof src === 'string' ? src : undefined} alt={alt} />
      ),
    }),
    [open],
  );
  return (
    <ReactMarkdown
      remarkPlugins={[remarkGfm]}
      skipHtml
      components={components}
      urlTransform={urlTransform}
    >
      {props.text}
    </ReactMarkdown>
  );
}
