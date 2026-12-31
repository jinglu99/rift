import {
  MAX_ATTACHMENTS,
  toBase64,
  type UploadedAttachment,
  validateFileInput,
} from '../../shared/attachments';
import type { AttachmentRef } from '../../shared/types';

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

export function defaultClipboardName(file: File, index: number): string {
  if (file.name) return file.name;
  const ext = MIME_TO_EXT[file.type] ?? '';
  const base = file.type.startsWith('image/') ? 'screenshot' : 'file';
  return index === 0 ? `${base}${ext}` : `${base}-${index + 1}${ext}`;
}

/** How many attachments the message the files are picked for can still take. */
export function attachmentLimit(maxCount: number): number {
  return Math.max(
    0,
    Math.min(MAX_ATTACHMENTS, Math.floor(Number(maxCount) || 0)),
  );
}

export type PickedUpload =
  | { ok: true; ref: AttachmentRef }
  | { ok: false; status: number; error: string };

/** Reading files and sending them to riftd, so the rules can be tested without either. */
export type PickedFilesIO = {
  stat(path: string): Promise<{ size: number; isFile: boolean } | null>;
  read(path: string): Promise<Uint8Array | null>;
  upload(name: string, data: Uint8Array): Promise<PickedUpload>;
  // Keeps the file so that it can be sent to another device later, and says what it goes by.
  hold?(file: { path: string; name: string }): string;
};

export type PickedOutcome = {
  uploaded: UploadedAttachment[];
  errors: string[];
};

/**
 * Checks and uploads the files chosen in the open dialog, at most limit of them; one that cannot be
 * used is reported and the others still go out.
 */
export async function uploadPicked(
  files: { path: string; name: string }[],
  limit: number,
  io: PickedFilesIO,
): Promise<PickedOutcome> {
  const out: PickedOutcome = { uploaded: [], errors: [] };
  if (limit <= 0) {
    out.errors.push(`单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件`);
    return out;
  }
  const chosen = files.slice(0, limit);
  if (files.length > limit) {
    out.errors.push(
      `单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件，已忽略超出部分`,
    );
  }
  for (const file of chosen) {
    const st = await io.stat(file.path);
    if (!st) {
      out.errors.push(`读不到文件：${file.name}`);
      continue;
    }
    if (!st.isFile) {
      out.errors.push(`不能上传文件夹或特殊文件：${file.name}`);
      continue;
    }
    const bad = validateFileInput(file.name, st.size);
    if (bad) {
      out.errors.push(bad);
      continue;
    }
    const data = await io.read(file.path);
    if (!data) {
      out.errors.push(`读不到文件：${file.name}`);
      continue;
    }
    const r = await io.upload(file.name, data);
    if (!r.ok) {
      out.errors.push(
        r.status === 404
          ? '目标设备的 riftd 版本过旧，不支持附件'
          : `${file.name}：${r.error}`,
      );
      continue;
    }
    out.uploaded.push({
      ref: r.ref,
      ...(io.hold ? { held: io.hold(file) } : {}),
      preview:
        r.ref.kind === 'image'
          ? `data:${r.ref.mime};base64,${toBase64(data)}`
          : undefined,
    });
  }
  return out;
}

/** What the user picked in a dialog, for sending it once more: the page knows it by a name only, never by its path. */
export class HeldFiles<T> {
  private readonly all = new Map<string, T>();
  private n = 0;

  constructor(private readonly most = 200) {}

  hold(file: T): string {
    const id = `held-${++this.n}`;
    this.all.set(id, file);
    const oldest = this.all.keys().next().value;
    if (this.all.size > this.most && oldest) this.all.delete(oldest);
    return id;
  }

  get(id: string): T | undefined {
    return this.all.get(id);
  }
}

export const NOT_HELD = '读不到这个文件了，请移除后重新添加';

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
