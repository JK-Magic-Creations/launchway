import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { navigationEvent } from "../kit/Link.tsx";
import { useNavigation, usePage } from "./access.ts";
import { App } from "./App.tsx";
import { compose, defineModule } from "./define.ts";
import { ErrorBoundary } from "./ErrorBoundary.tsx";
import { pages } from "./modules.ts";
import { usePath } from "./router.ts";
import { applyTheme, nextTheme, savedTheme } from "./theme.ts";
import { useRead } from "./useRead.ts";

const Blank = () => null;

function quietServer(): void {
  vi.stubGlobal("fetch", () => new Promise<Response>(() => undefined));
}

describe("defineModule and compose", () => {
  it("accept pages with distinct addresses", () => {
    const m = defineModule({ name: "m", pages: [{ path: "/a", title: "A", access: "public", component: Blank }] });
    expect(compose([m]).map((p) => p.path)).toEqual(["/a"]);
  });

  it("refuse an address without a slash", () => {
    expect(() =>
      defineModule({ name: "m", pages: [{ path: "a", title: "A", access: "public", component: Blank }] }),
    ).toThrow("does not begin with a slash");
  });

  it("refuse an address used twice in a part", () => {
    const page = { path: "/a", title: "A", access: "public", component: Blank } as const;
    expect(() => defineModule({ name: "m", pages: [page, page] })).toThrow("two pages have the address /a");
  });

  it("refuse an address two parts claim", () => {
    const page = { path: "/a", title: "A", access: "public", component: Blank } as const;
    expect(() =>
      compose([
        { name: "one", pages: [page] },
        { name: "two", pages: [page] },
      ]),
    ).toThrow("claimed by one and by two");
  });

  it("hold the core's pages", () => {
    expect(pages.map((p) => p.path)).toEqual(["/", "/installation", "/sign-in"]);
  });
});

describe("access", () => {
  it("lists the navigation in its order and finds a page by address", () => {
    expect(renderHook(() => useNavigation()).result.current.map((p) => p.nav?.label)).toEqual([
      "Home",
      "This installation",
    ]);
    expect(renderHook(() => usePage("/sign-in")).result.current?.title).toBe("Sign in");
    expect(renderHook(() => usePage("/nowhere")).result.current).toBeUndefined();
  });
});

