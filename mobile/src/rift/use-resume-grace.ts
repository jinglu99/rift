import type { Device } from '@shared/types';
import { useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';

// Right after the app returns to the foreground the phone's tailnet is still reconnecting, so
// devices that were online when it left are kept online for this long instead of flashing offline.
export const resumeGraceMs = 5_000;

export function useResumeGrace(devices: Device[] | null): Device[] | null {
  const latest = useRef(devices);
  latest.current = devices;
  const away = useRef<Set<string>>(new Set());
  const [grace, setGrace] = useState<Set<string>>(new Set());

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | null = null;
    const sub = AppState.addEventListener('change', (a) => {
      if (a === 'background') {
        away.current = new Set(
          (latest.current ?? [])
            .filter((d) => d.online)
            .map((d) => d.info.device_id),
        );
      } else if (a === 'active') {
        if (timer) clearTimeout(timer);
        setGrace(away.current);
        timer = setTimeout(() => setGrace(new Set()), resumeGraceMs);
      }
    });
    return () => {
      sub.remove();
      if (timer) clearTimeout(timer);
    };
  }, []);

  return useMemo(
    () =>
      devices && grace.size
        ? devices.map((d) =>
            !d.online && grace.has(d.info.device_id)
              ? { ...d, online: true }
              : d,
          )
        : devices,
    [devices, grace],
  );
}
