import type { AttachmentKind, AttachmentRef } from '../../shared/types';

export const MAX_IMAGE_BYTES = 5 * 1024 * 1024;
export const MAX_FILE_BYTES = 20 * 1024 * 1024;
export const MAX_ATTACHMENTS = 5;
export const MAX_TEXT_PREVIEW_BYTES = 1024 * 1024;

export type UploadedAttachment = {
  ref: AttachmentRef;
  preview?: string;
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

const MIME_TO_EXT: Record<string, string> = {
  'image/png': '.png',
  'image/jpeg': '.jpg',
  'image/gif': '.gif',
  'image/webp': '.webp',
  'image/svg+xml': '.svg',
  'image/bmp': '.bmp',
  'application/pdf': '.pdf',
  'text/plain': '.txt',
};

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

export function defaultClipboardName(file: File, index: number): string {
  if (file.name && file.name !== 'image.png') return file.name;
  const ext = MIME_TO_EXT[file.type] ?? '';
  if (file.name) return file.name;
  const base = file.type.startsWith('image/') ? 'screenshot' : 'file';
  return index === 0 ? `${base}${ext}` : `${base}-${index + 1}${ext}`;
}

export function extractClipboardFiles(dt: DataTransfer | null): File[] {
  if (!dt) return [];
  const out: File[] = [];
  if (dt.items && dt.items.length > 0) {
    for (let i = 0; i < dt.items.length; i++) {
      const item = dt.items[i];
      if (item.kind !== 'file') continue;
      const f = item.getAsFile();
      if (f) out.push(f);
    }
    if (out.length > 0) return out;
  }
  if (dt.files && dt.files.length > 0) {
    return Array.from(dt.files);
  }
  return [];
}

export function extractDroppedFiles(dt: DataTransfer | null): File[] {
  if (!dt || !dt.files) return [];
  return Array.from(dt.files);
}

const isMarkdown = (name: string) => /\.(md|markdown)$/i.test(name);

function toBase64(bytes: Uint8Array): string {
  if (typeof Buffer !== 'undefined')
    return Buffer.from(bytes).toString('base64');
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) {
    bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(bin);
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
