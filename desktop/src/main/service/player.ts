import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import path from "node:path";
import { z } from "zod";
import { request, serviceAddress } from "./session";

const WINDOWS_PLAYERS = [
  "VideoLAN\\VLC\\vlc.exe",
  "mpv\\mpv.exe",
  "MPC-HC\\mpc-hc64.exe",
  "MPC-BE x64\\mpc-be64.exe",
  "DAUM\\PotPlayer\\PotPlayerMini64.exe",
];
const MAC_PLAYERS = [
  "/Applications/VLC.app/Contents/MacOS/VLC",
  "/Applications/IINA.app/Contents/MacOS/iina-cli",
  "/opt/homebrew/bin/mpv",
  "/usr/local/bin/mpv",
];

/** Where a video player may be, the most likely first. */
export const playerCandidates = (platform: NodeJS.Platform, env: NodeJS.ProcessEnv): string[] => {
  if (platform === "darwin") {
    return MAC_PLAYERS;
  }
  const { join, delimiter } = platform === "win32" ? path.win32 : path.posix;
  const searched = (env.PATH ?? env.Path ?? "").split(delimiter).filter((folder) => folder !== "");
  if (platform !== "win32") {
    return searched.flatMap((folder) => [join(folder, "vlc"), join(folder, "mpv")]);
  }
  const roots = [env.ProgramFiles, env["ProgramFiles(x86)"]].filter((root) => root !== undefined);
  return [
    ...WINDOWS_PLAYERS.flatMap((player) => roots.map((root) => join(root, player))),
    ...searched.flatMap((folder) => [join(folder, "vlc.exe"), join(folder, "mpv.exe")]),
  ];
};

const launch = (program: string, url: string) =>
  new Promise<void>((resolve, reject) => {
    const child = spawn(program, [url], { detached: true, stdio: "ignore" });
    child.once("error", reject);
    child.once("spawn", () => {
      child.unref();
      resolve();
    });
  });

const streamSchema = z.object({ path: z.string().regex(/^\/s\/[\w-]+\/-?\d+\/\d+$/) });
const refusalSchema = z.object({ error: z.string() });

/** The address of a file on the service the app is connected to, which may be another computer. */
const streamAddress = async (id: string) => {
  const { status, body } = await request({
    method: "GET",
    path: `/panel/explore/files/${id}/stream`,
  });
  if (status !== 200) {
    const refusal = refusalSchema.safeParse(body).data?.error;
    throw new Error(refusal ?? "The service does not answer.");
  }
  return new URL(streamSchema.parse(body).path, serviceAddress()).toString();
};

/** Opens a file of the library in a video player. False means this computer has none. */
export const playFile = async (id: string) => {
  const program = playerCandidates(process.platform, process.env).find((found) =>
    existsSync(found),
  );
  if (program === undefined) {
    return false;
  }
  await launch(program, await streamAddress(id));
  return true;
};
