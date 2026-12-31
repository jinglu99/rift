import {
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import type { MenuEntry, MenuItem } from '../../shared/menu';
import { Icon } from './Icon';
import { ProjectIcon } from './ProjectIcon';

export type { MenuEntry, MenuItem };

// A drawn menu rather than Electron's, so it looks like the rest of the app and e2e can reach it.
export function Menu(props: {
  x: number;
  y: number;
  label: string;
  items: MenuEntry[];
  // Items that open something other than a menu beside this one, by their label.
  cards?: Record<string, (from: DOMRect) => ReactNode>;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    focusFirst(ref.current);
    const down = (e: MouseEvent) => {
      const at = e.target as Element;
      // The button that opened it closes it with its own click.
      const own = '[aria-haspopup="menu"][aria-expanded="true"]';
      if (!ref.current?.contains(at) && !at.closest(own)) close.current();
    };
    // Captured first so Esc only closes the menu, not the settings or the side panel behind it too.
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
      opener?.focus();
    };
    const gone = () => close.current();
    window.addEventListener('mousedown', down, true);
    window.addEventListener('keydown', key, true);
    window.addEventListener('blur', gone);
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', down, true);
      window.removeEventListener('keydown', key, true);
      window.removeEventListener('blur', gone);
      window.removeEventListener('resize', gone);
    };
  }, []);
  return (
    <div ref={ref}>
      <Sheet {...props} />
    </div>
  );
}

const buttons = (el: HTMLElement | null) => [
  ...(el?.querySelectorAll<HTMLButtonElement>(
    ':scope > button:not(:disabled)',
  ) ?? []),
];

function focusFirst(el: HTMLElement | null) {
  buttons(el?.querySelector<HTMLElement>('[role=menu]') ?? null)[0]?.focus();
}

// Sheet is one level of the menu; from is what opened it, to go to its other side when there is no room.
function Sheet(props: {
  x: number;
  y: number;
  from?: DOMRect;
  label: string;
  items: MenuEntry[];
  cards?: Record<string, (from: DOMRect) => ReactNode>;
  onClose: () => void;
  onBack?: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: props.x, top: props.y });
  const [sub, setSub] = useState<{ item: MenuItem; at: DOMRect } | null>(null);
  const opened = useRef<HTMLButtonElement | null>(null);
  const turning = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(turning.current), []);
  useLayoutEffect(() => {
    const r = ref.current?.getBoundingClientRect();
    if (!r) return;
    const over = props.x + r.width > window.innerWidth - 8;
    const left = over && props.from ? props.from.left - r.width - 4 : props.x;
    setPos({
      left: Math.max(8, Math.min(left, window.innerWidth - r.width - 8)),
      top: Math.max(8, Math.min(props.y, window.innerHeight - r.height - 8)),
    });
  }, [props.x, props.y, props.from, props.items.length]);

  const opens = (item: MenuItem) => !!(item.sub ?? props.cards?.[item.label]);
  const open = (item: MenuItem, el: HTMLButtonElement) => {
    opened.current = el;
    setSub({ item, at: el.getBoundingClientRect() });
  };
  // The way into an open submenu crosses the items below the one that opened it, so those wait a moment.
  const hover = (item: MenuItem, el: HTMLButtonElement) => {
    clearTimeout(turning.current);
    const turn = () => (opens(item) ? open(item, el) : setSub(null));
    if (sub && sub.item.label !== item.label)
      turning.current = setTimeout(turn, 250);
    else turn();
  };
  const onKey = (e: ReactKeyboardEvent) => {
    const list = buttons(ref.current);
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    if (at < 0) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const step = e.key === 'ArrowDown' ? 1 : -1;
      list[(at + step + list.length) % list.length]?.focus();
    } else if (e.key === 'ArrowRight' && list[at].ariaHasPopup) {
      e.preventDefault();
      list[at].click();
    } else if (e.key === 'ArrowLeft' && props.onBack) {
      e.preventDefault();
      props.onBack();
    }
  };
  return (
    <>
      <div
        ref={ref}
        className="ctx-menu menu"
        role="menu"
        aria-label={props.label}
        onKeyDown={onKey}
        style={pos}
      >
        {props.items.map((it) =>
          'heading' in it ? (
            <div key={it.heading} className="mi-head">
              {it.heading}
            </div>
          ) : 'note' in it ? (
            <div key={it.note} className="mi-note">
              {it.note}
            </div>
          ) : (
            <button
              key={it.label + (it.path ?? '')}
              role={it.checked === undefined ? 'menuitem' : 'menuitemradio'}
              aria-checked={it.checked}
              aria-haspopup={it.sub ? 'menu' : opens(it) ? 'dialog' : undefined}
              aria-expanded={
                opens(it) ? sub?.item.label === it.label : undefined
              }
              className={
                [it.danger && 'danger', it.apart && 'apart']
                  .filter(Boolean)
                  .join(' ') || undefined
              }
              disabled={it.disabled}
              onMouseEnter={(e) => hover(it, e.currentTarget)}
              onClick={(e) => {
                if (opens(it)) {
                  open(it, e.currentTarget);
                  return;
                }
                props.onClose();
                it.onPick?.();
              }}
            >
              {it.checked === undefined ? (
                it.icon && <Icon name={it.icon} size={14} />
              ) : (
                <span className="mi-check">
                  {it.checked && <Icon name="check" size={14} />}
                </span>
              )}
              {it.project !== undefined && (
                <ProjectIcon name={it.project} size={14} />
              )}
              <span className="mi-label">
                {it.label}
                {it.path && <span className="mi-hint mono">{it.path}</span>}
                {it.hint && <span className="mi-hint">{it.hint}</span>}
              </span>
              {opens(it) && (
                <span className="mi-go">
                  <Icon name="chevron" size={12} />
                </span>
              )}
            </button>
          ),
        )}
      </div>
      {sub && !sub.item.sub && (
        <div onMouseEnter={() => clearTimeout(turning.current)}>
          {props.cards?.[sub.item.label]?.(sub.at)}
        </div>
      )}
      {sub?.item.sub && (
        <SubSheet
          key={sub.item.label}
          at={sub.at}
          item={sub.item}
          onEnter={() => clearTimeout(turning.current)}
          onClose={props.onClose}
          onBack={() => {
            setSub(null);
            opened.current?.focus();
          }}
        />
      )}
    </>
  );
}

function SubSheet(props: {
  at: DOMRect;
  item: MenuItem;
  onEnter: () => void;
  onClose: () => void;
  onBack: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  // Only the keyboard moves into it: under the mouse the item that opened it stays where the pointer is.
  useEffect(() => {
    if (
      !ref.current?.matches(':hover') &&
      document.activeElement?.matches(':focus-visible')
    )
      focusFirst(ref.current);
  }, []);
  return (
    <div ref={ref} onMouseEnter={props.onEnter}>
      <Sheet
        x={props.at.right + 4}
        y={props.at.top - 5}
        from={props.at}
        label={props.item.label}
        items={props.item.sub ?? []}
        onClose={props.onClose}
        onBack={props.onBack}
      />
    </div>
  );
}
