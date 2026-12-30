import {
  type ReactNode,
  type RefObject,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { splitPanel } from '../../../shared/bosspanel';
import { loadSplit, saveSplit } from '../bosssplit';

// As bosspanel.css has them.
const HEAD = 40;
const TASK = 52;
const TALK = 34;
const MORE = 32;
const FOOT = 8;

// What a press of an arrow key moves the line by, and what is no more than an unsteady click.
const STEP = 24;
const STILL = 3;

// useSplit divides the page beside a boss between its work and this many talks, and has the line between them.
export function useSplit(talks: number): {
  page: RefObject<HTMLDivElement | null>;
  // Around all of the work.
  list: RefObject<HTMLDivElement | null>;
  // What the page is besides a page.
  how: '' | ' split' | ' whole';
  // How high the part with the work is; without it, as high as it comes.
  tasks?: number;
  fits?: number;
  handle: ReactNode;
} {
  const page = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<{ room: number; tasks: number }>();
  const [at, setAt] = useState(() =>
    typeof window === 'undefined' ? null : loadSplit(window.localStorage),
  );
  const [drag, setDrag] = useState<{ y: number; from: number } | null>(null);
  const moved = useRef<number | null>(null);

  useLayoutEffect(() => {
    const measure = () => {
      const room = page.current!.clientHeight;
      // Rounded up: a part of a pixel too little would have it scroll.
      const tasks =
        HEAD + Math.ceil(list.current!.getBoundingClientRect().height);
      if (room > 0)
        setSize((s) =>
          s?.room === room && s.tasks === tasks ? s : { room, tasks },
        );
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(page.current!);
    ro.observe(list.current!);
    return () => ro.disconnect();
  }, []);

  const none = { page, list, handle: null };
  // Without a talk there is nothing to divide.
  if (!size || !talks) return { ...none, how: '' };
  const { room } = size;
  const divide = (at: number | null) =>
    splitPanel(
      {
        ...size,
        least: HEAD + 2 * TASK,
        talks,
        talk: TALK,
        more: MORE,
        frame: HEAD + FOOT,
      },
      at,
    );
  const split = divide(at);
  if (!split) return { ...none, how: ' whole' };

  // Where the line comes to be is what is kept, not where the pointer went.
  const move = (to: number) => {
    const next = divide(to / room)!.tasks / room;
    setAt(next);
    return next;
  };
  const keep = (at: number | null) => {
    setAt(at);
    saveSplit(window.localStorage, at);
  };
  const end = () => {
    setDrag(null);
    if (moved.current !== null) keep(moved.current);
    moved.current = null;
  };
  const percent = (h: number) => Math.round((h / room) * 100);
  return {
    page,
    list,
    how: ' split',
    tasks: split.tasks,
    fits: split.fits,
    handle: (
      <div
        className={`rp-split${drag ? ' on' : ''}`}
        role="separator"
        tabIndex={0}
        aria-orientation="horizontal"
        aria-label="调整任务和单独聊的高度"
        aria-valuemin={percent(split.min)}
        aria-valuemax={percent(split.max)}
        aria-valuenow={percent(split.tasks)}
        aria-valuetext={`任务占 ${percent(split.tasks)}%`}
        title="拖动调整高度，双击恢复自动"
        onPointerDown={(e) => {
          if (e.button !== 0) return;
          e.preventDefault();
          e.currentTarget.setPointerCapture(e.pointerId);
          setDrag({ y: e.clientY, from: split.tasks });
        }}
        onPointerMove={(e) => {
          if (!drag) return;
          const by = e.clientY - drag.y;
          if (moved.current === null && Math.abs(by) < STILL) return;
          moved.current = move(drag.from + by);
        }}
        onPointerUp={end}
        onPointerCancel={end}
        onDoubleClick={() => keep(null)}
        onKeyDown={(e) => {
          const by = { ArrowUp: -STEP, ArrowDown: STEP }[e.key];
          if (!by && e.key !== 'Enter') return;
          e.preventDefault();
          keep(by ? move(split.tasks + by) : null);
        }}
      />
    ),
  };
}
