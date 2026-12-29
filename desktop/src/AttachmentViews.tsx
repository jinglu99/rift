import { useCallback, useEffect, useRef, useState } from 'react';
import type { AttachmentRef } from '../../shared/types';
import {
  type AttachmentData,
  type DraftAttachment,
  dropSent,
  isImageFile,
  MAX_ATTACHMENTS,
  remainingSlots,
  validateFileInput,
} from '../../shared/attachments';
import {
  defaultClipboardName,
  extractClipboardFiles,
  extractDroppedFiles,
} from './attachments';
import { Icon } from './Icon';
import { Markdown } from './Markdown';
import type { SetDraft } from './drafts';
import { gutter, sizeText } from '../../shared/files';
import { newId } from './uuid';

const previewCache = new Map<string, AttachmentData>();

function cacheKey(device: string, taskId: string, aid: string): string {
  return `${device}/${taskId}/${aid}`;
}

function readAsDataURL(file: File): Promise<string | undefined> {
  return new Promise((resolve) => {
    const reader = new FileReader();
    reader.onload = () =>
      resolve(typeof reader.result === 'string' ? reader.result : undefined);
    reader.onerror = () => resolve(undefined);
    reader.readAsDataURL(file);
  });
}

export async function fetchAttachment(
  device: string,
  taskId: string,
  att: AttachmentRef,
): Promise<{ data?: AttachmentData; error?: string }> {
  const key = cacheKey(device, taskId, att.id);
  const cached = previewCache.get(key);
  if (cached) return { data: cached };
  const r = await window.rift.readAttachment(device, taskId, att.id, att.name);
  if (!r.ok) return { error: r.error || '读不到附件' };
  previewCache.set(key, r.data);
  return { data: r.data };
}

