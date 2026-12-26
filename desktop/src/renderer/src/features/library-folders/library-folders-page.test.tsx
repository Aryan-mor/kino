import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ConfirmHost } from "@/components/confirm";
import { fakeResizeObserver, fakeService, renderWithQueries } from "@/testing/fake-service";
import { LibraryFoldersPage } from "./library-folders-page";

const PATH = "/panel/library-folders";
const READ_INFO = "GET /panel/kino-info";
const FILMS = String.raw`D:\Films`;
const SERIES = String.raw`E:\Series`;
const films = { path: FILMS, files: 2, bytes: 1000 };

const show = () => {
  const service = fakeService({
    [READ_INFO]: () => ({
      body: { standalone: true, library: {}, requests: {}, cache: {} },
    }),
    [`GET ${PATH}`]: () => ({ body: { folders: [films], scanned: 1 } }),
    [`POST ${PATH}`]: () => ({
      body: {
        folders: [films, { path: SERIES, files: 0, bytes: 0, error: "this folder does not exist" }],
        scanned: 1,
      },
    }),
  });
  renderWithQueries(
    <MemoryRouter>
      <LibraryFoldersPage />
      <ConfirmHost />
    </MemoryRouter>,
  );
  return service;
};

beforeEach(fakeResizeObserver);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("adds a folder and shows what is wrong with one", async () => {
  const service = show();
  expect(await screen.findByText(FILMS)).toBeDefined();
  await userEvent.click(screen.getByRole("textbox"));
  await userEvent.paste(` ${SERIES} `);
  await userEvent.click(screen.getByRole("button", { name: "Add folder" }));
  expect(await screen.findByText("this folder does not exist")).toBeDefined();
  expect(service.sentTo(PATH)).toEqual([{ add: SERIES }]);
});

it("asks before a folder leaves the library", async () => {
  const service = show();
  await userEvent.click(await screen.findByRole("button", { name: "Remove" }));
  expect(service.sentTo(PATH)).toEqual([]);
  const buttons = await screen.findAllByRole("button", { name: "Remove", hidden: false });
  await userEvent.click(buttons.at(-1) ?? screen.getByRole("button", { name: "Remove" }));
  await vi.waitFor(() => {
    expect(service.sentTo(PATH)).toEqual([{ remove: FILMS }]);
  });
});
