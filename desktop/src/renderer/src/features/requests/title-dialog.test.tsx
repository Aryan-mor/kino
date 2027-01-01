import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ConfirmHost } from "@/components/confirm";
import { fakeResizeObserver, fakeService, renderWithQueries } from "@/testing/fake-service";
import { RequestsPage } from "./requests-page";

const ID = "a".repeat(32);
const OTHER_ID = "b".repeat(32);
const READ_INFO = "GET /panel/kino-info";
const READ_REQUESTS = "GET /panel/requests";
const DISCOVER = "GET /panel/discover";
const READ_FILES = "POST /panel/explore/files";
const SAVE_FAVORITE = "POST /panel/explore/favorite";
const SEASONS = "GET /panel/shows/5/seasons";
const SEASON_ONE = "GET /panel/shows/5/seasons/1";
const SPECIALS = "GET /panel/shows/5/seasons/0";
const DELETE_FILE = `DELETE /panel/explore/files/${ID}`;

const file = {
  id: ID,
  name: "Film.2020.1080p.mkv",
  quality: "1080p",
  size: 1_700_000_000,
  seconds: 7200,
  addedAt: "2026-01-31T12:00:00Z",
  audio: ["eng"],
  subtitles: ["fas"],
  extraSubtitles: null,
  deletable: true,
};

const episode = (season: number, id = ID) => ({
  ...file,
  id,
  name: `Show.S0${String(season)}E01.mkv`,
  season,
  episode: 1,
});

const film = { mediaType: "movie", tmdbId: 1, title: "Here Film", inLibrary: true };
const series = { mediaType: "tv", tmdbId: 5, title: "Long Show", inLibrary: true };

const asked = (title: typeof series, more: object = {}) => ({
  ...title,
  id: 7,
  year: 2020,
  seasons: [1],
  status: "available",
  createdAt: "2026-01-31T12:00:00Z",
  ...more,
});

interface Setup {
  found?: object[];
  requests?: object[];
  files?: object[];
  seasons?: object[];
  tmdbConfigured?: boolean;
  /** Answers that replace or add to the usual ones. */
  routes?: Parameters<typeof fakeService>[0];
}

const show = (
  {
    found = [],
    requests = [],
    files = [file],
    seasons = [],
    tmdbConfigured = true,
    routes = {},
  }: Setup,
  overrides: Parameters<typeof fakeService>[1] = {},
) => {
  const service = fakeService(
    {
      [READ_INFO]: () => ({
        body: { standalone: true, tmdbConfigured, library: {}, requests: {}, cache: {} },
      }),
      [READ_REQUESTS]: () => ({ body: { items: requests } }),
      [DISCOVER]: (_body, path) => ({
        body: { items: path.includes("list=trending") ? [] : found, page: 1, pages: 1 },
      }),
      [READ_FILES]: () => ({ body: { items: files } }),
      [SEASONS]: () =>
        tmdbConfigured
          ? { body: { items: seasons, requested: requests.length > 0 } }
          : { status: 404, body: { error: "Kino has no TMDB key" } },
      ...routes,
    },
    overrides,
  );
  renderWithQueries(
    <MemoryRouter>
      <RequestsPage />
      <ConfirmHost />
    </MemoryRouter>,
  );
  return service;
};

const search = async () => {
  await userEvent.type(await screen.findByLabelText("Search for a film or series"), "here");
};

const click = async (name: string | RegExp) => {
  await userEvent.click(await screen.findByRole("button", { name }));
};

beforeEach(fakeResizeObserver);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("shows what a search finds, what is in the library first", async () => {
  show({ found: [{ mediaType: "movie", tmdbId: 2, title: "Missing Film" }, film] });

  await search();

  expect(await screen.findByRole("button", { name: "Request Missing Film" })).toBeDefined();
  expect(screen.getByRole("button", { name: "Play Here Film" })).toBeDefined();
  const titles = screen.getAllByRole("heading", { level: 3 }).map((title) => title.textContent);
  expect(titles).toEqual(["Here Film", "Missing Film"]);
});

it("plays the only file of a film from its card", async () => {
  const playFile = vi.fn(() => Promise.resolve(true));
  show({ found: [film] }, { playFile });

  await search();
  await click("Play Here Film");

  await vi.waitFor(() => {
    expect(playFile).toHaveBeenCalledWith(ID);
  });
  expect(screen.queryByRole("dialog")).toBeNull();
  await click("Files of Here Film");
  expect(await screen.findByRole("button", { name: `Delete ${file.name}` })).toBeDefined();
});

