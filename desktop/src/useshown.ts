import { type RefObject, useEffect, useRef } from 'react';
import {
  lastReplies,
  look,
  nothingShown,
  readsMatter,
  repliedAt,
  type Shown,
  toTell,
  wasTold,
} from '../../shared/shown';
import type { Block, DeviceTask } from '../../shared/state';
import type { Event } from '../../shared/types';
import { blockEl } from './locate';

// inSight is whether nothing lies over el at a point.
function inSight(el: HTMLElement, x: number, y: number): boolean {
  const at = document.elementFromPoint(x, y);
  return !!at && (el.contains(at) || at.contains(el));
}

// useShown tells the device of a conversation which replies were on this screen as a whole, while the window is the one
// the user is at.
export function useShown(p: {
  task: DeviceTask;
  items: Block[];
  events: Event[];
  feed: RefObject<HTMLElement | null>;
  online: boolean;
}) {
  const { task } = p;
  const kept = useRef(new Map<string, Shown>());
  const now = useRef(p);
  now.current = p;
  const matters = readsMatter(task);
  useEffect(() => {
    if (!matters) return;
    const shown = kept.current.get(task.key) ?? nothingShown();
    kept.current.set(task.key, shown);
    let telling = false;
    const timer = setInterval(() => {
      const { items, events, feed, online } = now.current;
      const el = feed.current;
      if (el && document.hasFocus() && document.visibilityState === 'visible') {
        const view = el.getBoundingClientRect();
        const x = view.left + view.width / 2;
        const boxes = lastReplies(items).flatMap((key) => {
          const r = blockEl(el, key)?.getBoundingClientRect();
          return r && r.height > 0
            ? [{ key, top: r.top - view.top, bottom: r.bottom - view.top }]
            : [];
        });
        // Settings and dialogs lie over it.
        if (view.height > 0 && inSight(el, x, view.top + view.height / 2))
          look(shown, boxes, view.height, (key) => repliedAt(events, key));
      }
      const req = online && !telling ? toTell(shown) : null;
      if (!req) return;
      telling = true;
      void window.rift
        .setSeen(task.device, task.id, req)
        .then((r) => r.ok && wasTold(shown, req))
        .finally(() => (telling = false));
    }, 1_000);
    return () => clearInterval(timer);
  }, [matters, task.device, task.id, task.key]);
}
