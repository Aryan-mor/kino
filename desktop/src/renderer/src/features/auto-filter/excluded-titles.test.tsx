import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Outlet, Route, Routes } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { fakeResizeObserver, fakeService, renderWithQueries } from "@/testing/fake-service";
import { AutoFilterPage } from "./auto-filter-page";
import { ExcludedTitles } from "./excluded-titles";

const INFO = "GET /panel/kino-info";
const FILTER = "/panel/auto-filter";
const PATH = `${FILTER}/excluded`;
const BUILT_IN = { standalone: true, library: {}, requests: {}, cache: {} };
const ITEMS = [
  { tmdb: 1, series: false, name: "Film", year: 2025, countries: ["IN"], files: 2 },
  { tmdb: 1, series: true, name: "Show", year: 2024, countries: ["KR"], files: 9 },
  { tmdb: 2, name: "Shared", year: 2023, countries: ["US", "KR"], partner: true, files: 1 },
];

beforeEach(fakeResizeObserver);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("removes only what stays ticked, and starts without shared productions", async () => {
  const service = fakeService({
    [INFO]: () => ({ body: BUILT_IN }),
    [`POST ${PATH}`]: () => ({ body: { items: ITEMS, unchecked: 0 } }),
    [`POST ${PATH}/remove`]: () => ({ body: { removed: 1 } }),
  });
  renderWithQueries(<ExcludedTitles rulesChanged={false} />);

  await userEvent.click(await screen.findByRole("button", { name: "Check the library" }));
  await userEvent.click(await screen.findByRole("checkbox", { name: /^Show/ }));
  await userEvent.click(screen.getByRole("button", { name: "Remove 1 titles" }));

  expect(service.sentTo(`${PATH}/remove`)).toEqual([{ titles: [{ tmdb: 1, series: false }] }]);
});

it("waits until changed rules are saved, because the service goes by the saved ones", async () => {
  const service = fakeService({
    [INFO]: () => ({ body: BUILT_IN }),
    [`GET ${FILTER}`]: () => ({
      body: {
        filter: { countries: { exclude: ["IN"] } },
        configured: true,
        options: { networks: [{ id: "netflix", name: "Netflix" }] },
      },
    }),
    [`POST ${FILTER}`]: (filter) => ({ body: { filter, configured: true } }),
  });
  renderWithQueries(
    <MemoryRouter>
      <Routes>
        <Route element={<Outlet context={{ indexQualities: [], indexSkipCam: false }} />}>
          <Route index element={<AutoFilterPage />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  );
  const check = await screen.findByRole("button", { name: "Check the library" });
  expect(check.hasAttribute("disabled")).toBe(false);
  await userEvent.click(await screen.findByRole("switch", { name: "Allow adult titles" }));
  expect(check.hasAttribute("disabled")).toBe(true);
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await vi.waitFor(() => {
    expect(check.hasAttribute("disabled")).toBe(false);
  });
  expect(service.sentTo(FILTER)).toHaveLength(1);
});

it("is hidden when another media server runs", async () => {
  const service = fakeService({ [INFO]: () => ({ body: { standalone: false } }) });
  renderWithQueries(<ExcludedTitles rulesChanged={false} />);
  await vi.waitFor(() => {
    expect(service.asked).toHaveLength(1);
  });
  expect(screen.queryByRole("button")).toBeNull();
});
