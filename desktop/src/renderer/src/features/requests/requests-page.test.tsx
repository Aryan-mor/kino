import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ConfirmHost } from "@/components/confirm";
import { fakeResizeObserver, fakeService, renderWithQueries } from "@/testing/fake-service";
import { RequestsPage } from "./requests-page";
import { TrendingPage } from "./trending-page";

const READ_INFO = "GET /panel/kino-info";
const READ_REQUESTS = "GET /panel/requests";
const DELETE_SEVENTH = "DELETE /panel/requests/7";
const DISCOVER = "GET /panel/discover";
const APPROVE_SEVENTH = "POST /panel/requests/7/approve";
const SEASONS = "GET /panel/shows/5/seasons";
const AGAIN_SEVENTH = "POST /panel/requests/7/again";
const FUTURE_SEVENTH = "POST /panel/requests/7/future";
const SET_APPROVAL = "POST /panel/requests/approval";
const FILES_OF_SIXTH = "POST /panel/movies/6/files";
const TAKE_FOR_SIXTH = "POST /panel/movies/6/take";
const ANOTHER_OF_SIXTH = "POST /panel/movies/6/another";
const LIBRARY_FILES = "POST /panel/explore/files";

const INFO = {
  standalone: true,
  tmdbConfigured: true,
  library: {},
  requests: {},
  cache: {},
};

const isTrending = (path: string) => path.includes("list=trending");

/** Answers a search with these titles, and lists nothing as trending. */
const searched = (items: object[]) => (_body: unknown, path: string) => ({
  body: { items: isTrending(path) ? [] : items, page: 1, pages: 1 },
});

const request = (id: number, title: string, status: string) => ({
  id,
  mediaType: "movie",
  tmdbId: id,
  title,
  year: 2020,
  seasons: [],
  status,
  createdAt: "2026-01-31T12:00:00Z",
});

const show = (answers: Parameters<typeof fakeService>[0], info: object = INFO) => {
  const service = fakeService({ [READ_INFO]: () => ({ body: info }), ...answers });
  renderWithQueries(
    <MemoryRouter initialEntries={["/requests"]}>
      <Routes>
        <Route path="/requests" element={<RequestsPage />} />
        <Route path="/requests/trending/:type" element={<TrendingPage />} />
      </Routes>
      <ConfirmHost />
    </MemoryRouter>,
  );
  return service;
};

const heldFile = () => ({
  body: { items: [{ id: "a".repeat(32), name: "held.mkv", addedAt: "2026-01-31T12:00:00Z" }] },
});

beforeEach(fakeResizeObserver);
// jsdom has no layout, so it cannot scroll.
beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("shows the requests of one status", async () => {
  const items = [request(1, "Waiting Film", "pending"), request(2, "Missing Film", "failed")];
  show({ [READ_REQUESTS]: () => ({ body: { items } }) });

  expect(await screen.findByText("Waiting Film")).toBeDefined();
  await userEvent.click(screen.getByRole("tab", { name: /Failed/ }));

  expect(screen.queryByText("Waiting Film")).toBeNull();
  const row = screen.getByRole("row", { name: /Missing Film/ });
  expect(within(row).getByText("Failed")).toBeDefined();
});

it("approves a request that waits, and turns approval on", async () => {
  const items = [request(7, "Waiting Film", "waiting")];
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items, approvalRequired: false } }),
    [APPROVE_SEVENTH]: () => ({ body: { ok: true } }),
    [SET_APPROVAL]: () => ({ body: { ok: true } }),
  });

  await userEvent.click(
    await screen.findByRole("button", { name: "Approve the request for Waiting Film" }),
  );
  await userEvent.click(screen.getByRole("switch", { name: "Approve requests of other users" }));

  expect(service.asked.some(({ path }) => path === "/panel/requests/7/approve")).toBe(true);
  expect(service.sentTo("/panel/requests/approval")).toEqual([{ required: true }]);
});

it("deletes a request only after asking", async () => {
  let items = [request(7, "Waiting Film", "pending")];
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items } }),
    [DELETE_SEVENTH]: () => {
      items = [];
      return { body: { ok: true } };
    },
  });
  const deletions = () => service.asked.filter(({ method }) => method === "DELETE");

  await userEvent.click(
    await screen.findByRole("button", { name: "Delete the request for Waiting Film" }),
  );
  expect(deletions()).toEqual([]);
  await userEvent.click(await screen.findByRole("button", { name: "Delete" }));

  expect(await screen.findByText(/No requests here/)).toBeDefined();
  expect(deletions()).toHaveLength(1);
});

