import { describe, expect, it } from 'vitest';
import { conversation, feed } from '../../shared/state';
import type { AttachmentRef, Event } from '../../shared/types';
import {
  canSendMessage,
  decodeAttachmentPreview,
  dropSent,
  type DraftAttachment,
  isImageFile,
  MAX_ATTACHMENTS,
  MAX_FILE_BYTES,
  MAX_IMAGE_BYTES,
  MAX_TEXT_PREVIEW_BYTES,
  readyAttachmentIds,
  remainingSlots,
  validateFileInput,
} from '../../shared/attachments';
import {
  attachmentLimit,
  HeldFiles,
  defaultClipboardName,
  extractClipboardFiles,
  extractDroppedFiles,
  type PickedFilesIO,
  type PickedUpload,
  uploadPicked,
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

const fileOf = (name: string, type = ''): File => {
  const f = new File(['x'], name || 'placeholder', { type });
  // Browsers name the files they hand out; a File with no name stands in for one that has none.
  if (!name) Object.defineProperty(f, 'name', { value: '' });
  return f;
};

describe('pasted and dropped files', () => {
  it('keeps the name a file has and makes one for a file without', () => {
    expect(defaultClipboardName(fileOf('image.png', 'image/png'), 0)).toBe(
      'image.png',
    );
    expect(defaultClipboardName(fileOf('', 'image/png'), 0)).toBe(
      'screenshot.png',
    );
    expect(defaultClipboardName(fileOf('', 'image/png'), 2)).toBe(
      'screenshot-3.png',
    );
    expect(defaultClipboardName(fileOf('', 'text/plain'), 1)).toBe(
      'file-2.txt',
    );
    expect(defaultClipboardName(fileOf('', 'application/x-thing'), 0)).toBe(
      'file',
    );
  });

  it('takes the files among the clipboard items and falls back to its file list', () => {
    const a = fileOf('a.png', 'image/png');
    const b = fileOf('b.txt', 'text/plain');
    const transfer = (
      items: [kind: string, file: File | null][],
      files: File[],
    ): DataTransfer =>
      ({
        items: items.map(([kind, f]) => ({ kind, getAsFile: () => f })),
        files,
      }) as unknown as DataTransfer;
    expect(extractClipboardFiles(null)).toEqual([]);
    expect(
      extractClipboardFiles(
        transfer(
          [
            ['string', null],
            ['file', a],
            ['file', b],
          ],
          [],
        ),
      ),
    ).toEqual([a, b]);
    // Items that give no file, as from some applications: the list is tried instead.
    expect(extractClipboardFiles(transfer([['file', null]], [a, b]))).toEqual([
      a,
      b,
    ]);
    expect(
      extractClipboardFiles({ files: [b] } as unknown as DataTransfer),
    ).toEqual([b]);
    expect(extractClipboardFiles(transfer([], []))).toEqual([]);
  });

  it('takes what was dropped from its file list only', () => {
    const a = fileOf('a.png', 'image/png');
    expect(extractDroppedFiles(null)).toEqual([]);
    expect(
      extractDroppedFiles({ files: [a] } as unknown as DataTransfer),
    ).toEqual([a]);
    expect(extractDroppedFiles({} as unknown as DataTransfer)).toEqual([]);
  });
});

describe('attachmentLimit', () => {
  it.each([
    [0, 0],
    [3, 3],
    [9, MAX_ATTACHMENTS],
    [2.7, 2],
    [-1, 0],
    [Number.NaN, 0],
    [Number.POSITIVE_INFINITY, MAX_ATTACHMENTS],
  ])('room for %s more is %s', (asked, want) => {
    expect(attachmentLimit(asked)).toBe(want);
  });
});

type PickedFile = {
  size?: number;
  isFile?: boolean;
  data?: Uint8Array | null;
};

// pickIO answers from a table of files; every read and upload is recorded.
function pickIO(
  files: Record<string, PickedFile>,
  answers: Record<string, PickedUpload> = {},
): { io: PickedFilesIO; uploads: [string, number][]; reads: string[] } {
  const uploads: [string, number][] = [];
  const reads: string[] = [];
  const ok: PickedUpload = { ok: true, ref: ref('a_up') };
  return {
    uploads,
    reads,
    io: {
      stat: async (p) => {
        const f = files[p];
        return f === undefined
          ? null
          : {
              size: f.size ?? f.data?.byteLength ?? 0,
              isFile: f.isFile ?? true,
            };
      },
      read: async (p) => {
        reads.push(p);
        return files[p]?.data ?? null;
      },
      upload: async (name, data) => {
        uploads.push([name, data.byteLength]);
        return answers[name] ?? ok;
      },
    },
  };
}

describe('uploadPicked', () => {
  const hello = new TextEncoder().encode('hello');

  it('keeps what got there to send it elsewhere, without telling where the file is', async () => {
    const { io } = pickIO({ '/dir/a.txt': { data: hello } });
    const held = new HeldFiles<{ path: string; name: string }>(2);
    const out = await uploadPicked(
      [
        { path: '/dir/a.txt', name: 'a.txt' },
        { path: '/dir/none.txt', name: 'none.txt' },
      ],
      5,
      { ...io, hold: (f) => held.hold(f) },
    );
    expect(out.uploaded).toHaveLength(1);
    const { held: id = '' } = out.uploaded[0];
    expect(id).not.toContain('/dir');
    expect(held.get(id)).toEqual({ path: '/dir/a.txt', name: 'a.txt' });
    held.hold({ path: '/b', name: 'b' });
    held.hold({ path: '/c', name: 'c' });
    expect(held.get(id)).toBeUndefined();
  });

  it('reports a message that has no room left and uploads nothing', async () => {
    const { io, uploads } = pickIO({});
    expect(
      await uploadPicked([{ path: '/a.txt', name: 'a.txt' }], 0, io),
    ).toEqual({
      uploaded: [],
      errors: [`单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件`],
    });
    expect(uploads).toEqual([]);
  });

  it('leaves out the files beyond the room there is and says so', async () => {
    const { io, uploads } = pickIO({
      '/a.txt': { data: hello },
      '/b.txt': { data: hello },
      '/c.txt': { data: hello },
    });
    const out = await uploadPicked(
      [
        { path: '/a.txt', name: 'a.txt' },
        { path: '/b.txt', name: 'b.txt' },
        { path: '/c.txt', name: 'c.txt' },
      ],
      2,
      io,
    );
    expect(out.uploaded.map((u) => u.ref.id)).toEqual(['a_up', 'a_up']);
    expect(out.errors).toEqual([
      `单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件，已忽略超出部分`,
    ]);
    expect(uploads.map(([name]) => name)).toEqual(['a.txt', 'b.txt']);
  });

  it.each([
    ['a file that is gone', {}, 'x.txt', '读不到文件：x.txt'],
    [
      'a folder or a special file',
      { '/x': { isFile: false } },
      'x.txt',
      '不能上传文件夹或特殊文件：x.txt',
    ],
    [
      'an empty file',
      { '/x': { data: new Uint8Array() } },
      'x.txt',
      'x.txt是空的，不能上传',
    ],
    [
      'an image over the limit',
      { '/x': { size: MAX_IMAGE_BYTES + 1, data: hello } },
      'x.png',
      'x.png超过 5 MB 上限',
    ],
    [
      'a file over the limit',
      { '/x': { size: MAX_FILE_BYTES + 1, data: hello } },
      'x.txt',
      'x.txt超过 20 MB 上限',
    ],
    [
      'a file that cannot be read',
      { '/x': { size: 5, data: null } },
      'x.txt',
      '读不到文件：x.txt',
    ],
  ])(
    'reports %s and uploads nothing',
    async (_name, files, fileName, error) => {
      const { io, uploads } = pickIO(files);
      const out = await uploadPicked(
        [{ path: '/x', name: fileName }],
        MAX_ATTACHMENTS,
        io,
      );
      expect(out).toEqual({ uploaded: [], errors: [error] });
      expect(uploads).toEqual([]);
    },
  );

  it.each<[string, PickedUpload, string]>([
    [
      'a riftd too old for attachments',
      { ok: false, status: 404, error: 'Not Found' },
      '目标设备的 riftd 版本过旧，不支持附件',
    ],
    [
      'another failure',
      { ok: false, status: 500, error: 'riftd 内部错误' },
      'x.txt：riftd 内部错误',
    ],
  ])('reports %s', async (_name, answer, error) => {
    const { io } = pickIO({ '/x': { data: hello } }, { 'x.txt': answer });
    expect(
      await uploadPicked([{ path: '/x', name: 'x.txt' }], MAX_ATTACHMENTS, io),
    ).toEqual({ uploaded: [], errors: [error] });
  });

  it('goes on with the other files after one that cannot be used', async () => {
    const png = ref('a_png');
    const { io, uploads } = pickIO(
      {
        '/a.png': { data: hello },
        '/b.txt': { size: 0, data: hello },
        '/c.txt': { data: hello },
      },
      { 'a.png': { ok: true, ref: png } },
    );
    const out = await uploadPicked(
      [
        { path: '/a.png', name: 'a.png' },
        { path: '/b.txt', name: 'b.txt' },
        { path: '/c.txt', name: 'c.txt' },
      ],
      MAX_ATTACHMENTS,
      io,
    );
    expect(out.errors).toEqual(['b.txt是空的，不能上传']);
    expect(out.uploaded.map((u) => u.ref.id)).toEqual(['a_png', 'a_up']);
    expect(uploads).toEqual([
      ['a.png', 5],
      ['c.txt', 5],
    ]);
  });

  it('shows a picture that was uploaded and not another file', async () => {
    const { io } = pickIO(
      { '/a.png': { data: hello }, '/b.txt': { data: hello } },
      {
        'a.png': { ok: true, ref: ref('a_png') },
        'b.txt': { ok: true, ref: ref('a_txt', 'file') },
      },
    );
    const out = await uploadPicked(
      [
        { path: '/a.png', name: 'a.png' },
        { path: '/b.txt', name: 'b.txt' },
      ],
      MAX_ATTACHMENTS,
      io,
    );
    expect(out.errors).toEqual([]);
    expect(out.uploaded[0].preview).toBe(
      `data:image/png;base64,${Buffer.from(hello).toString('base64')}`,
    );
    expect(out.uploaded[1].preview).toBeUndefined();
  });
});

describe('dropSent', () => {
  const draft = (
    localId: string,
    status: DraftAttachment['status'],
    id?: string,
  ): DraftAttachment => ({
    localId,
    name: `${localId}.png`,
    size: 1,
    mime: 'image/png',
    kind: 'image',
    status,
    ...(id
      ? {
          ref: {
            id,
            name: `${localId}.png`,
            mime: 'image/png',
            size: 1,
            kind: 'image',
          },
        }
      : {}),
  });
  it('drops only what was sent and keeps attachments added while it was sending', () => {
    const list = [
      draft('a', 'ready', 'att_a'),
      draft('b', 'ready', 'att_b'),
      draft('c', 'uploading'),
      draft('d', 'error'),
    ];
    expect(dropSent(list, ['att_a']).map((d) => d.localId)).toEqual([
      'b',
      'c',
      'd',
    ]);
    expect(dropSent(list, []).map((d) => d.localId)).toEqual([
      'a',
      'b',
      'c',
      'd',
    ]);
  });
});
