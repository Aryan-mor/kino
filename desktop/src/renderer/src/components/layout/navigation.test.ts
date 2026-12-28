import { expect, it } from "vitest";
import { serviceStateSchema } from "@/features/service/schema";
import { navigation } from "./navigation";

const labels = (state: object) =>
  navigation(serviceStateSchema.parse(state)).map(({ title, items }) => [
    title,
    ...items.map(({ label }) => label),
  ]);

const FULL = {
  local: true,
  sources: true,
  pace: {},
  telegram: { sessions: [{ userId: 1 }] },
};

it("groups every screen", () => {
  expect(labels(FULL)).toEqual([
    ["General", "Overview", "Requests", "Explore", "Home videos"],
    ["Telegram storage", "Channel", "Bots", "Sources", "Mirrors", "Shared library"],
    [
      "Media and automation",
      "Subtitles",
      "Auto-add filter",
      "Rules",
      "Play from this computer",
      "Upload pace",
      "Local files",
    ],
    ["System", "Users", "Accounts", "Logs", "Settings"],
  ]);
});

it("leaves out what this service does not have", () => {
  const shown = labels({}).flat();
  for (const label of ["Sources", "Upload pace", "Local files"]) {
    expect(shown).not.toContain(label);
  }
});

it("marks the screens that need a look", () => {
  const state = serviceStateSchema.parse({ bots: [{ id: 1 }], forum: { error: "no key" } });
  const marked = navigation(state)
    .flatMap(({ items }) => items)
    .filter(({ alert }) => alert === true)
    .map(({ path }) => path);
  expect(marked).toEqual(["/bots", "/shared-library", "/accounts"]);
});
