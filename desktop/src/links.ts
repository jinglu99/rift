// externalUrl is the address a link in an agent reply may open in the browser; only http and https.
export function externalUrl(href: unknown): string | null {
  if (typeof href !== 'string') return null;
  try {
    const u = new URL(href);
    return u.protocol === 'http:' || u.protocol === 'https:' ? u.href : null;
  } catch {
    return null;
  }
}

// Just enough of mdast for the plugin; remark hands it the full tree.
type MdNode = {
  type: string;
  value?: string;
  url?: string;
  title?: string | null | undefined;
  children?: MdNode[];
};
type Link = { type: 'link'; url: string; children: MdNode[] };

// Chinese punctuation and full-width signs: they end a sentence or wrap an address in brackets, and
// no address has them, because an address would have them percent-encoded.
const notAddress = /[\u3000-\u303f\uff01-\uff65]/;
const address = /https?:\/\/[^\s<>\u3000-\u303f\uff01-\uff65]+/gi;
const count = (s: string, c: string) => s.split(c).length - 1;

// asLink drops what closes the sentence or the bracket around the address rather than being its last character.
function asLink(found: string): Link {
  for (;;) {
    const last = found[found.length - 1];
    const extra = last === ')' && count(found, ')') > count(found, '(');
    if (!last || (!/[.,;:!?]/.test(last) && !extra)) break;
    found = found.slice(0, -1);
  }
  return {
    type: 'link',
    url: found,
    children: [{ type: 'text', value: found }],
  };
}

// linkWhatFollows links the addresses in the text that came after a cut: GFM had taken them for part
// of the address before, so it never looked at them on their own.
function linkWhatFollows(text: string): MdNode[] {
  const out: MdNode[] = [];
  let at = 0;
  for (const m of text.matchAll(address)) {
    const link = asLink(m[0]);
    const from = m.index ?? 0;
    const to = from + link.url.length;
    if (from > at) out.push({ type: 'text', value: text.slice(at, from) });
    if (to > from) out.push(link);
    at = to;
  }
  if (at < text.length) out.push({ type: 'text', value: text.slice(at) });
  return out;
}

// earlyEnd returns the address of a link GFM made on its own that ran past the end of the address,
// else null. Such a link has no title and shows the address itself and nothing else; a link that was
// written out is left alone.
function earlyEnd(link: MdNode, only: MdNode | undefined): string | null {
  const url = link.url;
  if (
    link.type !== 'link' ||
    link.title != null ||
    typeof url !== 'string' ||
    link.children?.length !== 1 ||
    only?.type !== 'text' ||
    only.value !== url ||
    !notAddress.test(url)
  )
    return null;
  return url;
}

// remarkTrimAddresses ends a bare address where the address ends. GFM links addresses on its own and
// stops them at whitespace, but agents write Chinese sentences without a space after the address, so
// "见 https://a.dev/x。还有" would otherwise link to "https://a.dev/x。还有".
export function remarkTrimAddresses() {
  const visit = (node: MdNode) => {
    if (!node.children) return;
    const next: MdNode[] = [];
    for (const c of node.children) {
      const [only] = c.children ?? [];
      const long = earlyEnd(c, only);
      if (long === null) {
        visit(c);
        next.push(c);
        continue;
      }
      const at = long.search(notAddress);
      next.push(asLink(long.slice(0, at)));
      next.push(...linkWhatFollows(long.slice(at)));
    }
    node.children = next;
  };
  return (tree: MdNode) => visit(tree);
}