it("searches for a title and requests it with the keys the service reads", async () => {
  const found = {
    mediaType: "movie",
    tmdbId: 5,
    title: "New Film",
    year: 2024,
    posterPath: "/p.jpg",
  };
  const owned = { mediaType: "movie", tmdbId: 6, title: "Owned Film", inLibrary: true };
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items: [] } }),
    [DISCOVER]: searched([found, owned]),
    [LIBRARY_FILES]: heldFile,
  });

  await userEvent.type(await screen.findByLabelText("Search for a film or series"), "new & #1");
  await userEvent.click(await screen.findByRole("button", { name: "Request New Film" }));

  expect(service.sentTo("/panel/requests")).toEqual([found]);
  // A film in the library is not requested again, it is offered another file.
  expect(screen.queryByRole("button", { name: "Request Owned Film" })).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Owned Film" }));
  expect(
    await screen.findByRole("button", { name: "Find another file of Owned Film" }),
  ).toBeDefined();
  expect(screen.getByRole("button", { name: "Find a new version of Owned Film" })).toBeDefined();
  const searches = service.asked.filter(
    ({ path }) => path.startsWith("/panel/discover") && !isTrending(path),
  );
  expect(searches[0]?.path).toBe("/panel/discover?query=new+%26+%231&type=all&page=1");
});

it("adds the picked file of a film that is in the library", async () => {
  const owned = { mediaType: "movie", tmdbId: 6, title: "Owned Film", inLibrary: true };
  const file = (id: string, name: string, more: object = {}) => ({ id, name, size: 1e9, ...more });
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items: [] } }),
    [DISCOVER]: searched([owned]),
    [LIBRARY_FILES]: heldFile,
    [FILES_OF_SIXTH]: () => ({
      body: { items: [file("1-2", "better.mkv"), file("1-3", "held.mkv", { have: true })] },
    }),
    [TAKE_FOR_SIXTH]: () => ({ body: { ok: true } }),
  });

  await userEvent.type(await screen.findByLabelText("Search for a film or series"), "owned");
  await userEvent.click(await screen.findByRole("button", { name: "Owned Film" }));
  await userEvent.click(
    await screen.findByRole("button", { name: "Find another file of Owned Film" }),
  );
  await userEvent.click(await screen.findByRole("button", { name: "Add better.mkv" }));

  expect(screen.queryByRole("button", { name: "Add held.mkv" })).toBeNull();
  expect(service.sentTo("/panel/movies/6/take")).toEqual([{ id: "1-2" }]);
});

it("searches anew for a film that is here, from its request", async () => {
  const items = [
    request(6, "Owned Film", "available"),
    { ...request(8, "Removed Film", "available"), gone: true },
    { ...request(9, "Owned Show", "available"), mediaType: "tv" },
    request(10, "Busy Film", "searching"),
  ];
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items } }),
    [ANOTHER_OF_SIXTH]: () => ({ body: { ok: true } }),
  });

  await userEvent.click(
    await screen.findByRole("button", { name: "Find a new version of Owned Film" }),
  );

  expect(service.asked.some(({ path }) => path === "/panel/movies/6/another")).toBe(true);
  expect(
    screen.queryByRole("button", { name: /new version of (Removed|Owned Show|Busy)/ }),
  ).toBeNull();
});

it("offers no new search for a film that is being searched anew", async () => {
  const owned = { mediaType: "movie", tmdbId: 6, title: "Owned Film", inLibrary: true };
  show({
    [DISCOVER]: searched([{ ...owned, requestStatus: "searching" }]),
    [READ_REQUESTS]: () => ({ body: { items: [request(6, "Owned Film", "searching")] } }),
    [LIBRARY_FILES]: heldFile,
  });

  await userEvent.type(await screen.findByLabelText("Search for a film or series"), "owned");
  const results = await screen.findByRole("heading", { level: 3, name: "Owned Film" });
  await userEvent.click(within(results).getByRole("button"));

  expect(
    await screen.findByRole("button", { name: "Find another file of Owned Film" }),
  ).toBeDefined();
  expect(screen.queryByRole("button", { name: "Find a new version of Owned Film" })).toBeNull();
});

it("lists what is trending, films before series", async () => {
  const film = { mediaType: "movie", tmdbId: 11, title: "Hot Film" };
  const series = { mediaType: "tv", tmdbId: 12, title: "Hot Series" };
  show({
    [READ_REQUESTS]: () => ({ body: { items: [] } }),
    [DISCOVER]: (_body, path) => ({
      body: { items: [path.includes("type=movie") ? film : series] },
    }),
  });

  expect(await screen.findByRole("button", { name: "Request Hot Film" })).toBeDefined();
  expect(await screen.findByRole("button", { name: "Request Hot Series" })).toBeDefined();
  const titles = screen.getAllByRole("heading", { level: 3 }).map((title) => title.textContent);
  expect(titles).toEqual(["Hot Film", "Hot Series"]);
});

