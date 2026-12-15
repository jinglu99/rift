import type { Event, WebContents, WebPreferences } from 'electron';
import { externalUrl } from './links';

// The browser panel's own session: its cookies and logins never mix with the Rift window's.
export const browserPartition = 'persist:rift-browser';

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
  prefs.partition = browserPartition;
  params.partition = browserPartition;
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
