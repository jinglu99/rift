import { type ReactNode, useMemo } from 'react';
import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { externalUrl } from './links';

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

// Markdown renders an agent reply; raw HTML is dropped and images show as their alt text so
// nothing is fetched from the network.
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
      img: ({ alt }) => <span>{alt}</span>,
    }),
    [open],
  );
  return (
    <ReactMarkdown remarkPlugins={[remarkGfm]} skipHtml components={components}>
      {props.text}
    </ReactMarkdown>
  );
}
