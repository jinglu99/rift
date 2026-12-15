import {
  app,
  BrowserWindow,
  clipboard,
  dialog,
  ipcMain,
  Notification,
  session,
  shell,
  type WebContents,
} from 'electron';
import fs from 'node:fs';
import path from 'node:path';
import started from 'electron-squirrel-startup';
import WebSocket from 'ws';
import {
  decodeAttachmentPreview,
  MAX_ATTACHMENTS,
  type UploadedAttachment,
  validateFileInput,
} from './attachments';
import {
  defaultSocketPath,
  riftdDownload,
  riftdRequest,
  riftdUpload,
} from './riftd';
import { type Socket, TerminalClient } from './terminal';
import { externalUrl } from './links';
import { browserPartition, guardGuest, hardenWebview } from './webview';
import { loginBody, serverPath } from './server-routes';
import { devicePath, StreamHub } from './hub';
import {
  checkNote,
  electronNotifier,
  fileNotifier,
  type Notifier,
} from './notifier';
import { ensureService, type ServiceState, systemDeps } from './service';
import type {
  AttachmentRef,
  CreateTaskRequest,
  Info,
  LocalLoginRequest,
  PermissionDecisionRequest,
  PermissionMode,
  Project,
  ProviderDeviceRoute,
  SaveProviderRequest,
  SendMessageRequest,
  UpdateProjectRequest,
} from '../../shared/types';

if (started) {
  app.quit();
}

const createWindow = () => {
  const mainWindow = new BrowserWindow({
    width: 1280,
    height: 800,
    minWidth: 720,
    minHeight: 500,
    titleBarStyle: 'hiddenInset',
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      // Only for the browser panel; every guest is locked down in will-attach-webview (decision 0057).
      webviewTag: true,
    },
  });
  mainWindow.webContents.on('will-attach-webview', (e, prefs, params) => {
    if (!hardenWebview(prefs, params)) e.preventDefault();
  });

  if (MAIN_WINDOW_VITE_DEV_SERVER_URL) {
    mainWindow.loadURL(MAIN_WINDOW_VITE_DEV_SERVER_URL);
  } else {
    mainWindow.loadFile(
      path.join(__dirname, `../renderer/${MAIN_WINDOW_VITE_NAME}/index.html`),
    );
  }
};

const provider = (id: string) =>
  `/v1/providers/${encodeURIComponent(String(id ?? ''))}`;

const task = (device: string, id: string) =>
  devicePath(device, `/v1/tasks/${encodeURIComponent(id)}`);

// Open terminal panels by renderer-chosen handle; closing a window only detaches them (decision 0058).
const terminals = new Map<
  string,
  { client: TerminalClient; sender: WebContents }
>();
const watchedSenders = new WeakSet<WebContents>();
const detachTerminal = (handle: string) => {
  terminals.get(handle)?.client.detach();
  terminals.delete(handle);
};
const size = (v: unknown, fallback: number) => {
  const n = Math.floor(Number(v));
  return n >= 1 && n <= 1000 ? n : fallback;
};

let target: WebContents | null = null;
const stream = new StreamHub({
  onNotice: (n) => target?.send('rift:notice', n),
  onConnection: (c) => target?.send('rift:connection', c),
});

// RIFT_NOTIFY_LOG swaps real notifications for a log e2e can read.
const notifier: Notifier = process.env.RIFT_NOTIFY_LOG
  ? fileNotifier(process.env.RIFT_NOTIFY_LOG)
  : electronNotifier((o) => new Notification(o));

// Started once per launch and on retry; closing windows or quitting never stops riftd (decision 0029).
let service: ServiceState = { state: 'starting' };
let ensuring: Promise<void> | null = null;
const startService = () => {
  ensuring ??= ensureService(
    systemDeps({
      bundled: app.isPackaged
        ? path.join(process.resourcesPath, 'riftd')
        : null,
      appVersion: app.getVersion(),
      info: () => riftdRequest<Info>('GET', '/v1/info'),
    }),
  )
    .then((s) => {
      service = s;
    })
    .finally(() => {
      ensuring = null;
    });
  service = { state: 'starting' };
  return ensuring;
};

