import { attachmentUrlPrefix, type Event, type FileContent } from './types';

// projectImagePath maps a Markdown image address to a path relative to the project root, or ''
// for anything outside the project or not a local path. riftd checks the boundary again.
export function projectImagePath(src: string, workdir: string): string {
  const root = workdir.replace(/\/+$/, '');
  if (!src || !root) return '';
  let p = src;
  if (p.startsWith('file://')) p = p.slice('file://'.length);
  else if (/^[a-z][a-z0-9+.-]*:/i.test(p) || p.startsWith('//')) return '';
  try {
    p = decodeURIComponent(p);
  } catch {
    return '';
  }
  if (p.startsWith('~')) return '';
  if (p.startsWith('/')) {
    if (!p.startsWith(root + '/')) return '';
    p = p.slice(root.length + 1);
  }
  const parts: string[] = [];
  for (const seg of p.split('/')) {
    if (seg === '' || seg === '.') continue;
    if (seg === '..') {
      if (parts.length === 0) return '';
      parts.pop();
    } else parts.push(seg);
  }
  return parts.join('/');
}

type Read = (
  rel: string,
) => Promise<{ ok: true; data: FileContent } | { ok: false }>;

export type ImageLoader = {
  // peek returns the newest finished result: a data URL, null for failure, undefined if not loaded yet.
  peek(rel: string): string | null | undefined;
  // load reads rel again when its result is older than gen, which grows as the agent changes files.
  load(rel: string, gen?: number): Promise<string | null>;
  // why says what went wrong where the result is null, or '' when that is not known.
  why?(rel: string): string;
};

// cachedLoader fetches each key once per generation and remembers the result, and what fetch threw instead of one.
export function cachedLoader(
  fetch: (key: string) => Promise<string | null>,
): ImageLoader {
  const done = new Map<string, { v: string | null; gen: number }>();
  const busy = new Map<string, { p: Promise<string | null>; gen: number }>();
  const wrong = new Map<string, string>();
  return {
    peek: (key) => done.get(key)?.v,
    why: (key) => wrong.get(key) ?? '',
    load(key, gen = 0) {
      const d = done.get(key);
      if (d && d.gen >= gen) return Promise.resolve(d.v);
      const b = busy.get(key);
      if (b && b.gen >= gen) return b.p;
      const p = fetch(key)
        .catch((e: unknown) => {
          wrong.set(key, e instanceof Error ? e.message : '');
          return null;
        })
        .then((v) => {
          if ((done.get(key)?.gen ?? -1) <= gen) done.set(key, { v, gen });
          if (busy.get(key)?.p === p) busy.delete(key);
          return v;
        });
      busy.set(key, { p, gen });
      return p;
    },
  };
}

// fileGeneration grows with every tool result: any step may have rewritten an image shown in the task.
export function fileGeneration(events: Event[]): number {
  return events.filter((e) => e.type === 'tool_result').length;
}

// imageLoader reads each project image once and remembers the result for this task.
export function imageLoader(read: Read): ImageLoader {
  return cachedLoader((rel) =>
    read(rel).then((r) =>
      r.ok && r.data.kind === 'image' && r.data.mime && r.data.data
        ? `data:${r.data.mime};base64,${r.data.data}`
        : null,
    ),
  );
}

// unseenImage stands where an image that was handed over cannot be shown.
export function unseenImage(alt: string, why: string): string {
  return `${alt || '图片'}（看不到这张图${why && `：${why}`}）`;
}

// attachmentId returns the id of a rift-attachment:// address (decision 0066), or ''.
export function attachmentId(src: string): string {
  if (!src.startsWith(attachmentUrlPrefix)) return '';
  const id = src.slice(attachmentUrlPrefix.length);
  return /^[A-Za-z0-9_-]{1,64}$/.test(id) ? id : '';
}
