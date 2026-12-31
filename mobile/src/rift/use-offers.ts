import type { Boss } from '@shared/bosses';
import { type Offer, offersOf } from '@shared/projectref';
import { useMemo } from 'react';

import { useTaskStore } from './tasks';

export type Offers = {
  offers: Offer[];
  // The boss, the device it is on, and those its work may be done on.
  whose: { boss: string; home: string; devices?: string[] };
  // The devices that are away, by name.
  away: string[];
};

// useOffers are the projects a message to a boss can be about (decision 0294); nothing without one.
export function useOffers(boss: Boss | undefined): Offers | undefined {
  const {
    categories,
    deviceName,
    deviceOnline: online,
    devices,
    order,
    same,
  } = useTaskStore();
  return useMemo(
    () =>
      boss && {
        offers: offersOf({
          same: same.values(),
          deviceName,
          online,
          own: (id) =>
            devices?.find((d) => d.info.device_id === id)?.mine !== false,
          boss,
          categories,
        }),
        whose: {
          boss: boss.name,
          home: boss.device,
          devices: boss.category?.devices,
        },
        away: order.filter((d) => !online(d)).map(deviceName),
      },
    [boss, categories, deviceName, online, devices, order, same],
  );
}
