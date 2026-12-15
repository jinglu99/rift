import { describe, expect, it } from 'vitest';
import { conversation, feed } from '../../shared/state';
import type { AttachmentRef, Event } from '../../shared/types';
import {
  canSendMessage,
  decodeAttachmentPreview,
  type DraftAttachment,
  isImageFile,
  MAX_ATTACHMENTS,
  MAX_FILE_BYTES,
  MAX_IMAGE_BYTES,
  MAX_TEXT_PREVIEW_BYTES,
  readyAttachmentIds,
  remainingSlots,
  validateFileInput,
} from './attachments';

const ref = (id: string, kind: 'image' | 'file' = 'image'): AttachmentRef => ({
  id,
  name: kind === 'image' ? `${id}.png` : `${id}.log`,
  mime: kind === 'image' ? 'image/png' : 'text/plain',
  size: 128,
  kind,
});

const draft = (
  id: string,
  status: DraftAttachment['status'],
): DraftAttachment => ({
  localId: id,
  name: `${id}.png`,
  size: 128,
  mime: 'image/png',
  kind: 'image',
  status,
  ...(status === 'ready' ? { ref: ref(id) } : {}),
});

describe('attachments helpers', () => {
  it('classifies images by MIME or extension', () => {
    expect(isImageFile('photo.PNG')).toBe(true);
    expect(isImageFile('blob', 'image/webp; charset=binary')).toBe(true);
    expect(isImageFile('notes.md', 'text/markdown')).toBe(false);
    expect(isImageFile('report.pdf', 'application/pdf')).toBe(false);
  });

  it('enforces empty, image 5MB and general file 20MB limits', () => {
    expect(validateFileInput('a.txt', 0, 'text/plain')).toContain('空的');
    expect(validateFileInput('a.png', MAX_IMAGE_BYTES, 'image/png')).toBeNull();
    expect(
      validateFileInput('a.png', MAX_IMAGE_BYTES + 1, 'image/png'),
    ).toContain('5 MB');
    expect(
      validateFileInput('a.pdf', MAX_IMAGE_BYTES + 1, 'application/pdf'),
    ).toBeNull();
    expect(
      validateFileInput('a.pdf', MAX_FILE_BYTES + 1, 'application/pdf'),
    ).toContain('20 MB');
  });

  it('counts remaining slots ignoring errored drafts', () => {
    expect(remainingSlots([])).toBe(MAX_ATTACHMENTS);
    expect(
      remainingSlots([
        draft('1', 'ready'),
        draft('2', 'uploading'),
        draft('3', 'error'),
      ]),
    ).toBe(MAX_ATTACHMENTS - 2);
  });

  it('allows attachment-only send and blocks while uploading', () => {
    expect(canSendMessage('', [])).toBe(false);
    expect(canSendMessage('', [draft('1', 'ready')])).toBe(true);
    expect(
      canSendMessage('hello', [draft('1', 'ready'), draft('2', 'uploading')]),
    ).toBe(false);
    expect(
      readyAttachmentIds([draft('1', 'ready'), draft('2', 'error')]),
    ).toEqual(['1']);
  });

  it('decodes image, text, markdown, binary and oversized previews', () => {
    const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47]);
    const img = decodeAttachmentPreview('a.png', 'image/png', png);
    expect(img).toEqual({
      kind: 'image',
      mime: 'image/png',
      src: 'data:image/png;base64,iVBORw==',
    });

    const md = decodeAttachmentPreview(
      'README.md',
      'text/markdown',
      new TextEncoder().encode('# hi'),
    );
    expect(md).toEqual({ kind: 'text', text: '# hi', markdown: true });

    const code = decodeAttachmentPreview(
      'app.log',
      'text/plain',
      new TextEncoder().encode('line 1\nline 2'),
    );
    expect(code).toEqual({
      kind: 'text',
      text: 'line 1\nline 2',
      markdown: false,
    });

    const bin = decodeAttachmentPreview(
      'data.bin',
      'application/octet-stream',
      new Uint8Array([1, 0, 2]),
    );
    expect(bin).toEqual({ kind: 'binary', size: 3 });

    const huge = decodeAttachmentPreview(
      'big.log',
      'text/plain',
      new Uint8Array(MAX_TEXT_PREVIEW_BYTES + 1).fill(0x61),
    );
    expect(huge).toEqual({
      kind: 'too_large',
      size: MAX_TEXT_PREVIEW_BYTES + 1,
    });
  });

  it('preserves user_message attachments in shared feed() and conversation()', () => {
    const a = ref('a_1', 'image');
    const evs: Event[] = [
      {
        task_id: 't1',
        seq: 1,
        ts: '2026-12-15T10:00:00Z',
        type: 'user_message',
        text: '',
        attachments: [a],
      },
    ];
    expect(feed(evs)).toEqual([
      { kind: 'user', key: '1', text: '', attachments: [a] },
    ]);
    expect(conversation(evs)).toEqual([
      { kind: 'user', key: '1', text: '', attachments: [a] },
    ]);
  });
});
