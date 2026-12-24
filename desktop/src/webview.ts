import type { Event, WebContents, WebPreferences } from 'electron';
import { externalUrl } from './links';

// The browser panel's own session: its cookies and logins never mix with the Rift window's.
export const browserPartition = 'persist:rift-browser';

// partitionFor keeps each device's pages apart: localhost:3000 is another site on every one of them.
export const partitionFor = (device: string) =>
  device ? `${browserPartition}-${device}` : browserPartition;

const ours = /^persist:rift-browser(-[A-Za-z0-9_-]{1,64})?$/;

// hardenWebview overrides whatever the renderer asked for, so a web page in the browser panel
// never gets Rift's preload, Node or IPC; false means the webview must not attach.
export function hardenWebview(
  prefs: WebPreferences,
  params: Record<string, string>,
): boolean {
  delete prefs.preload;
  delete params.preload;
  delete params.preloadURL;
  prefs.nodeIntegration = false;
  prefs.nodeIntegrationInSubFrames = false;
  prefs.nodeIntegrationInWorker = false;
  prefs.contextIsolation = true;
  prefs.sandbox = true;
  prefs.webSecurity = true;
  prefs.allowRunningInsecureContent = false;
  const partition = ours.test(params.partition ?? '')
    ? params.partition
    : browserPartition;
  prefs.partition = partition;
  params.partition = partition;
  return externalUrl(params.src) !== null;
}

type Guest = Pick<WebContents, 'loadURL' | 'setWindowOpenHandler'> & {
  on(
    event: 'will-navigate' | 'will-redirect',
    listener: (e: Pick<Event, 'preventDefault'> & { url: string }) => void,
  ): unknown;
};

// guardGuest keeps a panel page on http(s) and opens its new windows in the same panel.
export function guardGuest(wc: Guest): void {
  const stay = (e: Pick<Event, 'preventDefault'> & { url: string }) => {
    if (!externalUrl(e.url)) e.preventDefault();
  };
  wc.on('will-navigate', stay);
  wc.on('will-redirect', stay);
  wc.setWindowOpenHandler(({ url }) => {
    const u = externalUrl(url);
    if (u) void wc.loadURL(u).catch(() => {});
    return { action: 'deny' };
  });
}
