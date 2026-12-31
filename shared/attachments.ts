import type { AttachmentKind, AttachmentRef } from './types';

export const MAX_IMAGE_BYTES = 5 * 1024 * 1024;
export const MAX_FILE_BYTES = 20 * 1024 * 1024;
export const MAX_ATTACHMENTS = 5;
export const MAX_TEXT_PREVIEW_BYTES = 1024 * 1024;

export type UploadedAttachment = {
  ref: AttachmentRef;
  preview?: string;
  // What the file goes by for uploadAgain.
  held?: string;
};

export type AttachmentData =
  | { kind: 'image'; mime: string; src: string }
  | { kind: 'text'; text: string; markdown: boolean }
  | { kind: 'binary'; size: number }
  | { kind: 'too_large'; size: number };

export type DraftAttachment = {
  localId: string;
  name: string;
  size: number;
  mime: string;
  kind: AttachmentKind;
  preview?: string;
  status: 'uploading' | 'ready' | 'error';
  ref?: AttachmentRef;
  error?: string;
};

const IMAGE_EXTS = new Set([
  '.png',
  '.jpg',
  '.jpeg',
  '.gif',
  '.webp',
  '.svg',
  '.bmp',
  '.ico',
  '.heic',
  '.heif',
  '.tif',
  '.tiff',
  '.avif',
]);

function extOf(name: string): string {
  const i = name.lastIndexOf('.');
  return i >= 0 ? name.slice(i).toLowerCase() : '';
}

export function isImageFile(name: string, mime?: string): boolean {
  const m = (mime ?? '').split(';')[0].trim().toLowerCase();
  if (m.startsWith('image/')) return true;
  return IMAGE_EXTS.has(extOf(name));
}

export function validateFileInput(
  name: string,
  size: number,
  mime?: string,
): string | null {
  if (size <= 0) return `${name || '文件'}是空的，不能上传`;
  if (isImageFile(name, mime)) {
    if (size > MAX_IMAGE_BYTES) return `${name || '图片'}超过 5 MB 上限`;
    return null;
  }
  if (size > MAX_FILE_BYTES) return `${name || '文件'}超过 20 MB 上限`;
  return null;
}

// A device drops what was sent ahead of a task after half an hour; from here on it is sent again.
export const STALE_UPLOAD = 25 * 60_000;

export function remainingSlots(drafts: DraftAttachment[]): number {
  const used = drafts.filter((d) => d.status !== 'error').length;
  return Math.max(0, MAX_ATTACHMENTS - used);
}

export function readyAttachmentIds(drafts: DraftAttachment[]): string[] {
  return drafts
    .filter((d): d is DraftAttachment & { ref: AttachmentRef } =>
      Boolean(d.status === 'ready' && d.ref),
    )
    .map((d) => d.ref.id);
}

// dropSent removes the attachments a message took, keeping any added while it was being sent.
export function dropSent(
  drafts: DraftAttachment[],
  sentIds: string[],
): DraftAttachment[] {
  return drafts.filter((d) => !(d.ref && sentIds.includes(d.ref.id)));
}

export function hasUploading(drafts: DraftAttachment[]): boolean {
  return drafts.some((d) => d.status === 'uploading');
}

export function canSendMessage(
  text: string,
  drafts: DraftAttachment[],
): boolean {
  if (hasUploading(drafts)) return false;
  return text.trim() !== '' || readyAttachmentIds(drafts).length > 0;
}

const isMarkdown = (name: string) => /\.(md|markdown)$/i.test(name);

export function toBase64(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(bin);
}

// bytesOf is what a data: address holds. The page may not fetch one.
export function bytesOf(src: string): Uint8Array<ArrayBuffer> {
  const bin = atob(src.slice(src.indexOf(',') + 1));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function decodeAttachmentPreview(
  name: string,
  mime: string,
  bytes: Uint8Array,
): AttachmentData {
  const cleanMime = mime.split(';')[0].trim().toLowerCase();
  if (isImageFile(name, cleanMime)) {
    const type = cleanMime.startsWith('image/')
      ? cleanMime
      : 'application/octet-stream';
    const base64 = toBase64(bytes);
    return { kind: 'image', mime: type, src: `data:${type};base64,${base64}` };
  }
  if (bytes.byteLength > MAX_TEXT_PREVIEW_BYTES) {
    return { kind: 'too_large', size: bytes.byteLength };
  }
  const sniff = bytes.subarray(0, Math.min(bytes.byteLength, 8192));
  for (let i = 0; i < sniff.length; i++) {
    if (sniff[i] === 0) return { kind: 'binary', size: bytes.byteLength };
  }
  try {
    const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    return { kind: 'text', text, markdown: isMarkdown(name) };
  } catch {
    return { kind: 'binary', size: bytes.byteLength };
  }
}

// ownFiles are the files of a message besides those of what it quotes, which show with the quote.
export const ownFiles = (
  files: AttachmentRef[] | undefined,
  quotes: { images?: string[]; file?: string }[] = [],
): AttachmentRef[] =>
  (files ?? []).filter(
    (f) => !quotes.some((q) => q.file === f.id || q.images?.includes(f.id)),
  );
