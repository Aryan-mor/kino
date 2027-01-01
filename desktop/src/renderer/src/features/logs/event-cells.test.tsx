import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { EventCells } from "./event-cells";

const event = {
  id: 1,
  at: 0,
  action: "edit caption",
  detail: "message 42",
  ok: true,
  error: "",
  messageId: 42,
  channelId: 1234567890,
  username: "",
};

const show = (changes: Partial<typeof event> = {}) =>
  render(
    <table>
      <tbody>
        <tr>
          <EventCells event={{ ...event, ...changes }} />
        </tr>
      </tbody>
    </table>,
  );

afterEach(cleanup);

it("opens the message a line names", () => {
  show();

  expect(screen.getByRole("button", { name: "Open in Telegram" }).dataset.url).toBe(
    "https://t.me/c/1234567890/42",
  );
});

it("offers no link for a line that names no message", () => {
  show({ messageId: 0 });

  expect(screen.queryByRole("button")).toBeNull();
});
