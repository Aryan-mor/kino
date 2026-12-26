import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ConfirmHost } from "@/components/confirm";
import { fakeResizeObserver, fakeService, renderWithQueries } from "@/testing/fake-service";
import { RulesPage } from "./rules-page";

const PATH = "/panel/rules";
const READ_INFO = "GET /panel/kino-info";
const INFO = { standalone: true, library: {}, requests: {}, cache: {} };
const EVERY_FILE = { titles: "", qualities: [] };
const ACTIONS = [
  { id: "find_subtitle", event: "file.added", ready: true },
  { id: "extract_subtitles", event: "file.added", ready: false },
];
const VIEW = {
  own: false,
  actions: ACTIONS,
  rules: [
    { event: "file.added", action: "find_subtitle", when: EVERY_FILE },
    {
      event: "file.added",
      action: "extract_subtitles",
      when: EVERY_FILE,
      ["skip_languages"]: ["fr"],
    },
  ],
};

const show = (view: object = VIEW) => {
  const service = fakeService({
    [READ_INFO]: () => ({ body: INFO }),
    [`GET ${PATH}`]: () => ({ body: view }),
    [`POST ${PATH}`]: () => ({ body: { ...VIEW, own: true } }),
  });
  renderWithQueries(
    <>
      <RulesPage />
      <ConfirmHost />
    </>,
  );
  return service;
};

beforeEach(fakeResizeObserver);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("saves the whole list with the changed rule", async () => {
  const service = show();
  expect(await screen.findByText(/This needs ffprobe/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Use the defaults" })).toBeNull();

  const [firstSize] = screen.getAllByLabelText("1080p");
  if (firstSize) {
    await userEvent.click(firstSize);
  }
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await vi.waitFor(() => {
    expect(service.sentTo(PATH)).toEqual([
      {
        rules: [
          {
            action: "find_subtitle",
            when: { titles: "", qualities: ["1080"] },
            ["skip_languages"]: [],
          },
          { action: "extract_subtitles", when: EVERY_FILE, ["skip_languages"]: ["fr"] },
        ],
      },
    ]);
  });
  expect(await screen.findByRole("button", { name: "Use the defaults" })).toBeDefined();
});

it("says that nothing is done when every rule is removed", async () => {
  const service = show({ ...VIEW, rules: VIEW.rules.slice(0, 1) });
  await userEvent.click(await screen.findByRole("button", { name: "Remove" }));
  expect(screen.getByText(/Kino does nothing with a file by itself/)).toBeDefined();
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await vi.waitFor(() => {
    expect(service.sentTo(PATH)).toEqual([{ rules: [] }]);
  });
});

it("asks before it deletes the rules a person made", async () => {
  const service = show({ ...VIEW, own: true });
  await userEvent.click(await screen.findByRole("button", { name: "Use the defaults" }));
  expect(service.asked.some(({ method }) => method === "DELETE")).toBe(false);
  await userEvent.click(
    await screen.findByRole("button", { name: "Use the defaults", hidden: false }),
  );
  await vi.waitFor(() => {
    expect(service.asked.some(({ method, path }) => method === "DELETE" && path === PATH)).toBe(
      true,
    );
  });
});