it("lets the person pick when a film has more than one file", async () => {
  const playFile = vi.fn(() => Promise.resolve(true));
  show(
    { found: [film], files: [file, { ...file, id: OTHER_ID, name: "Film.720p.mkv" }] },
    {
      playFile,
    },
  );

  await search();
  await click("Play Here Film");
  await click("Play Film.720p.mkv");

  expect(playFile).toHaveBeenCalledExactlyOnceWith(OTHER_ID);
});

it("opens a film from its request and says what a file holds", async () => {
  show({ requests: [asked({ ...film, title: "Asked Film" }, { seasons: [] })] });

  await click("Asked Film");

  expect(await screen.findByText(/Sound: English · Subtitles in the file: Persian/)).toBeDefined();
});

it("stays on a title whose request leaves the tab it was opened from", async () => {
  let status = "failed";
  show(
    { files: [] },
    {
      request: (wanted) => {
        const bodies: Record<string, object> = {
          "/panel/kino-info": {
            standalone: true,
            tmdbConfigured: true,
            library: {},
            requests: {},
            cache: {},
          },
          "/panel/requests": {
            items: [asked({ ...film, title: "Lost Film" }, { seasons: [], status })],
          },
          "/panel/explore/files": { items: [] },
        };
        if (wanted.path === "/panel/requests/7/again") {
          status = "searching";
        }
        return Promise.resolve({ status: 200, body: bodies[wanted.path] ?? { items: [] } });
      },
    },
  );

  await userEvent.click(await screen.findByRole("tab", { name: /Failed/ }));
  await click("Lost Film");
  await click("Search for Lost Film again");

  expect(await screen.findByText(/Kino is looking for it/)).toBeDefined();
  expect(screen.getByRole("dialog", { name: "Lost Film" })).toBeDefined();
});

it("stays on a title when a later read of the requests fails", async () => {
  let failing = false;
  show(
    {},
    {
      request: (wanted) => {
        const bodies: Record<string, object> = {
          "/panel/kino-info": {
            standalone: true,
            tmdbConfigured: true,
            library: {},
            requests: {},
            cache: {},
          },
          "/panel/requests": {
            items: [asked({ ...film, title: "Asked Film" }, { seasons: [] })],
          },
          "/panel/explore/files": { items: [file] },
        };
        const isList = wanted.method === "GET" && wanted.path === "/panel/requests";
        if (wanted.method === "DELETE") {
          failing = true;
        }
        return Promise.resolve(
          isList && failing
            ? { status: 500, body: { error: "not now" } }
            : { status: 200, body: bodies[wanted.path] ?? { items: [] } },
        );
      },
    },
  );

  await click("Asked Film");
  // Deleting reads the requests again, and that read fails.
  await click(`Delete ${file.name}`);
  await click("Delete");

  // The dialog stays, and says itself that the read failed: the list behind it cannot be seen.
  const dialog = screen.getByRole("dialog", { name: "Asked Film" });
  expect(await within(dialog).findByText("not now")).toBeDefined();
});

it("deletes a file only after a yes, and stays on the title", async () => {
  const service = show({ found: [film] });
  const deletes = () => service.asked.filter((one) => `${one.method} ${one.path}` === DELETE_FILE);

  await search();
  await click("Here Film");
  await click(`Delete ${file.name}`);
  await click("Cancel");
  expect(deletes()).toHaveLength(0);

  await click(`Delete ${file.name}`);
  await click("Delete");

  await vi.waitFor(() => {
    expect(deletes()).toHaveLength(1);
  });
  expect(screen.getByRole("dialog", { name: "Here Film" })).toBeDefined();
});

it("asks for one season without changing whether the show is followed", async () => {
  const service = show({
    found: [series],
    files: [],
    seasons: [{ number: 2, episodes: 6, have: 0, requested: false }],
  });

  await search();
  await click("Seasons of Long Show");
  await click("Request season 2");

  expect(service.sentTo("/panel/requests")).toEqual([
    { mediaType: "tv", tmdbId: 5, title: "Long Show", year: 0, posterPath: "", seasons: [2] },
  ]);
});

it("plays an episode, also of a season TMDB does not list", async () => {
  const playFile = vi.fn(() => Promise.resolve(true));
  show(
    {
      found: [series],
      files: [episode(0, OTHER_ID), episode(1)],
      seasons: [{ number: 1, episodes: 8, have: 1, requested: true }],
      requests: [asked(series, { status: "searching" })],
    },
    { playFile },
  );

  await search();
  await click("Seasons of Long Show");
  const dialog = await screen.findByRole("dialog");
  // A season that is already searched is not asked for again.
  expect(await within(dialog).findByText("1 of 8 episodes in the library")).toBeDefined();
  expect(within(dialog).queryByRole("button", { name: "Request season 1" })).toBeNull();
  await click(/Specials/);
  await click("Play Show.S00E01.mkv");

  expect(playFile).toHaveBeenCalledWith(OTHER_ID);
});

