import {
  lastReplies,
  look,
  nothingShown,
  readsMatter,
  repliedAt,
  toTell,
  wasTold,
} from '@shared/shown';
import type { Block, DeviceTask } from '@shared/state';
import type { Event } from '@shared/types';
import { useCallback, useEffect, useRef } from 'react';

import { covers } from '@/components/sheet';
import type { useFollow } from '@/components/use-follow';
import { useRiftClient } from '@/rift/context';

const Boxes = Map<string, { y: number; height: number }>;

// useShown tells the device of a conversation which replies were on this screen as a whole, while its page is the one
// the user is at.
export function useShown(p: {
  task: DeviceTask | undefined;
  items: Block[];
  events: Event[] | undefined;
  view: ReturnType<typeof useFollow>['view'];
  looking: boolean;
  online: boolean;
}) {
  const client = useRiftClient();
  const { task } = p;
  const now = useRef(p);
  now.current = p;
  const kept = useRef({ of: '', shown: nothingShown(), boxes: new Boxes() });
  const place = useCallback(
    (key: string, y: number, height: number) =>
      void kept.current.boxes.set(key, { y, height }),
    [],
  );
  const matters = !!task && readsMatter(task);
  const [device, id] = [task?.device ?? '', task?.id ?? ''];
  useEffect(() => {
    if (!matters || !client) return;
    const of = `${device}/${id}`;
    if (kept.current.of !== of)
      Object.assign(kept.current, { of, shown: nothingShown() });
    const { shown, boxes } = kept.current;
    let telling = false;
    const timer = setInterval(() => {
      const { items, events, view, looking, online } = now.current;
      // A sheet or a picture lies over it.
      if (looking && covers.open === 0) {
        const { top, bottom } = view();
        look(
          shown,
          lastReplies(items).flatMap((key) => {
            const b = boxes.get(key);
            return b && b.height > 0
              ? [{ key, top: b.y - top, bottom: b.y + b.height - top }]
              : [];
          }),
          bottom - top,
          (key) => repliedAt(events ?? [], key),
        );
      }
      const req = online && !telling ? toTell(shown) : null;
      if (!req) return;
      telling = true;
      void client
        .setSeen(device, id, req)
        .then(
          () => wasTold(shown, req),
          () => {},
        )
        .finally(() => (telling = false));
    }, 1000);
    return () => clearInterval(timer);
  }, [matters, client, device, id]);
  return place;
}
