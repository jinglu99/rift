import { contextBridge, ipcRenderer, type IpcRendererEvent } from 'electron';
import type { Rift } from './rift';

const rift: Rift = {
  info: () => ipcRenderer.invoke('riftd:info'),
  workdirs: () => ipcRenderer.invoke('riftd:workdirs'),
  devices: () => ipcRenderer.invoke('riftd:devices'),
  joinCommand: () => ipcRenderer.invoke('riftd:join-command'),
  copy: (text) => ipcRenderer.invoke('rift:copy', text),
  addWorkdir: () => ipcRenderer.invoke('riftd:add-workdir'),
  createTask: (req) => ipcRenderer.invoke('riftd:create-task', req),
  send: (id, req) => ipcRenderer.invoke('riftd:send', id, req),
  respond: (id, rid, req) => ipcRenderer.invoke('riftd:respond', id, rid, req),
  interrupt: (id) => ipcRenderer.invoke('riftd:interrupt', id),
  setPermissionMode: (id, mode) =>
    ipcRenderer.invoke('riftd:permission-mode', id, mode),
  subscribe: (onNotice, onConnection) => {
    const n = (_e: IpcRendererEvent, v: Parameters<typeof onNotice>[0]) =>
      onNotice(v);
    const c = (_e: IpcRendererEvent, v: Parameters<typeof onConnection>[0]) =>
      onConnection(v);
    ipcRenderer.on('rift:notice', n);
    ipcRenderer.on('rift:connection', c);
    void ipcRenderer.invoke('riftd:subscribe');
    return () => {
      ipcRenderer.off('rift:notice', n);
      ipcRenderer.off('rift:connection', c);
    };
  },
};

contextBridge.exposeInMainWorld('rift', rift);
