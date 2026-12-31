import {
  type DraftAttachment,
  dropSent,
  hasUploading,
  MAX_ATTACHMENTS,
  readyAttachmentIds,
  remainingSlots,
  STALE_UPLOAD,
} from '@shared/attachments';
import type { AttachmentRef } from '@shared/types';
import { useEffect, useRef, useState } from 'react';

import { type LocalFile, RiftError } from './client';
import { useRiftClient } from './context';
import { dropFile, isImage, lostPhoto, type Picked } from './files';
import { useKept } from './kept';

// One file that goes with the next message.
export type Draft = DraftAttachment & {
  // On the phone; '' for one the task already has.
  uri: string;
  // Where it was sent to, as an attachment is only good there, and when.
  at: string;
  time: number;
  progress: number;
};

// Uploads outlive the page they were started on, as what is kept does.
const running = new Map<string, AbortController>();

let made = 0;
const newId = () => `f${Date.now().toString(36)}-${++made}`;

const tooMany = `一条消息最多带 ${MAX_ATTACHMENTS} 个附件`;

// useAttachments are the files that go with the message kept under key, and are sent to its device as soon as they are
// picked. taskId is '' for a task that is yet to be made.
export function useAttachments(p: {
  key: string;
  device: string;
  taskId: string;
  // Whether the device can be reached; once it can again, what did not get there is sent anew.
  online?: boolean;
}) {
  const { key, device, taskId, online = true } = p;
  const client = useRiftClient();
  const [drafts, setDrafts] = useKept<Draft[]>(`files:${key}`, () => []);
  const [error, setError] = useState('');
  const place = `${device}/${taskId}`;

  const patch = (id: string, to: Partial<Draft>) =>
    setDrafts((list) =>
      list.map((d) => (d.localId === id ? { ...d, ...to } : d)),
    );

  // start resolves with what the device calls the file, or undefined when it did not get there.
  const start = async (d: Draft): Promise<AttachmentRef | undefined> => {
    if (!client || !device) return undefined;
    running.get(d.localId)?.abort();
    const stop = new AbortController();
    running.set(d.localId, stop);
    patch(d.localId, {
      status: 'uploading',
      at: place,
      progress: 0,
      error: undefined,
      ref: undefined,
    });
    try {
      const ref = await client.upload(
        device,
        taskId,
        { uri: d.uri, name: d.name, mime: d.mime, size: d.size },
        {
          signal: stop.signal,
          onProgress: (progress) => {
            if (!stop.signal.aborted) patch(d.localId, { progress });
          },
        },
      );
      if (stop.signal.aborted) return undefined;
      patch(d.localId, { status: 'ready', ref, time: Date.now() });
      return ref;
    } catch (e) {
      if (stop.signal.aborted) return undefined;
      const old = e instanceof RiftError && e.status === 404 && !e.body;
      patch(d.localId, {
        status: 'error',
        error: old
          ? '那台设备上的 Rift 太旧，请先更新它'
          : e instanceof Error
            ? e.message
            : String(e),
      });
      return undefined;
    } finally {
      if (running.get(d.localId) === stop) running.delete(d.localId);
    }
  };

  const latest = useRef({ drafts, start });
  latest.current = { drafts, start };

  const add = ({ files, errors }: Picked) => {
    const room = remainingSlots(latest.current.drafts);
    const taken = files.slice(0, room);
    for (const f of files.slice(room)) dropFile(f.uri);
    const why = files.length > room ? [...errors, tooMany] : errors;
    setError(why.join('；'));
    if (!taken.length) return;
    const now = taken.map(
      (f: LocalFile): Draft => ({
        localId: newId(),
        name: f.name,
        size: f.size,
        mime: f.mime,
        kind: isImage(f) ? 'image' : 'file',
        status: 'uploading',
        uri: f.uri,
        at: '',
        time: 0,
        progress: 0,
      }),
    );
    setDrafts((list) => [...list, ...now]);
    for (const d of now) void start(d);
  };
  const addLater = useRef(add);
  addLater.current = add;

  // Another device does not have what was sent to the last one.
  useEffect(() => {
    if (!client || !device || !online) return;
    for (const d of latest.current.drafts)
      if (d.uri && d.at && (d.at !== place || d.status === 'error'))
        void latest.current.start(d);
  }, [client, device, place, online]);

  useEffect(() => {
    lostPhoto().then(
      (got) => got.files.length && addLater.current(got),
      () => {},
    );
  }, []);

  const remove = (id: string) => {
    running.get(id)?.abort();
    const d = latest.current.drafts.find((x) => x.localId === id);
    if (d?.uri) dropFile(d.uri);
    setError('');
    setDrafts((list) => list.filter((x) => x.localId !== id));
  };

  return {
    drafts,
    error,
    uploading: hasUploading(drafts),
    // How many more there is room for.
    room: remainingSlots(drafts),
    add,
    remove,
    retry: (id: string) => {
      const d = latest.current.drafts.find((x) => x.localId === id);
      if (d) void start(d);
    },
    // pick asks the user, who may also change their mind.
    pick: async (from: () => Promise<Picked>) => {
      try {
        add(await from());
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      }
    },
    // Puts back what a message the task already has came with.
    restore: (refs: AttachmentRef[]) =>
      setDrafts((list) => [
        ...list,
        ...refs
          .filter((r) => !list.some((d) => d.ref?.id === r.id))
          .map(
            (r): Draft => ({
              localId: `ref-${r.id}`,
              name: r.name,
              size: r.size,
              mime: r.mime,
              kind: r.kind,
              status: 'ready',
              ref: r,
              uri: '',
              at: place,
              time: Date.now(),
              progress: 1,
            }),
          ),
      ]),
    // take gives away what the phone holds, for another message.
    take: () => {
      const mine = latest.current.drafts.filter((d) => d.uri);
      for (const d of mine) running.get(d.localId)?.abort();
      setDrafts(() => []);
      // One that was on its way starts over where it is going now.
      return mine.map((d) => ({ ...d, at: d.at || place }));
    },
    // clear forgets them all: what they were for has them.
    clear: () => {
      for (const d of latest.current.drafts) if (d.uri) dropFile(d.uri);
      setDrafts(() => []);
    },
    ready: readyAttachmentIds(drafts).length > 0,
    // ids are what to send, or undefined when one of them has to be sent again and does not get there.
    ids: async (): Promise<string[] | undefined> => {
      const out: string[] = [];
      for (const d of latest.current.drafts) {
        if (d.status !== 'ready' || !d.ref) continue;
        const stale = !taskId && Date.now() - d.time > STALE_UPLOAD;
        const ref = stale ? await start(d) : d.ref;
        if (!ref) return undefined;
        out.push(ref.id);
      }
      return out;
    },
    sent: (ids: string[]) => {
      for (const d of latest.current.drafts)
        if (d.uri && d.ref && ids.includes(d.ref.id)) dropFile(d.uri);
      setDrafts((list) => dropSent(list, ids) as Draft[]);
    },
  };
}

export type Attachments = ReturnType<typeof useAttachments>;