app.on('web-contents-created', (_e, wc) => {
  if (wc.getType() === 'webview') guardGuest(wc);
});

app.whenReady().then(() => {
  const browser = session.fromPartition(browserPartition);
  browser.setPermissionRequestHandler((_wc, _p, done) => done(false));
  browser.setPermissionCheckHandler(() => false);
  void startService();
  ipcMain.handle('rift:service', async () => {
    await ensuring;
    return service;
  });
  ipcMain.handle('rift:service-retry', async () => {
    await startService();
    return service;
  });
  ipcMain.handle('riftd:info', () => riftdRequest('GET', '/v1/info'));
  ipcMain.handle('riftd:account', () => riftdRequest('GET', '/v1/account'));
  // The request carries a password: it goes straight to riftd and is never logged or kept here.
  ipcMain.handle('riftd:login', (_e, req: LocalLoginRequest) =>
    riftdRequest('POST', '/v1/login', loginBody(req)),
  );
  ipcMain.handle('riftd:logout', () => riftdRequest('POST', '/v1/logout'));
  ipcMain.handle('riftd:set-direct', (_e, tryDirect: unknown) =>
    riftdRequest('PUT', '/v1/account/direct', {
      try_direct: Boolean(tryDirect),
    }),
  );
  ipcMain.handle(
    'riftd:server',
    (_e, method: unknown, rest: unknown, body?: unknown) => {
      const p = serverPath(method, rest);
      if (!p) return { ok: false, status: 400, error: '不支持的操作' } as const;
      return riftdRequest(String(method), p, body);
    },
  );
  ipcMain.handle('riftd:devices', () => riftdRequest('GET', '/v1/devices'));
  ipcMain.handle('rift:app-version', () => app.getVersion());
  ipcMain.handle('rift:copy', (_e, text: string) => {
    clipboard.writeText(String(text));
  });
  // Checked again here: the renderer shows agent output, which must not open files or run schemes.
  ipcMain.handle('rift:open-external', async (_e, url: unknown) => {
    const u = externalUrl(url);
    if (u) await shell.openExternal(u);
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
  ipcMain.handle('riftd:remove-workdir', (_e, dir: string) =>
    riftdRequest('DELETE', '/v1/workdirs', { path: String(dir ?? '') }),
  );
  ipcMain.handle('riftd:projects', (_e, device: string) =>
    riftdRequest('GET', devicePath(String(device ?? ''), '/v1/projects')),
  );
  ipcMain.handle(
    'riftd:update-project',
    (_e, device: string, req: UpdateProjectRequest) =>
      riftdRequest('PUT', devicePath(String(device ?? ''), '/v1/projects'), {
        path: String(req?.path ?? ''),
        name: String(req?.name ?? ''),
        init_script: String(req?.init_script ?? ''),
      }),
  );
  // Only paths riftd lists as this device's projects, so the renderer cannot point Finder anywhere.
  ipcMain.handle('rift:show-in-folder', async (_e, dir: unknown) => {
    const r = await riftdRequest<Project[]>('GET', '/v1/projects');
    if (r.ok && r.data.some((p) => p.path === dir))
      shell.showItemInFolder(String(dir));
  });
  ipcMain.handle('riftd:providers', (_e, device: string) =>
    riftdRequest('GET', devicePath(String(device ?? ''), '/v1/providers')),
  );
  // Edits stay on the local socket: a request may carry a key, and riftd keeps keys on this device only.
  ipcMain.handle('riftd:create-provider', (_e, req: SaveProviderRequest) =>
    riftdRequest('POST', '/v1/providers', req),
  );
  ipcMain.handle(
    'riftd:update-provider',
    (_e, id: string, req: SaveProviderRequest) =>
      riftdRequest('PUT', provider(id), req),
  );
  ipcMain.handle('riftd:delete-provider', (_e, id: string, revision: number) =>
    riftdRequest(
      'DELETE',
      `${provider(id)}?revision=${Math.trunc(Number(revision) || 0)}`,
    ),
  );
  ipcMain.handle(
    'riftd:provider-route',
    (_e, id: string, route: ProviderDeviceRoute) =>
      riftdRequest('PUT', `${provider(id)}/route`, route),
  );
  ipcMain.handle(
    'riftd:create-task',
    (_e, device: string, req: CreateTaskRequest) =>
      riftdRequest('POST', devicePath(device, '/v1/tasks'), req),
  );
  ipcMain.handle(
    'riftd:send',
    (_e, device: string, id: string, req: SendMessageRequest) =>
      riftdRequest('POST', `${task(device, id)}/messages`, req),
  );
  const attachmentUploadPath = (device: string, id: string) =>
    id
      ? `${task(String(device ?? ''), String(id))}/attachments`
      : devicePath(String(device ?? ''), '/v1/attachments');
  ipcMain.handle(
    'riftd:pick-attachments',
    async (e, device: string, id: string, maxCount: number) => {
      const win = BrowserWindow.fromWebContents(e.sender);
      const opts = {
        properties: ['openFile' as const, 'multiSelections' as const],
      };
      const picked = win
        ? await dialog.showOpenDialog(win, opts)
        : await dialog.showOpenDialog(opts);
      if (picked.canceled || picked.filePaths.length === 0) return null;
      const limit = Math.max(
        0,
        Math.min(MAX_ATTACHMENTS, Math.floor(Number(maxCount) || 0)),
      );
      const uploaded: UploadedAttachment[] = [];
      const errors: string[] = [];
      if (limit <= 0) {
        errors.push(`单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件`);
        return { uploaded, errors };
      }
      const chosen = picked.filePaths.slice(0, limit);
      if (picked.filePaths.length > limit) {
        errors.push(
          `单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件，已忽略超出部分`,
        );
      }
      const uploadPath = attachmentUploadPath(device, id);
      for (const filePath of chosen) {
        const name = path.basename(filePath);
        let st: fs.Stats;
        try {
          st = await fs.promises.stat(filePath);
        } catch {
          errors.push(`读不到文件：${name}`);
          continue;
        }
        if (!st.isFile()) {
          errors.push(`不能上传文件夹或特殊文件：${name}`);
          continue;
        }
        const bad = validateFileInput(name, st.size);
        if (bad) {
          errors.push(bad);
          continue;
        }
        let data: Buffer;
        try {
          data = await fs.promises.readFile(filePath);
        } catch {
          errors.push(`读不到文件：${name}`);
          continue;
        }
        const r = await riftdUpload<AttachmentRef>(uploadPath, {
          name,
          data,
        });
        if (!r.ok) {
          errors.push(
            r.status === 404
              ? '目标设备的 riftd 版本过旧，不支持附件'
              : `${name}：${r.error}`,
          );
          continue;
        }
        const preview =
          r.data.kind === 'image'
            ? `data:${r.data.mime};base64,${data.toString('base64')}`
            : undefined;
        uploaded.push({ ref: r.data, preview });
      }
      return { uploaded, errors };
    },
  );
  ipcMain.handle(
    'riftd:upload-attachment',
    async (
      _e,
      device: string,
      id: string,
      file: { name: string; mime: string; data: Uint8Array },
    ) => {
      const name = String(file?.name ?? 'attachment');
      const mime = String(file?.mime ?? '');
      const buf = Buffer.from(file?.data ?? new Uint8Array());
      const bad = validateFileInput(name, buf.byteLength, mime);
      if (bad) return { ok: false, status: 400, error: bad } as const;
      const r = await riftdUpload<AttachmentRef>(
        attachmentUploadPath(device, id),
        { name, mime: mime || undefined, data: buf },
      );
      if (!r.ok && r.status === 404) {
        return {
          ...r,
          error: '目标设备的 riftd 版本过旧，不支持附件',
        };
      }
      return r;
    },
  );
  ipcMain.handle(
    'riftd:read-attachment',
    async (_e, device: string, id: string, aid: string, name: string) => {
      const r = await riftdDownload(
        `${task(String(device ?? ''), String(id))}/attachments/${encodeURIComponent(String(aid ?? ''))}`,
      );
      if (!r.ok) return r;
      return {
        ok: true as const,
        status: r.status,
        data: decodeAttachmentPreview(
          String(name ?? ''),
          r.data.mime,
          r.data.data,
        ),
      };
    },
  );
  ipcMain.handle(
    'riftd:respond',
    (
      _e,
      device: string,
      id: string,
      rid: string,
      req: PermissionDecisionRequest,
    ) =>
      riftdRequest(
        'POST',
        `${task(device, id)}/permissions/${encodeURIComponent(rid)}`,
        req,
      ),
  );
  ipcMain.handle('riftd:interrupt', (_e, device: string, id: string) =>
    riftdRequest('POST', `${task(device, id)}/interrupt`),
  );
  const queued = (device: string, id: string, qid: string) =>
    `${task(device, id)}/queue/${encodeURIComponent(qid)}`;
  ipcMain.handle(
    'riftd:queue-edit',
    (_e, device: string, id: string, qid: string, text: string) =>
      riftdRequest('PUT', queued(device, id, qid), { text }),
  );
  ipcMain.handle(
    'riftd:queue-withdraw',
    (_e, device: string, id: string, qid: string) =>
      riftdRequest('DELETE', queued(device, id, qid)),
  );
  ipcMain.handle(
    'riftd:queue-steer',
    (_e, device: string, id: string, qid: string) =>
      riftdRequest('POST', `${queued(device, id, qid)}/steer`),
  );
  ipcMain.handle('riftd:queue-resume', (_e, device: string, id: string) =>
    riftdRequest('POST', `${task(device, id)}/queue/resume`),
  );
  ipcMain.handle(
    'riftd:step',
    (_e, device: string, id: string, toolUseId: string, action: string) =>
      riftdRequest(
        'POST',
        `${task(device, id)}/steps/${encodeURIComponent(toolUseId)}/${action === 'background' ? 'background' : 'stop'}`,
      ),
  );
  ipcMain.handle('riftd:retry-init-script', (_e, device: string, id: string) =>
    riftdRequest('POST', `${task(device, id)}/init-script/retry`),
  );
  ipcMain.handle(
    'riftd:step-output',
    (_e, device: string, id: string, toolUseId: string) =>
      riftdRequest(
        'GET',
        `${task(device, id)}/steps/${encodeURIComponent(toolUseId)}/output`,
      ),
  );
  ipcMain.handle('riftd:files', (_e, device: string, id: string, rel: string) =>
    riftdRequest(
      'GET',
      `${task(device, id)}/files?path=${encodeURIComponent(String(rel ?? ''))}`,
    ),
  );
  ipcMain.handle('riftd:file', (_e, device: string, id: string, rel: string) =>
    riftdRequest(
      'GET',
      `${task(device, id)}/files/content?path=${encodeURIComponent(String(rel ?? ''))}`,
    ),
  );
  ipcMain.handle('riftd:side-questions', (_e, device: string, id: string) =>
    riftdRequest('GET', `${task(device, id)}/side-questions`),
  );
  ipcMain.handle(
    'riftd:side-ask',
    (_e, device: string, id: string, question: string) =>
      riftdRequest('POST', `${task(device, id)}/side-questions`, {
        question: String(question ?? ''),
      }),
  );
  ipcMain.handle(
    'riftd:permission-mode',
    (_e, device: string, id: string, mode: PermissionMode) =>
      riftdRequest('PUT', `${task(device, id)}/permission_mode`, {
        permission_mode: mode,
      }),
  );
  ipcMain.handle(
    'riftd:plan',
    (_e, device: string, id: string, plan: boolean) =>
      riftdRequest('POST', `${task(device, id)}/plan`, { plan: plan === true }),
  );
  ipcMain.handle(
    'riftd:title',
    (_e, device: string, id: string, title: string) =>
      riftdRequest('PUT', `${task(device, id)}/title`, { title }),
  );
  ipcMain.handle(
    'riftd:model',
    (_e, device: string, id: string, model: string) =>
      riftdRequest('PUT', `${task(device, id)}/model`, {
        model: String(model ?? ''),
      }),
  );
  ipcMain.handle(
    'riftd:archive',
    (_e, device: string, id: string, archived: boolean) =>
      // The app asks before archiving a chat, so it always confirms deleting the chat's folder.
      archived === true
        ? riftdRequest('POST', `${task(device, id)}/archive`, {
            delete_chat_folder: true,
          })
        : riftdRequest('POST', `${task(device, id)}/unarchive`),
  );
  ipcMain.handle(
    'riftd:archive-project',
    (_e, device: string, workdir: string) =>
      riftdRequest(
        'POST',
        devicePath(String(device ?? ''), '/v1/tasks/archive'),
        { workdir: String(workdir ?? '') },
      ),
  );
  ipcMain.handle(
    'riftd:commands',
    (_e, device: string, agent: string, workdir: string) =>
      riftdRequest(
        'GET',
        devicePath(
          String(device ?? ''),
          `/v1/commands?${new URLSearchParams({ agent: String(agent), workdir: String(workdir) })}`,
        ),
      ),
  );
  ipcMain.handle('rift:notify', (e, v: unknown) => {
    const note = checkNote(v);
    if (!note) return;
    const sender = e.sender;
    notifier(note, () => {
      if (sender.isDestroyed()) return;
      const win = BrowserWindow.fromWebContents(sender);
      if (win?.isMinimized()) win.restore();
      win?.show();
      win?.focus();
      sender.send('rift:open-task', note.key);
    });
  });
  ipcMain.handle(
    'riftd:search',
    (_e, device: string, q: string, workdir?: string) => {
      const params = new URLSearchParams({ q: String(q) });
      if (workdir) params.set('workdir', String(workdir));
      return riftdRequest(
        'GET',
        devicePath(String(device ?? ''), `/v1/tasks/search?${params}`),
      );
    },
  );
  ipcMain.handle(
    'rift:terminal-open',
    (
      e,
      handle: string,
      device: string,
      id: string,
      cols: number,
      rows: number,
      session: string,
    ) => {
      const key = String(handle);
      detachTerminal(key);
      const sender = e.sender;
      if (!watchedSenders.has(sender)) {
        watchedSenders.add(sender);
        sender.once('destroyed', () => {
          for (const [k, t] of terminals)
            if (t.sender === sender) detachTerminal(k);
        });
      }
      const client = new TerminalClient(
        `${task(String(device ?? ''), String(id))}/terminal`,
        String(session ?? ''),
        size(cols, 80),
        size(rows, 24),
        {
          connect: (p) =>
            new WebSocket(
              `ws+unix://${defaultSocketPath()}:${p}`,
            ) as unknown as Socket,
          onEvent: (ev) => {
            if (!sender.isDestroyed())
              sender.send('rift:terminal-event', key, ev);
          },
          setTimeout: (f, ms) => setTimeout(f, ms),
          clearTimeout: (t) => clearTimeout(t as ReturnType<typeof setTimeout>),
        },
      );
      terminals.set(key, { client, sender });
      client.open();
    },
  );
  ipcMain.on('rift:terminal-input', (_e, handle: string, text: string) =>
    terminals.get(String(handle))?.client.write(String(text)),
  );
  ipcMain.on(
    'rift:terminal-resize',
    (_e, handle: string, cols: number, rows: number) =>
      terminals
        .get(String(handle))
        ?.client.resize(size(cols, 80), size(rows, 24)),
  );
  ipcMain.handle('rift:terminal-detach', (_e, handle: string) =>
    detachTerminal(String(handle)),
  );
  ipcMain.handle('riftd:terminal-close', (_e, device: string, id: string) =>
    riftdRequest(
      'POST',
      `${task(String(device ?? ''), String(id))}/terminal/close`,
    ),
  );
  ipcMain.handle('riftd:watch-devices', (_e, ids: string[]) =>
    stream.watch(Array.isArray(ids) ? ids.map(String) : []),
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
