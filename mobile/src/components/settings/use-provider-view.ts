import { providerReader, serverViews } from '@shared/providers';
import { routes } from '@shared/routes';
import type {
  ProvidersResponse,
  ProvidersView,
  ProviderView,
} from '@shared/types';

import { useTaskStore } from '@/rift/tasks';
import { useRead } from '@/rift/use-ask';

// useProviderView is the account's model providers as one of its computers or servers sees them, which is also asked to
// change them (decision 0110). With none online there is only what rift-server keeps, and nothing can be changed.
export function useProviderView() {
  const { devices } = useTaskStore();
  const kept = useRead<ProvidersResponse>(routes.server('GET', 'providers'));
  const settled = !!kept.data || !!kept.error;
  const through = settled
    ? providerReader(
        devices ?? [],
        (kept.data?.providers ?? []).map((p) => p.home_device_id),
      )
    : null;
  const seen = useRead<ProvidersView>(
    through ? routes.providers(through) : null,
  );
  const offline = devices !== null && settled && !through;
  const list: ProviderView[] | undefined =
    seen.data?.providers ??
    (offline && kept.data ? serverViews(kept.data) : undefined);
  return {
    list,
    through: through ?? '',
    offline,
    synced: seen.data?.synced ?? true,
    error: through ? seen.error : offline ? kept.error : '',
    reload: async () => {
      await kept.reload();
      await seen.reload();
    },
    replace: (v: ProviderView) =>
      seen.data &&
      seen.set({
        ...seen.data,
        providers: seen.data.providers.map((x) =>
          x.provider.id === v.provider.id ? v : x,
        ),
      }),
  };
}