it("lists the episodes a season lacks, in order with those it has", async () => {
  show({
    found: [series],
    files: [{ ...episode(1), episode: 2 }],
    seasons: [{ number: 1, episodes: 3, have: 1, requested: false }],
    routes: {
      [SEASON_ONE]: () => ({
        body: {
          items: [
            { number: 1, name: "Pilot", aired: true },
            // Already among the files, which are read on their own.
            { number: 2, name: "Second", aired: true },
            { number: 3, name: "Finale", aired: false },
          ],
        },
      }),
    },
  });

  await search();
  await click("Seasons of Long Show");
  const dialog = await screen.findByRole("dialog");

  expect(await within(dialog).findByText("Pilot")).toBeDefined();
  const rows = within(dialog)
    .getAllByRole("listitem")
    .map((row) => row.textContent);
  expect(rows).toHaveLength(3);
  expect(rows[0]).toMatch(/S01E01.*Pilot.*Missing/);
  expect(rows[1]).toMatch(/Show\.S01E01\.mkv/);
  expect(rows[2]).toMatch(/S01E03.*Finale.*Not aired yet/);
  expect(within(dialog).queryByText("Second")).toBeNull();
});

it("lists the specials a show lacks", async () => {
  show({
    found: [series],
    files: [episode(0)],
    routes: {
      [SPECIALS]: () => ({
        body: { items: [{ number: 2, name: "Behind the Scenes", aired: true }] },
      }),
    },
  });

  await search();
  await click("Seasons of Long Show");

  expect(await screen.findByText("Behind the Scenes")).toBeDefined();
});

it("asks again for a season whose episodes were removed", async () => {
  show({
    found: [series],
    files: [],
    seasons: [{ number: 1, episodes: 8, have: 0, requested: true }],
    requests: [asked(series, { removed: [{ season: 1, episode: 1 }] })],
  });

  await search();
  await click("Seasons of Long Show");

  expect(await screen.findByRole("button", { name: "Request season 1" })).toBeDefined();
});

it("shows the episodes of a show without a TMDB key", async () => {
  show({ requests: [asked(series)], files: [episode(1)], tmdbConfigured: false });

  await click("Long Show");

  expect(await screen.findByText("Show.S01E01.mkv")).toBeDefined();
});

it("keeps and drops the favorite mark of a title", async () => {
  const user = userEvent.setup();
  const sent: unknown[] = [];
  show({
    found: [film],
    routes: {
      [READ_FILES]: () => ({ body: { items: [], favorite: false } }),
      [SAVE_FAVORITE]: (body) => {
        const { favorite } = body as { favorite: boolean };
        sent.push(body);
        return { body: { favorite } };
      },
    },
  });
  await search();
  await click("Files of Here Film");
  const dialog = await screen.findByRole("dialog", { name: "Here Film" });

  await user.click(await within(dialog).findByRole("button", { name: "Add to favorites" }));
  await user.click(await within(dialog).findByRole("button", { name: "Remove from favorites" }));

  expect(await within(dialog).findByRole("button", { name: "Add to favorites" })).toBeDefined();
  expect(sent).toEqual([
    { type: "movie", tmdb: 1, favorite: true },
    { type: "movie", tmdb: 1, favorite: false },
  ]);
});

it("offers no mark when the service does not say whether there is one", async () => {
  show({ found: [film] });
  await search();
  await click("Files of Here Film");
  const dialog = await screen.findByRole("dialog", { name: "Here Film" });

  expect(await within(dialog).findByRole("button", { name: /^Play / })).toBeDefined();
  expect(within(dialog).queryByRole("button", { name: /favorites/ })).toBeNull();
});

it("keeps the old mark when the service does not save it", async () => {
  const user = userEvent.setup();
  show({
    found: [film],
    routes: {
      [READ_FILES]: () => ({ body: { items: [], favorite: false } }),
      [SAVE_FAVORITE]: () => ({ status: 500, body: { error: "that did not work" } }),
    },
  });
  await search();
  await click("Files of Here Film");
  const dialog = await screen.findByRole("dialog", { name: "Here Film" });

  await user.click(await within(dialog).findByRole("button", { name: "Add to favorites" }));

  await vi.waitFor(() => {
    const add = within(dialog).getByRole("button", { name: "Add to favorites" });
    expect(add.hasAttribute("disabled")).toBe(false);
  });
});
