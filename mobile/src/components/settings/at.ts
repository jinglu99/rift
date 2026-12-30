import type { SettingsAt } from '@shared/settingsnav';
import type { Href } from 'expo-router';

import { deviceHref } from '@/rift/routes';

// The pages one of the settings leads to, by what they belong to in the list.
export const under: Record<string, string> = {
  project: 'projects',
  'project-rules': 'projects',
  provider: 'providers',
  proxy: 'providers',
  'memory-in': 'memory',
  'boss-models': 'bosses',
};

export function projectHref(device: string, path: string): Href {
  return { pathname: '/settings/project', params: { device, path } } as Href;
}

export function rulesHref(device: string, path: string): Href {
  return {
    pathname: '/settings/project-rules',
    params: { device, path },
  } as Href;
}

export function settingsHref(at: SettingsAt): Href {
  if ('project' in at) return projectHref(at.project.device, at.project.path);
  if ('device' in at) return deviceHref(at.device);
  if ('provider' in at)
    return {
      pathname: '/settings/provider',
      params: { id: at.provider },
    } as Href;
  if ('setup' in at)
    return { pathname: '/settings/providers', params: at.setup } as Href;
  if (at.cat === 'memory' && 'on' in at) {
    const { on, scope, memory, legacy, plan } = at;
    const inside = !!scope || !!legacy || !!plan;
    return {
      pathname: inside ? '/settings/memory-in' : '/settings/memory',
      params: {
        on,
        ...(scope ? { scope } : {}),
        ...(memory ? { memory } : {}),
        ...(legacy ? { legacy: '1' } : {}),
        ...(plan ? { plan: '1' } : {}),
      },
    } as Href;
  }
  if ('boss' in at)
    return {
      pathname: '/settings/boss-models',
      params: { boss: at.boss },
    } as Href;
  if ('agent' in at)
    return {
      pathname: '/settings/agents',
      params: { agent: at.agent, ...(at.host ? { device: at.host } : {}) },
    } as Href;
  return (at.cat === 'devices' ? '/devices' : `/settings/${at.cat}`) as Href;
}
