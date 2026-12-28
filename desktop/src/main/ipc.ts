import { remoteServerSchema } from "@shared/connection";
import { Channel, serviceRequestSchema, type AppInfo } from "@shared/desktop-api";
import { THEMES } from "@shared/theme";
import { app, BrowserWindow, clipboard, dialog, ipcMain, type IpcMainInvokeEvent } from "electron";
import { z } from "zod";
import { installService, startService } from "./service/launch";
import { playFile } from "./service/player";
import {
  accessCode,
  connect,
  connectLocal,
  connectRemote,
  request,
  serviceAddress,
} from "./service/session";
import { checkForUpdates, getUpdateState, installUpdate } from "./updater";
import { openLink } from "./window/links";
import { windowOrigin } from "./window/main-window";
import { applyTheme } from "./window/title-bar";

type Handler = (argument: unknown, event: IpcMainInvokeEvent) => unknown;

const handle = (channel: string, handler: Handler) => {
  ipcMain.handle(channel, (event, argument: unknown) => {
    if (event.senderFrame?.origin !== windowOrigin()) {
      throw new Error("This page may not use the app.");
    }
    return handler(argument, event);
  });
};

const pickFolder = async (event: IpcMainInvokeEvent) => {
  const window = BrowserWindow.fromWebContents(event.sender);
  if (!window) {
    return null;
  }
  const { filePaths } = await dialog.showOpenDialog(window, {
    properties: ["openDirectory", "createDirectory"],
  });
  return filePaths[0] ?? null;
};

const copyCode = async () => {
  const code = await accessCode();
  if (code === null) {
    throw new Error("The service does not answer.");
  }
  await clipboard.writeText(code);
};

const openOnService = (path: string) => {
  const url = new URL(path, serviceAddress());
  if (url.origin !== new URL(serviceAddress()).origin) {
    throw new Error("Only pages of the service can be opened.");
  }
  return openLink(url.toString());
};

/** Answers the window. Every argument is checked here, because the window is not trusted. */
export const registerHandlers = () => {
  handle(Channel.Connection, connect);
  handle(Channel.Request, (raw) => request(serviceRequestSchema.parse(raw)));
  handle(Channel.UseRemote, (raw) => connectRemote(remoteServerSchema.parse(raw)));
  handle(Channel.UseLocal, connectLocal);
  handle(Channel.StartService, startService);
  handle(Channel.InstallService, installService);
  handle(Channel.CopyCode, copyCode);
  handle(Channel.PickFolder, (_raw, event) => pickFolder(event));
  handle(Channel.OpenLink, (raw) => openLink(z.string().parse(raw)));
  handle(Channel.OpenOnService, (raw) => openOnService(z.string().parse(raw)));
  handle(Channel.PlayFile, (raw) =>
    playFile(
      z
        .string()
        .regex(/^[0-9a-f]{32}$/)
        .parse(raw),
    ),
  );
  handle(Channel.Info, (): AppInfo => ({
    version: app.getVersion(),
    isLinux: process.platform === "linux",
  }));
  handle(Channel.GetUpdateState, getUpdateState);
  handle(Channel.CheckForUpdates, checkForUpdates);
  handle(Channel.InstallUpdate, installUpdate);
  handle(Channel.SetTheme, (raw) => {
    applyTheme(z.enum(THEMES).parse(raw));
  });
};
