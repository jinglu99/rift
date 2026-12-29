import { useCallback, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { isLongPaste, PASTED, pasteSize } from '../../shared/pasted';
import type { SetDraft } from './drafts';
import { Icon } from './Icon';

// typed puts a pasted text after what is in the input.
export const typed = (paste: string) => (text: string) =>
  text.trim() ? `${text}\n${paste}` : paste;

type SetPastes = (to: (all: string[]) => string[]) => void;

// pasteInto keeps a long text pasted into an input apart from what is typed. files takes a paste that is one or more
// files.
export const pasteInto =
  (files: (e: React.ClipboardEvent) => void, set: SetPastes) =>
  (e: React.ClipboardEvent) => {
    files(e);
    if (e.defaultPrevented) return;
    const text = e.clipboardData.getData('text/plain').replaceAll('\r\n', '\n');
    if (!isLongPaste(text)) return;
    e.preventDefault();
    set((all) => [...all, text]);
  };

// usePastes holds the long texts pasted into a message.
export function usePastes(
  files: (e: React.ClipboardEvent) => void,
  initial: string[] = [],
  // Where they are kept while the page is away; without it they go with the page.
  kept?: [string[], SetDraft<string[]>],
) {
  const own = useState(initial);
  const [pastes, set] = kept ?? own;
  const onPaste = pasteInto(files, set);
  // More may have been pasted while the message was on its way.
  const sent = (what: string[]) =>
    set((all) =>
      what.every((p, i) => all[i] === p) ? all.slice(what.length) : all,
    );
  return { pastes, set, onPaste, sent };
}

// PastedStrip shows them over the input; onType puts one into the input to be changed.
export function PastedStrip(props: {
  pastes: string[];
  disabled?: boolean;
  onChange(pastes: string[]): void;
  onType?(paste: string): void;
}) {
  const { pastes, disabled } = props;
  const [open, setOpen] = useState<number | null>(null);
  const close = useCallback(() => setOpen(null), []);
  const without = (i: number) => pastes.filter((_, j) => j !== i);
  if (pastes.length === 0) return null;
  return (
    <div className="att-strip" role="list" aria-label={PASTED}>
      {pastes.map((p, i) => (
        <div key={i} role="listitem" className="att-chip">
          <button
            type="button"
            className="paste-open"
            aria-label={`查看${PASTED}，${pasteSize(p)}`}
            title="查看全文"
            onClick={() => setOpen(i)}
          >
            <span className="att-ic">
              <Icon name="copy" size={14} />
            </span>
            <span className="att-meta">
              <span className="att-name">{PASTED}</span>
              <span className="att-sub tnum">{pasteSize(p)}</span>
            </span>
          </button>
          <button
            type="button"
            className="att-rm"
            aria-label={`移除${PASTED}`}
            disabled={disabled}
            onClick={() => props.onChange(without(i))}
          >
            <Icon name="close" size={12} />
          </button>
        </div>
      ))}
      {open !== null && pastes[open] !== undefined && (
        <PastedText text={pastes[open]} onClose={close}>
          {props.onType && (
            <button
              type="button"
              className="btn secondary sm"
              disabled={disabled}
              onClick={() => {
                props.onType!(pastes[open]);
                props.onChange(without(open));
                close();
              }}
            >
              放进输入框修改
            </button>
          )}
        </PastedText>
      )}
    </div>
  );
}

// PastedCards are those of a message that was sent.
export function PastedCards({ pastes }: { pastes: string[] }) {
  const [open, setOpen] = useState<string | null>(null);
  const close = useCallback(() => setOpen(null), []);
  if (pastes.length === 0) return null;
  return (
    <div className="me-files me-pastes">
      {pastes.map((p, i) => (
        <button
          key={i}
          type="button"
          className="me-file"
          aria-label={`查看${PASTED}，${pasteSize(p)}`}
          onClick={() => setOpen(p)}
        >
          <Icon name="copy" size={13} />
          <span className="me-file-name">{PASTED}</span>
          <span className="me-file-size tnum">{pasteSize(p)}</span>
        </button>
      ))}
      {open !== null && <PastedText text={open} onClose={close} />}
    </div>
  );
}

function PastedText(props: {
  text: string;
  onClose(): void;
  children?: React.ReactNode;
}) {
  const { text, onClose } = props;
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);
  // Over the panels too, which lie above the conversation it is in.
  return createPortal(
    <div
      className="lb-mask"
      role="dialog"
      aria-modal="true"
      aria-label={PASTED}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="lb-card">
        <div className="lb-head">
          <span className="lb-title">{PASTED}</span>
          <span className="grow">
            <span className="lb-size tnum">{pasteSize(text)}</span>
          </span>
          {props.children}
          <button
            type="button"
            className="btn secondary sm"
            onClick={() =>
              void window.rift.copy(text).then(() => setCopied(true))
            }
          >
            {copied ? '已复制' : '复制'}
          </button>
          <button
            type="button"
            className="ibtn"
            aria-label="关闭"
            onClick={onClose}
          >
            <Icon name="close" size={14} />
          </button>
        </div>
        <div className="lb-body">
          <pre className="paste-text">{text}</pre>
        </div>
      </div>
    </div>,
    document.body,
  );
}
