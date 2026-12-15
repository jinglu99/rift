import { type ReactNode, useEffect, useRef, useState } from 'react';
import { clampWidth, DEFAULT_WIDTH, loadWidth, saveWidth } from './sidewidth';

// useSideWidth gives the right-hand panel's width and the drag handle on its left edge.
export function useSideWidth(): { width: number; handle: ReactNode } {
  const [saved, setSaved] = useState(() => loadWidth(window.localStorage));
  const [win, setWin] = useState(window.innerWidth);
  const [drag, setDrag] = useState<{ x: number; w: number } | null>(null);
  const latest = useRef(saved);

  useEffect(() => {
    const onResize = () => setWin(window.innerWidth);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  const width = clampWidth(saved, win);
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
          set(clampWidth(drag.w + drag.x - e.clientX, window.innerWidth));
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
  return { width, handle };
}
