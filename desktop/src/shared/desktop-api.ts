import { z } from "zod";
import type { Connection, RemoteServer } from "./connection";
import type { Theme } from "./theme";
import type { UpdateState } from "./update-state";

/** The only messages that may pass between the window and the main process. */
export const Channel = {
  Connection: "connection",
  Request: "request",
  UseRemote: "use-remote",
  UseLocal: "use-local",
  StartService: "start-service",
  InstallService: "install-service",
  CopyCode: "copy-code",
  PickFolder: "pick-folder",
  OpenLink: "open-link",
  OpenOnService: "open-on-service",
  Info: "info",
  GetUpdateState: "get-update-state",
  CheckForUpdates: "check-for-updates",
  InstallUpdate: "install-update",
  SetTheme: "set-theme",
  PlayFile: "play-file",
  UpdateStateEvent: "app:update-state",
} as const;

/** The window may only ask the service for its settings API. */
export const serviceRequestSchema = z.object({
  method: z.enum(["GET", "POST", "DELETE"]),
  path: z.string().regex(/^\/(panel|setup)\/[a-z0-9_/-]+(\?[^#]*)?$/),
  body: z.unknown().optional(),
});

export type ServiceRequest = z.infer<typeof serviceRequestSchema>;

/** A null status means the service did not answer. */
export interface ServiceResponse {
  status: number | null;
  body: unknown;
}

export interface AppInfo {
  version: string;
  isLinux: boolean;
}

export interface DesktopApi {
  connection: () => Promise<Connection>;
  request: (request: ServiceRequest) => Promise<ServiceResponse>;
  useRemote: (server: RemoteServer) => Promise<Connection>;
  useLocal: () => Promise<Connection>;
  startService: () => Promise<void>;
  installService: () => Promise<void>;
  copyCode: () => Promise<void>;
  /** The chosen folder, or null when the person closed the dialog. */
  pickFolder: () => Promise<string | null>;
  openLink: (url: string) => Promise<void>;
  /** Opens a page of the service, such as the web player, in the browser. */
  openOnService: (path: string) => Promise<void>;
  /** Opens a file of the library in a video player. False means this computer has none. */
  playFile: (id: string) => Promise<boolean>;
  info: () => Promise<AppInfo>;
  getUpdateState: () => Promise<UpdateState>;
  checkForUpdates: () => Promise<UpdateState>;
  installUpdate: () => Promise<void>;
  /** Gives the window buttons, dialogs and menus the theme chosen in the window. */
  setTheme: (theme: Theme) => Promise<void>;
  /** Listens for updater changes. The returned function stops listening. */
  onUpdateState: (listener: (state: UpdateState) => void) => () => void;
}

export type { UpdateState, UpdateStatus } from "./update-state";
