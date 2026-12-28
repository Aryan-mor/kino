import type { DesktopApi, ServiceRequest } from "@shared/desktop-api";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import type { ReactElement } from "react";
import { vi } from "vitest";

type Answer = (body: unknown, path: string) => { status?: number; body: unknown };

const notUsed = () => Promise.reject(new Error("This test does not expect it."));

/** Puts a made-up service behind the window, and remembers what was asked of it. */
export const fakeService = (
  answers: Record<string, Answer>,
  overrides: Partial<DesktopApi> = {},
) => {
  const asked: ServiceRequest[] = [];
  const desktop: DesktopApi = {
    connection: () =>
      Promise.resolve({ kind: "running", address: "http://test", local: true, version: "1.0.0" }),
    request: (wanted) => {
      asked.push(wanted);
      const [path = ""] = wanted.path.split("?");
      const answer = answers[`${wanted.method} ${path}`]?.(wanted.body, wanted.path);
      return Promise.resolve({ status: answer?.status ?? 200, body: answer?.body ?? {} });
    },
    useRemote: notUsed,
    useLocal: notUsed,
    startService: notUsed,
    installService: notUsed,
    copyCode: notUsed,
    pickFolder: notUsed,
    openLink: notUsed,
    openOnService: notUsed,
    playFile: notUsed,
    info: () => Promise.resolve({ version: "1.0.0", isLinux: false }),
    getUpdateState: () => Promise.resolve({ status: "unsupported", supported: false }),
    checkForUpdates: () => Promise.resolve({ status: "unsupported", supported: false }),
    installUpdate: () => Promise.resolve(),
    setTheme: () => Promise.resolve(),
    onUpdateState: () => () => undefined,
    ...overrides,
  };
  vi.stubGlobal("desktop", desktop);
  return {
    asked,
    /** The bodies sent to one path, in order. */
    sentTo: (path: string) =>
      asked.filter((one) => one.method === "POST" && one.path === path).map(({ body }) => body),
  };
};

export const renderWithQueries = (screen: ReactElement) => {
  // The app does not repeat a failed read either.
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(<QueryClientProvider client={client}>{screen}</QueryClientProvider>);
};

/** Checkboxes measure themselves, and the made-up window of the tests cannot. */
export const fakeResizeObserver = () => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      unobserve = vi.fn();
      disconnect = vi.fn();
    },
  );
};