describe("usePath", () => {
  it("follows a move and drops a trailing slash", () => {
    const { result } = renderHook(() => usePath());
    expect(result.current).toBe("/");
    act(() => {
      window.history.pushState(null, "", "/installation/");
      window.dispatchEvent(new Event(navigationEvent));
    });
    expect(result.current).toBe("/installation");
    act(() => {
      window.history.pushState(null, "", "/sign-in");
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    expect(result.current).toBe("/sign-in");
  });
});

describe("theme", () => {
  it("keeps a light or dark choice and forgets the system's", () => {
    expect(savedTheme()).toBe("system");
    applyTheme("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(savedTheme()).toBe("dark");
    applyTheme("system");
    expect(document.documentElement.dataset.theme).toBeUndefined();
    expect(savedTheme()).toBe("system");
  });

  it("goes round system, light, dark", () => {
    expect([nextTheme("system"), nextTheme("light"), nextTheme("dark")]).toEqual(["light", "dark", "system"]);
  });
});

const answer42 = () => Promise.resolve(42);
const forbidden = new ApiError({
  kind: "forbidden",
  status: 403,
  code: null,
  detail: null,
  requestId: null,
  violations: [],
  retryAfter: null,
});
const refuse = () => Promise.reject(forbidden);
const breakDown = () => Promise.reject(new Error("broken"));

function Thrower(): never {
  throw undefined;
}

function Reader() {
  useRead(breakDown);
  return <p>reading</p>;
}

describe("useRead", () => {
  it("is loading, then done", async () => {
    const { result } = renderHook(() => useRead(answer42));
    expect(result.current.state).toBe("loading");
    await waitFor(() => expect(result.current).toEqual({ state: "done", value: 42 }));
  });

  it("holds the server's error", async () => {
    const { result } = renderHook(() => useRead(refuse));
    await waitFor(() => expect(result.current).toEqual({ state: "failed", error: forbidden }));
  });

  it("throws any other error on to the boundary", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    render(
      <ErrorBoundary fallback={(e) => <p>caught {(e as Error).message}</p>}>
        <Reader />
      </ErrorBoundary>,
    );
    expect(await screen.findByText("caught broken")).toBeTruthy();
  });

  it("drops an answer that came after the reader left", async () => {
    let finish: (v: number) => void = () => undefined;
    let fail: (e: unknown) => void = () => undefined;
    const late = () =>
      new Promise<number>((r) => {
        finish = r;
      });
    const lateFailure = () =>
      new Promise<number>((_, r) => {
        fail = r;
      });
    const first = renderHook(() => useRead(late));
    first.unmount();
    finish(1);
    const second = renderHook(() => useRead(lateFailure));
    second.unmount();
    fail(new Error("late"));
    await Promise.resolve();
    expect(first.result.current.state).toBe("loading");
    expect(second.result.current.state).toBe("loading");
  });
});

describe("ErrorBoundary", () => {
  it("shows the fallback when drawing fails, even for something thrown that is not an error", () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    render(
      <ErrorBoundary fallback={(e) => <p>fallback {String(e)}</p>}>
        <Thrower />
      </ErrorBoundary>,
    );
    expect(screen.getByText("fallback Error: unknown failure")).toBeTruthy();
  });
});

describe("App", () => {
  it("draws the page at the address in the frame and names the tab", () => {
    quietServer();
    render(<App />);
    expect(screen.getByRole("heading", { level: 1, name: "Home" })).toBeTruthy();
    expect(document.title).toBe("Home · Launchway");
    expect(screen.getByRole("link", { name: "Home" }).getAttribute("aria-current")).toBe("page");
  });

  it("moves the focus to the heading of a page reached through a link", () => {
    quietServer();
    render(<App />);
    fireEvent.click(screen.getByRole("link", { name: "Signed out" }));
    const heading = screen.getByRole("heading", { level: 1, name: "Sign in" });
    expect(document.activeElement).toBe(heading);
    expect(document.title).toBe("Sign in · Launchway");
  });

  it("shows the failure page in place of a page that failed, and keeps the frame", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    vi.stubGlobal("fetch", () => Promise.resolve({}));
    render(<App />);
    expect(await screen.findByRole("heading", { level: 1, name: "This page failed" })).toBeTruthy();
    expect(screen.getByRole("navigation", { name: "Main" })).toBeTruthy();
  });

  it("shows the not-found page for an unknown address", () => {
    window.history.replaceState(null, "", "/nowhere");
    render(<App />);
    expect(screen.getByRole("heading", { level: 1, name: "Page not found" })).toBeTruthy();
    expect(document.title).toBe("Not found · Launchway");
  });
});

describe("Layout", () => {
  it("opens and closes the navigation on a narrow screen, and closes it when the page changes", () => {
    quietServer();
    render(<App />);
    const menu = screen.getByRole("button", { name: "Menu" });
    const nav = document.getElementById(menu.getAttribute("aria-controls") ?? "");
    expect(menu.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(menu);
    expect(menu.getAttribute("aria-expanded")).toBe("true");
    expect(nav?.className).toBe("side open");
    fireEvent.click(menu);
    expect(nav?.className).toBe("side");
    fireEvent.click(menu);
    fireEvent.click(screen.getByRole("link", { name: "This installation" }));
    expect(screen.getByRole("button", { name: "Menu" }).getAttribute("aria-expanded")).toBe("false");
  });

  it("changes the colors and remembers the choice", () => {
    quietServer();
    render(<App />);
    fireEvent.click(screen.getByRole("button", { name: "Colors: System colors. Change" }));
    expect(document.documentElement.dataset.theme).toBe("light");
    fireEvent.click(screen.getByRole("button", { name: "Colors: Light. Change" }));
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(screen.getByRole("button", { name: "Colors: Dark. Change" })).toBeTruthy();
  });

  it("skips to the content", () => {
    quietServer();
    render(<App />);
    const skip = screen.getByRole("link", { name: "Skip to content" });
    expect(document.getElementById((skip.getAttribute("href") ?? "").slice(1))?.tagName).toBe("MAIN");
  });
});
