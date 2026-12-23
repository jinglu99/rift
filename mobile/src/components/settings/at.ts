import type { SettingsAt } from '@shared/settingsnav';
import type { Href } from 'expo-router';

import { deviceHref } from '@/rift/routes';

// The pages one of the settings leads to, by what they belong to in the list.
export const under: Record<string, string> = {
  project: 'projects',
  provider: 'providers',
};

export function projectHref(device: string, path: string): Href {
  return { pathname: '/settings/project', params: { device, path } } as Href;
}

export function settingsHref(at: SettingsAt): Href {
  if ('project' in at) return projectHref(at.project.device, at.project.path);
  if ('device' in at) return deviceHref(at.device);
  if ('provider' in at)
    return {
      pathname: '/settings/provider',
      params: { id: at.provider },
    } as Href;
  if ('agent' in at)
    return {
      pathname: '/settings/agents',
      params: { agent: at.agent, ...(at.host ? { device: at.host } : {}) },
    } as Href;
  return (at.cat === 'devices' ? '/devices' : `/settings/${at.cat}`) as Href;
}
