import { beforeEach, describe, expect, it, vi } from "vitest";
import { playerCandidates, streamAddress } from "./player";

const session = vi.hoisted(() => ({ request: vi.fn(), serviceAddress: vi.fn() }));

vi.mock("./session", () => session);

const answer = (path: string) => Promise.resolve({ status: 200, body: { path } });

describe("streamAddress", () => {
  beforeEach(() => {
    session.serviceAddress.mockReset().mockReturnValue("http://home:8099");
  });

  it("puts the path on the connected service, with any token", async () => {
    session.request.mockReturnValue(answer("/s/a.b~c/77/9"));

    await expect(streamAddress("x")).resolves.toBe("http://home:8099/s/a.b~c/77/9");
  });

  it("gives nothing to another service than the one that answered", async () => {
    session.request.mockImplementation(() => {
      session.serviceAddress.mockReturnValue("http://other:8099");
      return answer("/s/secret/77/9");
    });

    await expect(streamAddress("x")).rejects.toThrow("changed");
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
