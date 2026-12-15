import type { DirListing, FileContent } from '../../../shared/types';

// What the file browser knows about one directory; folders are read the first time they open.
export type DirState =
  | { status: 'loading' }
  | { status: 'ok'; listing: DirListing }
  | { status: 'error'; error: string };

export type Preview =
  | { as: 'code'; text: string }
  | { as: 'markdown'; text: string }
  | { as: 'image'; src: string }
  | { as: 'binary' }
  | { as: 'too_large' };

export const childPath = (dir: string, name: string) =>
  dir === '' ? name : `${dir}/${name}`;

// folders lists the folder rel and every folder above it, outermost first; '' is the project itself.
export function folders(rel: string): string[] {
  const parts = rel.split('/').filter(Boolean);
  return parts.map((_, i) => parts.slice(0, i + 1).join('/'));
}

const parentDir = (rel: string) =>
  rel.slice(0, Math.max(rel.lastIndexOf('/'), 0));

// A request to show one path, from a link in the conversation.
export type Reveal = { rel: string; kind: 'file' | 'dir'; line?: number };

// revealFolders are the folders to open so rev is visible in the tree.
export const revealFolders = (rev: Reveal) =>
  folders(rev.kind === 'dir' ? rev.rel : parentDir(rev.rel));

// LINE_PX and PAD_PX match .fcode pre in panels.css.
export const LINE_PX = 18;
export const PAD_PX = 8;

const isMarkdown = (path: string) => /\.(md|markdown)$/i.test(path);

export function preview(f: FileContent): Preview {
  switch (f.kind) {
    case 'image':
      return { as: 'image', src: `data:${f.mime};base64,${f.data ?? ''}` };
    case 'too_large':
      return { as: 'too_large' };
    case 'text':
      return isMarkdown(f.path)
        ? { as: 'markdown', text: f.text ?? '' }
        : { as: 'code', text: f.text ?? '' };
    default:
      return { as: 'binary' };
  }
}

// gutter numbers each line; a final newline ends the last line rather than starting another.
export function gutter(text: string): string {
  const lines = text.split('\n').length - (text.endsWith('\n') ? 1 : 0);
  return Array.from({ length: Math.max(lines, 1) }, (_, i) => i + 1).join('\n');
}

export function sizeText(n: number): string {
  if (n < 1024) return `${n} 字节`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}
