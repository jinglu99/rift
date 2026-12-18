import {
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from 'react';
import { Icon, type IconName } from './Icon';

export type PickItem =
  | { kind: 'heading'; label: string }
  | { kind: 'divider' }
  // An action that leaves the menu, such as opening settings.
  | { kind: 'action'; label: string; icon?: IconName; onPick: () => void }
  | {
      kind: 'radio' | 'check';
      label: string;
      hint?: string;
      icon?: IconName;
      checked: boolean;
      disabled?: boolean;
      onPick: () => void;
    };

// usePopover opens a menu upward from its trigger and closes it on outside clicks, Escape, blur and resize.
export function usePopover(width: number) {
  const [at, setAt] = useState<{ left: number; bottom: number } | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!at) return;
    menu.current
      ?.querySelector<HTMLButtonElement>('[aria-checked="true"], button')
      ?.focus();
    const down = (e: MouseEvent) => {
      const t = e.target as Node;
      if (!menu.current?.contains(t) && !trigger.current?.contains(t))
        setAt(null);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      setAt(null);
      trigger.current?.focus();
    };
    const gone = () => setAt(null);
    window.addEventListener('mousedown', down);
    window.addEventListener('keydown', key, true);
    window.addEventListener('blur', gone);
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', down);
      window.removeEventListener('keydown', key, true);
      window.removeEventListener('blur', gone);
      window.removeEventListener('resize', gone);
    };
  }, [at]);

  const toggle = () => {
    if (at) return setAt(null);
    const r = trigger.current!.getBoundingClientRect();
    setAt({
      left: Math.max(8, Math.min(r.left, window.innerWidth - width)),
      bottom: window.innerHeight - r.top + 6,
    });
  };
  return { at, setAt, trigger, menu, toggle };
}

// PickMenu is a composer button that opens its choices upward, since the composer sits at the bottom.
export function PickMenu(props: {
  label: string;
  title?: string;
  className?: string;
  disabled?: boolean;
  items: PickItem[];
  children: ReactNode;
}) {
  const { at, setAt, trigger, menu, toggle } = usePopover(248);
  const move = (e: ReactKeyboardEvent) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step || !menu.current) return;
    e.preventDefault();
    const items = [
      ...menu.current.querySelectorAll<HTMLButtonElement>('button:enabled'),
    ];
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    items[(i + step + items.length) % items.length]?.focus();
  };

  return (
    <>
      <button
        ref={trigger}
        type="button"
        className={`pick ${props.className ?? ''}`}
        aria-label={props.label}
        aria-haspopup="menu"
        aria-expanded={!!at}
        title={props.title}
        disabled={props.disabled}
        onClick={toggle}
      >
        {props.children}
      </button>
      {at && (
        <div
          ref={menu}
          className="ctx-menu pick-menu"
          role="menu"
          aria-label={props.label}
          onKeyDown={move}
          style={at}
        >
          {props.items.map((it, i) =>
            it.kind === 'heading' ? (
              <div key={i} className="pm-heading">
                {it.label}
              </div>
            ) : it.kind === 'divider' ? (
              <div key={i} className="pm-divider" role="separator" />
            ) : it.kind === 'action' ? (
              <button
                key={i}
                role="menuitem"
                onClick={() => {
                  setAt(null);
                  it.onPick();
                }}
              >
                {it.icon && <Icon name={it.icon} size={14} />}
                <span className="mi-label">{it.label}</span>
                <span className="pm-check" />
              </button>
            ) : (
              <button
                key={i}
                role={
                  it.kind === 'radio' ? 'menuitemradio' : 'menuitemcheckbox'
                }
                aria-checked={it.checked}
                disabled={it.disabled}
                onClick={() => {
                  setAt(null);
                  it.onPick();
                }}
              >
                {it.icon && <Icon name={it.icon} size={14} />}
                <span className="mi-label">
                  {it.label}
                  {it.hint && <span className="mi-hint">{it.hint}</span>}
                </span>
                <span className="pm-check">
                  {it.checked && <Icon name="check" size={14} />}
                </span>
              </button>
            ),
          )}
        </div>
      )}
    </>
  );
}
