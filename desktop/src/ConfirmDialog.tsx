import { type ReactNode, useEffect, useId, useRef } from 'react';

// A modal question with one action; Esc or a click outside cancels.
export function ConfirmDialog(props: {
  title: string;
  body: ReactNode;
  confirmLabel: string;
  cancelLabel?: string;
  // There is nothing to cancel.
  only?: boolean;
  disabled?: boolean;
  // Something is lost for good: Enter alone must not do it, so 取消 has the focus.
  danger?: boolean;
  // Why it did not work.
  error?: string;
  // Extra controls shown between the body and the buttons.
  children?: ReactNode;
  // Another way to go on, beside the one that confirmLabel names.
  other?: { label: string; onClick: () => void };
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const id = useId();
  const first = useRef<HTMLButtonElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const cancel = useRef(props.onCancel);
  cancel.current = props.onCancel;
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    // A field that took it keeps it.
    if (!box.current?.contains(opener)) first.current?.focus();
    // Captured first so Esc only closes the dialog, not the side panel behind it too.
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      cancel.current();
    };
    window.addEventListener('keydown', key, true);
    return () => {
      window.removeEventListener('keydown', key, true);
      opener?.focus();
    };
  }, []);
  return (
    <div className="dialog-scrim" onMouseDown={props.onCancel}>
      <div
        ref={box}
        className="dialog"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-t`}
        aria-describedby={`${id}-b`}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="dialog-title" id={`${id}-t`}>
          {props.title}
        </div>
        <div className="dialog-body" id={`${id}-b`}>
          {props.body}
        </div>
        {props.children}
        {props.error && (
          <div className="form-err" role="alert">
            {props.error}
          </div>
        )}
        <div className="dialog-acts">
          {props.other && (
            <button className="btn ghost" onClick={props.other.onClick}>
              {props.other.label}
            </button>
          )}
          {!props.only && (
            <button
              ref={props.danger ? first : undefined}
              className="btn ghost"
              onClick={props.onCancel}
            >
              {props.cancelLabel ?? '取消'}
            </button>
          )}
          <button
            ref={props.danger ? undefined : first}
            className={props.danger ? 'btn del' : 'btn primary'}
            disabled={props.disabled}
            onClick={props.onConfirm}
          >
            {props.confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
