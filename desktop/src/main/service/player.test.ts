import { describe, expect, it, vi } from "vitest";
import { playerCandidates } from "./player";

vi.mock("electron", () => ({ app: { getPath: () => "/nowhere", isPackaged: true } }));

describe("playerCandidates", () => {
  it("looks in the program folders of Windows, then in PATH", () => {
    const found = playerCandidates("win32", {
      ProgramFiles: "C:\\Program Files",
      Path: "D:\\tools",
    });

    expect(found[0]).toBe("C:\\Program Files\\VideoLAN\\VLC\\vlc.exe");
    expect(found).toContain("D:\\tools\\mpv.exe");
  });

  it("looks for players in PATH on Linux", () => {
    expect(playerCandidates("linux", { PATH: "/usr/bin" })).toEqual([
      "/usr/bin/vlc",
      "/usr/bin/mpv",
    ]);
  });

  it("looks in the applications of a Mac", () => {
    expect(playerCandidates("darwin", {})[0]).toBe("/Applications/VLC.app/Contents/MacOS/VLC");
  });
});
