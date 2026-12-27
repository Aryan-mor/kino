import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { Section } from "./page";
import { Pages } from "./pages";

afterEach(cleanup);

it("shows the top of the list when the page is turned", async () => {
  const scrolled = vi.fn();
  Element.prototype.scrollIntoView = scrolled;
  const onPage = vi.fn();
  render(
    <Section>
      <Pages page={1} pages={3} onPage={onPage} />
    </Section>,
  );

  await userEvent.click(screen.getByRole("button", { name: "Next" }));

  expect(scrolled).toHaveBeenCalledWith({ block: "start" });
  expect(onPage).toHaveBeenCalledWith(2);
});
