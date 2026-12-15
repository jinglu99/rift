import { attachmentUrlPrefix, type FileContent } from '../../shared/types';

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
  // peek returns a finished result: a data URL, null for failure, undefined if not loaded yet.
  peek(rel: string): string | null | undefined;
  load(rel: string): Promise<string | null>;
};

// cachedLoader fetches each key once and remembers the result.
export function cachedLoader(
  fetch: (key: string) => Promise<string | null>,
): ImageLoader {
  const done = new Map<string, string | null>();
  const busy = new Map<string, Promise<string | null>>();
  return {
    peek: (key) => done.get(key),
    load(key) {
      if (done.has(key)) return Promise.resolve(done.get(key) ?? null);
      let p = busy.get(key);
      if (!p) {
        p = fetch(key)
          .catch(() => null)
          .then((v) => {
            done.set(key, v);
            busy.delete(key);
            return v;
          });
        busy.set(key, p);
      }
      return p;
    },
  };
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

// attachmentId returns the id of a rift-attachment:// address (decision 0066), or ''.
export function attachmentId(src: string): string {
  if (!src.startsWith(attachmentUrlPrefix)) return '';
  const id = src.slice(attachmentUrlPrefix.length);
  return /^[A-Za-z0-9_-]{1,64}$/.test(id) ? id : '';
}
