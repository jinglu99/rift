import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '../index.css';
import '../app.css';
import { App } from '../App';
import { startAppearance } from '../appearance';
import { browserNotifier, type NotificationCtor, pickFiles } from './browser';
import type { BrowserSocket } from '../../../shared/socket';
import { createWebRift } from './webrift';

declare const __RIFT_VERSION__: string;

window.rift = createWebRift({
  fetch: (url, init) => window.fetch(url, init),
  socket: (url) => new WebSocket(url) as unknown as BrowserSocket,
  origin: window.location,
  version: __RIFT_VERSION__,
  open: (url) => void window.open(url, '_blank', 'noopener,noreferrer'),
  copy: (text) => navigator.clipboard.writeText(text),
  pickFiles: () => pickFiles(document),
  notifier: browserNotifier(
    window.Notification as unknown as NotificationCtor,
    () => window.focus(),
  ),
  setTimeout: (f, ms) => window.setTimeout(f, ms),
  clearTimeout: (t) => window.clearTimeout(t as number),
});

const onAppearance = startAppearance();

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App onAppearance={onAppearance} />
  </StrictMode>,
);