export function useDraftAttachments(
  device: string,
  taskId: string,
  onError: (msg: string) => void,
  // Where they are kept for this message while its page is away; without it they go with the page.
  kept?: [DraftAttachment[], SetDraft<DraftAttachment[]>],
) {
  const own = useState<DraftAttachment[]>([]);
  const [drafts, setDrafts] = kept ?? own;
  const [dragging, setDragging] = useState(false);
  const genRef = useRef(0);
  const draftsRef = useRef(drafts);
  draftsRef.current = drafts;

  const reset = useCallback(() => {
    genRef.current += 1;
    setDrafts([]);
    setDragging(false);
  }, [setDrafts]);

  const keeps = !!kept;
  useEffect(() => {
    if (!keeps) reset();
  }, [device, taskId, reset, keeps]);

  // What goes wrong with a file is told on it; in words only while its message is the one on the page.
  const on = `${device}/${taskId}`;
  const shown = useRef(on);
  useEffect(() => {
    shown.current = on;
    return () => void (shown.current = '');
  }, [on]);
  const tell = useCallback(
    (msg: string) => {
      if (shown.current === on) onError(msg);
    },
    [on, onError],
  );

  const remove = useCallback(
    (localId: string) => {
      setDrafts((list) => list.filter((d) => d.localId !== localId));
    },
    [setDrafts],
  );

  const removeSent = useCallback(
    (ids: string[]) => {
      setDrafts((list) => dropSent(list, ids));
    },
    [setDrafts],
  );

  // addRefs puts attachments the task already has back on the draft, as a rewound message had them.
  const addRefs = useCallback(
    (refs: AttachmentRef[]) => {
      setDrafts((list) => [
        ...list,
        ...refs
          .filter((r) => !list.some((d) => d.ref?.id === r.id))
          .map((r) => ({
            localId: `ref-${r.id}`,
            name: r.name,
            size: r.size,
            mime: r.mime,
            kind: r.kind,
            status: 'ready' as const,
            ref: r,
          })),
      ]);
    },
    [setDrafts],
  );

  const addFiles = useCallback(
    async (files: File[]) => {
      if (files.length === 0) return;
      const gen = genRef.current;
      const slots = remainingSlots(draftsRef.current);
      if (slots <= 0) {
        onError(`单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件`);
        return;
      }
      const chosen = files.slice(0, slots);
      if (files.length > slots) {
        onError(
          `单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件，已忽略超出部分`,
        );
      }
      const errs: string[] = [];
      const toUpload: {
        localId: string;
        file: File;
        name: string;
        kind: 'image' | 'file';
      }[] = [];
      for (let i = 0; i < chosen.length; i++) {
        const f = chosen[i];
        const name = defaultClipboardName(f, i);
        const bad = validateFileInput(name, f.size, f.type);
        if (bad) {
          errs.push(bad);
          continue;
        }
        const kind = isImageFile(name, f.type) ? 'image' : 'file';
        toUpload.push({
          localId: newId(),
          file: f,
          name,
          kind,
        });
      }
      if (errs.length > 0) onError(errs.join('；'));
      if (toUpload.length === 0) return;

      setDrafts((list) => [
        ...list,
        ...toUpload.map(
          (item): DraftAttachment => ({
            localId: item.localId,
            name: item.name,
            size: item.file.size,
            mime: item.file.type || 'application/octet-stream',
            kind: item.kind,
            status: 'uploading',
          }),
        ),
      ]);

      await Promise.all(
        toUpload.map(async (item) => {
          const preview =
            item.kind === 'image' ? await readAsDataURL(item.file) : undefined;
          if (genRef.current !== gen) return;
          if (preview) {
            setDrafts((list) =>
              list.map((d) =>
                d.localId === item.localId ? { ...d, preview } : d,
              ),
            );
          }
          let bytes: Uint8Array;
          try {
            bytes = new Uint8Array(await item.file.arrayBuffer());
          } catch {
            if (genRef.current !== gen) return;
            setDrafts((list) =>
              list.map((d) =>
                d.localId === item.localId
                  ? { ...d, status: 'error', error: '读取文件失败' }
                  : d,
              ),
            );
            return;
          }
          const r = await window.rift.uploadAttachment(device, taskId, {
            name: item.name,
            mime: item.file.type || '',
            data: bytes,
          });
          if (genRef.current !== gen) return;
          if (r.ok) {
            setDrafts((list) =>
              list.map((d) =>
                d.localId === item.localId
                  ? {
                      ...d,
                      name: r.data.name,
                      size: r.data.size,
                      mime: r.data.mime,
                      kind: r.data.kind,
                      status: 'ready',
                      ref: r.data,
                    }
                  : d,
              ),
            );
          } else {
            tell(`${item.name}：${r.error || '上传失败'}`);
            setDrafts((list) =>
              list.map((d) =>
                d.localId === item.localId
                  ? { ...d, status: 'error', error: r.error || '上传失败' }
                  : d,
              ),
            );
          }
        }),
      );
    },
    [device, taskId, onError, tell, setDrafts],
  );

  const pick = useCallback(async () => {
    const gen = genRef.current;
    const slots = remainingSlots(draftsRef.current);
    if (slots <= 0) {
      onError(`单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件`);
      return;
    }
    const res = await window.rift.pickAttachments(device, taskId, slots);
    if (!res || genRef.current !== gen) return;
    if (res.errors.length > 0) tell(res.errors.join('；'));
    if (res.uploaded.length > 0) {
      setDrafts((list) => [
        ...list,
        ...res.uploaded.map(
          (u): DraftAttachment => ({
            localId: newId(),
            name: u.ref.name,
            size: u.ref.size,
            mime: u.ref.mime,
            kind: u.ref.kind,
            preview: u.preview,
            status: 'ready',
            ref: u.ref,
          }),
        ),
      ]);
    }
  }, [device, taskId, onError, tell, setDrafts]);

  const onPaste = useCallback(
    (e: React.ClipboardEvent) => {
      const files = extractClipboardFiles(e.clipboardData);
      if (files.length === 0) return;
      e.preventDefault();
      void addFiles(files);
    },
    [addFiles],
  );

  const dragProps = {
    onDragOver: (e: React.DragEvent) => {
      if (!e.dataTransfer?.types?.includes('Files')) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'copy';
      if (!dragging) setDragging(true);
    },
    onDragLeave: (e: React.DragEvent) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
        setDragging(false);
      }
    },
    onDrop: (e: React.DragEvent) => {
      const files = extractDroppedFiles(e.dataTransfer);
      setDragging(false);
      if (files.length === 0) return;
      e.preventDefault();
      void addFiles(files);
    },
  };

  return {
    drafts,
    dragging,
    pick,
    addFiles,
    remove,
    removeSent,
    addRefs,
    reset,
    onPaste,
    dragProps,
  };
}

export function DraftStrip(props: {
  drafts: DraftAttachment[];
  disabled?: boolean;
  onRemove: (localId: string) => void;
}) {
  if (props.drafts.length === 0) return null;
  return (
    <div className="att-strip" role="list" aria-label="待发送附件">
      {props.drafts.map((d) => (
        <div
          key={d.localId}
          role="listitem"
          className={`att-chip${d.status === 'error' ? ' err' : ''}`}
          title={d.error ? `${d.name}：${d.error}` : d.name}
        >
          {d.kind === 'image' && d.preview ? (
            <img className="att-thumb" src={d.preview} alt={d.name} />
          ) : (
            <span className="att-ic">
              <Icon name="file" size={14} />
            </span>
          )}
          <span className="att-meta">
            <span className="att-name">{d.name}</span>
            <span className="att-sub tnum">
              {d.status === 'uploading'
                ? '上传中…'
                : d.status === 'error'
                  ? d.error || '上传失败'
                  : sizeText(d.size)}
            </span>
          </span>
          {d.status === 'uploading' && (
            <span className="spin" aria-label="上传中" />
          )}
          <button
            type="button"
            className="att-rm"
            aria-label={`移除 ${d.name}`}
            disabled={props.disabled}
            onClick={() => props.onRemove(d.localId)}
          >
            <Icon name="close" size={12} />
          </button>
        </div>
      ))}
    </div>
  );
}

