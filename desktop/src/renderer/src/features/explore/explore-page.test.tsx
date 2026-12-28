import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { ConfirmHost } from "@/components/confirm";
import { fakeService, renderWithQueries } from "@/testing/fake-service";
import { ExplorePage } from "./explore-page";

const ID = "a".repeat(32);
const READ_INFO = "GET /panel/kino-info";
const READ_REQUESTS = "GET /panel/requests";
const READ_LIBRARY = "GET /panel/library";
const READ_FILES = "POST /panel/explore/files";
const DELETE_FILE = `DELETE /panel/explore/files/${ID}`;

const request = (id: number, title: string, mediaType = "movie") => ({
  id,
  mediaType,
  tmdbId: id,
  title,
  year: 2020,
  seasons: [],
  status: "available",
  createdAt: "2026-01-31T12:00:00Z",
});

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

const show = (overrides: Parameters<typeof fakeService>[1] = {}) => {
  const service = fakeService(
    {
      [READ_INFO]: () => ({
        body: { standalone: true, library: {}, requests: {}, cache: {} },
      }),
      [READ_REQUESTS]: () => ({
        // The second one is asked for and not here, and the third is a series of the same number.
        body: {
          items: [request(1, "Here Film"), request(2, "Missing Film"), request(1, "Show", "tv")],
        },
      }),
      [READ_LIBRARY]: () => ({ body: { items: [{ series: false, tmdbId: 1 }] } }),
      [READ_FILES]: () => ({ body: { items: [file] } }),
    },
    overrides,
  );
  renderWithQueries(
    <>
      <ExplorePage />
      <ConfirmHost />
    </>,
  );
  return service;
};

const open = async () => {
  await userEvent.click(await screen.findByRole("button", { name: /Here Film/ }));
  await screen.findByText(file.name);
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("lists only the requests the library has", async () => {
  show();

  expect(await screen.findByText("Here Film")).toBeDefined();
  expect(screen.queryByText("Missing Film")).toBeNull();
  expect(screen.queryByText("Show")).toBeNull();
});

it("shows what a file holds and plays it", async () => {
  const playFile = vi.fn(() => Promise.resolve(true));
  show({ playFile });

  await open();
  expect(screen.getByText(/Sound: English · Subtitles in the file: Persian/)).toBeDefined();
  await userEvent.click(screen.getByRole("button", { name: `Play ${file.name}` }));

  expect(playFile).toHaveBeenCalledWith(ID);
});

it("deletes a file only after a yes", async () => {
  const service = show();
  const deletes = () => service.asked.filter((one) => `${one.method} ${one.path}` === DELETE_FILE);

  await open();
  await userEvent.click(screen.getByRole("button", { name: `Delete ${file.name}` }));
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(deletes()).toHaveLength(0);

  await userEvent.click(screen.getByRole("button", { name: `Delete ${file.name}` }));
  await userEvent.click(screen.getByRole("button", { name: "Delete" }));
  await vi.waitFor(() => {
    expect(deletes()).toHaveLength(1);
  });
});
