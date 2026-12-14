import {
  app,
  BrowserWindow,
  clipboard,
  dialog,
  ipcMain,
  type WebContents,
} from 'electron';
import path from 'node:path';
import started from 'electron-squirrel-startup';
import { riftdRequest } from './riftd';
import { EventStream } from './stream';
import type {
  CreateTaskRequest,
  PermissionDecisionRequest,
  PermissionMode,
  SendMessageRequest,
} from './types';

if (started) {
  app.quit();
}

const createWindow = () => {
  const mainWindow = new BrowserWindow({
    width: 1280,
    height: 800,
    titleBarStyle: 'hiddenInset',
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
    },
  });

  if (MAIN_WINDOW_VITE_DEV_SERVER_URL) {
    mainWindow.loadURL(MAIN_WINDOW_VITE_DEV_SERVER_URL);
  } else {
    mainWindow.loadFile(
      path.join(__dirname, `../renderer/${MAIN_WINDOW_VITE_NAME}/index.html`),
    );
  }
};

const task = (id: string) => `/v1/tasks/${encodeURIComponent(id)}`;

let target: WebContents | null = null;
const stream = new EventStream({
  onNotice: (n) => target?.send('rift:notice', n),
  onConnection: (c) => target?.send('rift:connection', c),
});

app.whenReady().then(() => {
  ipcMain.handle('riftd:info', () => riftdRequest('GET', '/v1/info'));
  ipcMain.handle('riftd:workdirs', () => riftdRequest('GET', '/v1/workdirs'));
  ipcMain.handle('riftd:devices', () => riftdRequest('GET', '/v1/devices'));
  ipcMain.handle('riftd:join-command', () =>
    riftdRequest('POST', '/v1/devices/join-command'),
  );
  ipcMain.handle('rift:copy', (_e, text: string) => {
    clipboard.writeText(String(text));
  });
  ipcMain.handle('riftd:add-workdir', async (e) => {
    const win = BrowserWindow.fromWebContents(e.sender);
    const opts = {
      properties: ['openDirectory' as const, 'createDirectory' as const],
    };
    const r = win
      ? await dialog.showOpenDialog(win, opts)
      : await dialog.showOpenDialog(opts);
    if (r.canceled || r.filePaths.length === 0) return null;
    return riftdRequest('POST', '/v1/workdirs', { path: r.filePaths[0] });
  });
  ipcMain.handle('riftd:create-task', (_e, req: CreateTaskRequest) =>
    riftdRequest('POST', '/v1/tasks', req),
  );
  ipcMain.handle('riftd:send', (_e, id: string, req: SendMessageRequest) =>
    riftdRequest('POST', `${task(id)}/messages`, req),
  );
  ipcMain.handle(
    'riftd:respond',
    (_e, id: string, rid: string, req: PermissionDecisionRequest) =>
      riftdRequest(
        'POST',
        `${task(id)}/permissions/${encodeURIComponent(rid)}`,
        req,
      ),
  );
  ipcMain.handle('riftd:interrupt', (_e, id: string) =>
    riftdRequest('POST', `${task(id)}/interrupt`),
  );
  ipcMain.handle(
    'riftd:permission-mode',
    (_e, id: string, mode: PermissionMode) =>
      riftdRequest('PUT', `${task(id)}/permission_mode`, {
        permission_mode: mode,
      }),
  );
  ipcMain.handle('riftd:subscribe', (e) => {
    target = e.sender;
    e.sender.once('destroyed', () => {
      if (target === e.sender) {
        target = null;
        stream.stop();
      }
    });
    stream.start();
  });
  createWindow();

  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) {
      createWindow();
    }
  });
});

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') {
    app.quit();
  }
});
