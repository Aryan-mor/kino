import type { DesktopApi } from "@shared/desktop-api";
import { Channel } from "@shared/desktop-api";
import { contextBridge, ipcRenderer } from "electron";

const api: DesktopApi = {
  connection: () => ipcRenderer.invoke(Channel.Connection),
  request: (request) => ipcRenderer.invoke(Channel.Request, request),
  useRemote: (server) => ipcRenderer.invoke(Channel.UseRemote, server),
  useLocal: () => ipcRenderer.invoke(Channel.UseLocal),
  startService: () => ipcRenderer.invoke(Channel.StartService),
  installService: () => ipcRenderer.invoke(Channel.InstallService),
  copyCode: () => ipcRenderer.invoke(Channel.CopyCode),
  pickFolder: () => ipcRenderer.invoke(Channel.PickFolder),
  openLink: (url) => ipcRenderer.invoke(Channel.OpenLink, url),
  openOnService: (path) => ipcRenderer.invoke(Channel.OpenOnService, path),
  playFile: (id) => ipcRenderer.invoke(Channel.PlayFile, id),
  info: () => ipcRenderer.invoke(Channel.Info),
  getUpdateState: () => ipcRenderer.invoke(Channel.GetUpdateState),
  checkForUpdates: () => ipcRenderer.invoke(Channel.CheckForUpdates),
  installUpdate: () => ipcRenderer.invoke(Channel.InstallUpdate),
  setTheme: (theme) => ipcRenderer.invoke(Channel.SetTheme, theme),
  onUpdateState: (listener) => {
    const wrapped = (_event: unknown, state: Parameters<typeof listener>[0]) => {
      listener(state);
    };
    ipcRenderer.on(Channel.UpdateStateEvent, wrapped);
    return () => {
      ipcRenderer.removeListener(Channel.UpdateStateEvent, wrapped);
    };
  },
};

contextBridge.exposeInMainWorld("desktop", api);
