import { contextBridge, ipcRenderer } from 'electron';

contextBridge.exposeInMainWorld('rift', {
  info: () => ipcRenderer.invoke('riftd:info'),
});
