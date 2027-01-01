import { expect, it } from "vitest";
import { telegramLink } from "./telegram-link";

it("links a public channel, group or bot by username", () => {
  expect(telegramLink({ username: "kino_news" })).toBe("https://t.me/kino_news");
  expect(telegramLink({ username: " @kino_news " })).toBe("https://t.me/kino_news");
  expect(telegramLink({ username: "@KinoUploadBot" })).toBe("https://t.me/KinoUploadBot");
  expect(telegramLink({ username: "https://t.me/kino_news" })).toBe("https://t.me/kino_news");
});

it("links an invite code", () => {
  expect(telegramLink({ username: "+AbCdEf123" })).toBe("https://t.me/+AbCdEf123");
});

it("prefers the username over the id", () => {
  expect(telegramLink({ username: "kino", id: -1001234567890 })).toBe("https://t.me/kino");
});

it("links a private channel or group by its -100 id", () => {
  expect(telegramLink({ id: -1001234567890 })).toBe("https://t.me/c/1234567890/1");
  expect(telegramLink({ id: "-1001234567890" })).toBe("https://t.me/c/1234567890/1");
  expect(telegramLink({ username: "", channelId: 1234567890 })).toBe("https://t.me/c/1234567890/1");
});

it("opens one message of a channel", () => {
  expect(telegramLink({ channelId: 1234567890, messageId: 42 })).toBe(
    "https://t.me/c/1234567890/42",
  );
  expect(telegramLink({ username: "kino_news", messageId: 42 })).toBe("https://t.me/kino_news/42");
  expect(telegramLink({ username: "+AbCdEf123", messageId: 42 })).toBe("https://t.me/+AbCdEf123");
});

it("gives nothing for empty or wrong input", () => {
  expect(telegramLink({})).toBeNull();
  expect(telegramLink({ username: "  ", id: 0 })).toBeNull();
  expect(telegramLink({ username: "@" })).toBeNull();
  expect(telegramLink({ username: "a b" })).toBeNull();
  expect(telegramLink({ id: 123456 })).toBeNull();
  expect(telegramLink({ id: -42 })).toBeNull();
  expect(telegramLink({ id: "-100" })).toBeNull();
  expect(telegramLink({ channelId: 0 })).toBeNull();
  expect(telegramLink({ channelId: -5 })).toBeNull();
});
