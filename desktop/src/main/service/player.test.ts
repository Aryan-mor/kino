import { describe, expect, it, vi } from "vitest";
import { playerCandidates, streamAddress } from "./player";

const session = vi.hoisted(() => ({ requestFrom: vi.fn() }));

vi.mock("./session", () => session);

describe("streamAddress", () => {
  it("puts the path on the service that answered, with any token", async () => {
    session.requestFrom.mockResolvedValue({
      answer: { status: 200, body: { path: "/s/a.b~c/77/9" } },
      from: "http://home:8099",
    });

    await expect(streamAddress("x")).resolves.toBe("http://home:8099/s/a.b~c/77/9");
  });

  it("says why the service refused", async () => {
    session.requestFrom.mockResolvedValue({
      answer: { status: 404, body: { error: "not in the library" } },
      from: "http://home:8099",
    });

    await expect(streamAddress("x")).rejects.toThrow("not in the library");
  });
});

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