it("shows six of what is trending, and the rest page by page", async () => {
  const films = Array.from({ length: 8 }, (_, i) => ({
    mediaType: "movie",
    tmdbId: i + 1,
    title: `Hot ${String(i + 1)}`,
  }));
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items: [] } }),
    [DISCOVER]: (_body, path) => ({
      body: { items: path.includes("type=movie") ? films : [], page: 1, pages: 2 },
    }),
  });

  expect(await screen.findByRole("heading", { name: "Hot 6" })).toBeDefined();
  expect(screen.queryByRole("heading", { name: "Hot 7" })).toBeNull();
  await userEvent.click(screen.getByRole("link", { name: "See more: Trending films" }));
  expect(await screen.findByRole("heading", { name: "Hot 8" })).toBeDefined();
  await userEvent.click(screen.getByRole("button", { name: "Next" }));
  expect(service.asked.at(-1)?.path).toBe("/panel/discover?query=&type=movie&list=trending&page=2");
});

it("reads a trending list again after it failed", async () => {
  let failing = true;
  show({
    [READ_REQUESTS]: () => ({ body: { items: [] } }),
    [DISCOVER]: (_body, path) => {
      if (!path.includes("type=movie")) {
        return { body: { items: [] } };
      }
      return failing
        ? { status: 500, body: { error: "TMDB could not be reached" } }
        : { body: { items: [{ mediaType: "movie", tmdbId: 11, title: "Hot Film" }] } };
    },
  });

  const again = await screen.findByRole("button", { name: "Try again" });
  failing = false;
  await userEvent.click(again);
  expect(await screen.findByRole("heading", { name: "Hot Film" })).toBeDefined();
});

it("requests a new season of a show and not the ones it has", async () => {
  const found = { mediaType: "tv", tmdbId: 5, title: "New Show", year: 2024, posterPath: "/p.jpg" };
  const items = [
    { number: 1, episodes: 8, have: 8, requested: true },
    { number: 2, episodes: 6, have: 0, requested: false },
  ];
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items: [] } }),
    [DISCOVER]: searched([
      { ...found, inLibrary: true, requestStatus: "available", newSeason: true },
    ]),
    [SEASONS]: () => ({ body: { items, requested: true, future: false } }),
  });

  await userEvent.type(await screen.findByLabelText("Search for a film or series"), "new");
  await userEvent.click(
    await screen.findByRole("button", { name: "Request a new season of New Show" }),
  );
  await userEvent.click(await screen.findByRole("button", { name: "Choose seasons" }));
  await userEvent.click(await screen.findByRole("checkbox", { name: "Also future seasons" }));
  await userEvent.click(screen.getByRole("button", { name: "Request" }));

  expect(service.sentTo("/panel/requests")).toEqual([{ ...found, seasons: [2], future: true }]);
});

it("gets removed episodes again and follows a show", async () => {
  const series = {
    ...request(7, "Kept Show", "available"),
    mediaType: "tv",
    seasons: [1],
    gone: true,
    removed: [{ season: 1, episode: 4 }],
  };
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items: [series, request(8, "Kept Film", "available")] } }),
    [AGAIN_SEVENTH]: () => ({ body: { ok: true } }),
    [FUTURE_SEVENTH]: () => ({ body: { ok: true } }),
  });

  expect(await screen.findByText("Removed: S01E04")).toBeDefined();
  expect(screen.queryByRole("button", { name: /Kept Film again/ })).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Get Kept Show again" }));
  await userEvent.click(screen.getByRole("checkbox", { name: "Also future seasons" }));

  expect(service.asked.some(({ path }) => path === "/panel/requests/7/again")).toBe(true);
  expect(service.sentTo("/panel/requests/7/future")).toEqual([{ future: true }]);
});

it("searches again by hand only for what was not found", async () => {
  const items = [
    request(7, "Missing Film", "failed"),
    request(8, "Busy Film", "searching"),
    request(9, "Queued Film", "pending"),
  ];
  const service = show({
    [READ_REQUESTS]: () => ({ body: { items } }),
    [AGAIN_SEVENTH]: () => ({ body: { ok: true } }),
  });

  await userEvent.click(
    await screen.findByRole("button", { name: "Search for Missing Film again" }),
  );

  expect(screen.queryByRole("button", { name: /(Busy|Queued) Film again/ })).toBeNull();
  expect(service.asked.some(({ path }) => path === "/panel/requests/7/again")).toBe(true);
});

it("says what is missing without a TMDB key", async () => {
  show({ [READ_REQUESTS]: () => ({ body: { items: [] } }) }, { ...INFO, tmdbConfigured: false });
  expect(await screen.findByText(/TMDB_API_KEY/)).toBeDefined();
  expect(screen.queryByLabelText("Search for a film or series")).toBeNull();
});

it("asks for no requests from a service with another media server", async () => {
  const service = show({}, { standalone: false });
  expect(await screen.findByText(/another media server/)).toBeDefined();
  expect(service.asked.some(({ path }) => path === "/panel/requests")).toBe(false);
});
