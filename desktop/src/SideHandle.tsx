import { type ReactNode, useEffect, useRef, useState } from 'react';
import {
  dragged,
  type SidebarState,
  SIDEBAR,
  sidebarWidth,
} from './sidebarwidth';
import type { Room } from './panels/state';
import {
  clampWidth,
  DEFAULT_WIDTH,
  loadWidth,
  overWidth,
  roomBeside,
  saveWidth,
} from './sidewidth';

export function useWindowWidth(): number {
  const [win, setWin] = useState(window.innerWidth);
  useEffect(() => {
    const onResize = () => setWin(window.innerWidth);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);
  return win;
}

// useSideWidth gives the right-hand panel's width and the drag handle on its left edge, beside a left sidebar this wide.
// With chat, how wide the columns of the conversation are, it also says how much room there is for both.
export function useSideWidth(
  sidebar: number,
  chat = Infinity,
): {
  width: number;
  // For panels that lie over the conversation.
  over: number;
  room: Room;
  // What the sidebar leaves of the window.
  beside: number;
  handle: ReactNode;
} {
  const [saved, setSaved] = useState(() => loadWidth(window.localStorage));
  const win = useWindowWidth();
  const [drag, setDrag] = useState<{ x: number; w: number } | null>(null);
  const latest = useRef(saved);

  const width = clampWidth(saved, win, sidebar);
  const set = (w: number) => {
    latest.current = w;
    setSaved(w);
  };

  const handle = (
    <div
      className={`shandle${drag ? ' on' : ''}`}
      role="separator"
      aria-orientation="vertical"
      aria-label="调整侧栏宽度"
      aria-valuenow={width}
      title="拖动调整宽度，双击恢复默认"
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        setDrag({ x: e.clientX, w: width });
      }}
      onPointerMove={(e) => {
        if (drag)
          set(
            clampWidth(drag.w + drag.x - e.clientX, window.innerWidth, sidebar),
          );
      }}
      onPointerUp={() => {
        if (!drag) return;
        setDrag(null);
        saveWidth(window.localStorage, latest.current);
      }}
      onDoubleClick={() => {
        set(DEFAULT_WIDTH);
        saveWidth(window.localStorage, DEFAULT_WIDTH);
      }}
    />
  );
  return {
    width,
    over: overWidth(saved, win),
    room: roomBeside({ window: win, sidebar, panel: width, chat }),
    beside: win - sidebar,
    handle,
  };
}

// SidebarHandle is the left sidebar's right edge. It sits beside the sidebar, not in it, so that a drag which folds the
// sidebar can go on and unfold it.
export function SidebarHandle(props: {
  state: SidebarState;
  onChange: (s: SidebarState, done: boolean) => void;
}) {
  const { state, onChange } = props;
  const win = useWindowWidth();
  // How the sidebar was when the drag began: folded by it, that is the width it comes back with.
  const [drag, setDrag] = useState<SidebarState | null>(null);
  if (state.folded && !drag) return null;
  const width = sidebarWidth(state, win);
  return (
    <div
      className={`shandle left${drag ? ' on' : ''}`}
      role="separator"
      aria-orientation="vertical"
      aria-label="调整左侧栏宽度"
      aria-valuenow={width}
      title="拖动调整宽度，双击恢复默认"
      style={{ left: width - 3 }}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        setDrag(state);
      }}
      onPointerMove={(e) => {
        if (drag) onChange(dragged(drag, e.clientX), false);
      }}
      onPointerUp={() => {
        if (!drag) return;
        setDrag(null);
        onChange(state, true);
      }}
      onDoubleClick={() =>
        onChange({ width: SIDEBAR.usual, folded: false }, true)
      }
    />
  );
}