function ImageThumb(props: {
  device: string;
  taskId: string;
  att: AttachmentRef;
  onOpen: (att: AttachmentRef) => void;
}) {
  const { device, taskId, att } = props;
  const key = cacheKey(device, taskId, att.id);
  const [data, setData] = useState<AttachmentData | null>(
    () => previewCache.get(key) ?? null,
  );
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (previewCache.has(key)) {
      setData(previewCache.get(key) ?? null);
      return;
    }
    let live = true;
    void fetchAttachment(device, taskId, att).then((r) => {
      if (!live) return;
      if (r.data) setData(r.data);
      else setFailed(true);
    });
    return () => {
      live = false;
    };
  }, [device, taskId, att, key]);

  return (
    <button
      type="button"
      className="me-img-btn"
      aria-label={`预览 ${att.name}`}
      title={`${att.name} (${sizeText(att.size)})`}
      onClick={() => props.onOpen(att)}
    >
      {data?.kind === 'image' ? (
        <img className="me-img" src={data.src} alt={att.name} />
      ) : (
        <span className="me-img-ph">
          <Icon name="file" size={14} />
          <span>{failed ? '加载失败' : att.name}</span>
        </span>
      )}
    </button>
  );
}

export function MessageAttachments(props: {
  device: string;
  taskId: string;
  attachments: AttachmentRef[];
  onOpen: (att: AttachmentRef) => void;
}) {
  const images = props.attachments.filter((a) => a.kind === 'image');
  const files = props.attachments.filter((a) => a.kind !== 'image');
  return (
    <div className="me-atts" aria-label="已附带文件">
      {images.length > 0 && (
        <div className="me-imgs">
          {images.map((a) => (
            <ImageThumb
              key={a.id}
              device={props.device}
              taskId={props.taskId}
              att={a}
              onOpen={props.onOpen}
            />
          ))}
        </div>
      )}
      {files.length > 0 && (
        <div className="me-files">
          {files.map((a) => (
            <button
              key={a.id}
              type="button"
              className="me-file"
              aria-label={`查看 ${a.name}`}
              title={a.name}
              onClick={() => props.onOpen(a)}
            >
              <Icon name="file" size={13} />
              <span className="me-file-name">{a.name}</span>
              <span className="me-file-size tnum">{sizeText(a.size)}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export function AttachmentLightbox(props: {
  device: string;
  taskId: string;
  att: AttachmentRef;
  onClose: () => void;
}) {
  const { device, taskId, att, onClose } = props;
  const key = cacheKey(device, taskId, att.id);
  const [data, setData] = useState<AttachmentData | null>(
    () => previewCache.get(key) ?? null,
  );
  const [error, setError] = useState('');

  useEffect(() => {
    let live = true;
    setError('');
    void fetchAttachment(device, taskId, att).then((r) => {
      if (!live) return;
      if (r.data) setData(r.data);
      else setError(r.error || '读不到附件');
    });
    return () => {
      live = false;
    };
  }, [device, taskId, att]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return (
    <div
      className="lb-mask"
      role="dialog"
      aria-modal="true"
      aria-label={`附件预览：${att.name}`}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="lb-card">
        <div className="lb-head">
          <span className="lb-title grow" title={att.name}>
            {att.name}
          </span>
          {att.size > 0 && (
            <span className="lb-size tnum">{sizeText(att.size)}</span>
          )}
          <button
            type="button"
            className="ibtn"
            aria-label="关闭预览"
            onClick={onClose}
          >
            <Icon name="close" size={14} />
          </button>
        </div>
        <div className="lb-body">
          {error && (
            <div className="perr" role="alert">
              读不到附件：{error}
            </div>
          )}
          {!data && !error && <div className="pnote">读取中…</div>}
          {data?.kind === 'image' && (
            <img className="lb-img" src={data.src} alt={att.name} />
          )}
          {data?.kind === 'text' &&
            (data.markdown ? (
              <div className="md fmd" aria-label="Markdown 预览">
                <Markdown text={data.text} />
              </div>
            ) : (
              <div className="fcode" aria-label="文本预览">
                <pre className="fln" aria-hidden="true">
                  {gutter(data.text)}
                </pre>
                <pre className="fsrc">{data.text}</pre>
              </div>
            ))}
          {data?.kind === 'binary' && (
            <div className="pnote">
              这是二进制文件（{sizeText(data.size)}），不能预览
            </div>
          )}
          {data?.kind === 'too_large' && (
            <div className="pnote">
              文件太大（{sizeText(data.size)}），文本超过 1 MB 不预览
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
