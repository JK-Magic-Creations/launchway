import { act, cleanup, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { operatorSession } from "../access/session.ts";
import { ApiError } from "../api/http.ts";
import { fakeServer, problem } from "../api/testing.server.ts";
import { navigationEvent } from "../kit/Link.tsx";
import { pages } from "../pages/core.ts";
import { asMember, nobody } from "../pages/testing.member.ts";
import { me } from "../pages/testing.operator.ts";
import { App } from "./App.tsx";
import { definePages, match } from "./define.ts";
import { ErrorBoundary } from "./ErrorBoundary.tsx";
import { navigation, pageAt, settingsPages } from "./registry.ts";
import { Params, useParam, usePath } from "./router.ts";
import { SessionMenu } from "./SessionMenu.tsx";
import { applyTheme, nextTheme, savedTheme } from "./theme.ts";
import { useRead } from "./useRead.ts";

const Blank = () => null;

/** An operator is signed in, and no other question is ever answered. */
function operatorServer(rest: () => Promise<unknown> = () => new Promise(() => undefined)): void {
  vi.stubGlobal("fetch", (url: string) => {
    if (url === "/v1/access/me") {
      return Promise.resolve(Response.json(me));
    }
    return url === "/v1/access/member/me" ? Promise.resolve(new Response(null, { status: 401 })) : rest();
  });
}

/** framed draws the application and waits for the frame of who is signed in. */
async function framed(): Promise<void> {
  render(<App />);
  await screen.findByRole("navigation", { name: "Main" });
}

function quietServer(): void {
  vi.stubGlobal("fetch", () => new Promise<Response>(() => undefined));
}

describe("definePages", () => {
  it("accepts pages with distinct addresses", () => {
    expect(definePages([{ path: "/a", title: "A", component: Blank }]).map((p) => p.path)).toEqual(["/a"]);
  });

  it("refuses an address without a slash", () => {
    expect(() => definePages([{ path: "a", title: "A", component: Blank }])).toThrow("does not begin with a slash");
  });

  it("refuses a page in the Organization's part of Settings that anyone may open", () => {
    expect(() =>
      definePages([
        {
          path: "/a",
          title: "A",
          component: Blank,
          settings: { section: "organization", label: "A", icon: "key", description: "A page.", order: 1 },
        },
      ]),
    ).toThrow("the page A is in the Organization's part of Settings and open to others");
    expect(() =>
      definePages([
        {
          path: "/a",
          title: "A",
          component: Blank,
          access: "operator",
          settings: { section: "organization", label: "A", icon: "key", description: "A page.", order: 1 },
        },
      ]),
    ).toThrow("open to others");
  });

  it("refuses a page in Settings whose address changes, unless it says how to build the address", () => {
    expect(() =>
      definePages([
        {
          path: "/a/:slug",
          title: "A",
          component: Blank,
          settings: { section: "installation", label: "A", icon: "key", description: "A page.", order: 1 },
        },
      ]),
    ).toThrow("the page A is in Settings and its address has a part that changes");
    expect(
      definePages([
        {
          path: "/a/:slug",
          title: "A",
          component: Blank,
          settings: {
            section: "installation",
            label: "A",
            icon: "key",
            description: "A page.",
            order: 1,
            address: () => "/a",
          },
        },
      ]),
    ).toHaveLength(1);
  });

  it("refuses a part of an address that is not a name, and a page in the navigation whose address changes", () => {
    expect(() => definePages([{ path: "/a/:1", title: "A", component: Blank }])).toThrow(
      "whose part after a colon is not a name",
    );
    expect(() => definePages([{ path: "/a/:", title: "A", component: Blank }])).toThrow("not a name");
    expect(() =>
      definePages([{ path: "/a/:id", title: "A", component: Blank, nav: { label: "A", icon: "key", order: 1 } }]),
    ).toThrow("the page A is in the navigation and its address has a part that changes");
  });

  it("refuses two patterns that match the same addresses", () => {
    expect(() =>
      definePages([
        { path: "/a/:id", title: "A", component: Blank },
        { path: "/a/:other", title: "B", component: Blank },
      ]),
    ).toThrow("two pages have the address /a/:other");
  });

  it("refuses an address used twice", () => {
    const page = { path: "/a", title: "A", component: Blank };
    expect(() => definePages([page, page])).toThrow("two pages have the address /a");
  });
});

describe("the registry", () => {
  it("holds the pages, lists the navigation in its order and finds a page by address", () => {
    expect(pages.map((p) => p.path)).toEqual([
      "/",
      "/repositories",
      "/repositories/:repository",
      "/pipelines",
      "/new-pipeline",
      "/pipelines/:pipeline",
      "/pipelines/:pipeline/runs/:number",
      "/learn",
      "/api-explorer",
      "/api-explorer/:operation",
      "/settings",
      "/installation",
      "/register",
      "/sign-in",
      "/setup",
      "/organization/sign-in",
      "/sign-in/return/:organization/:connection",
      "/join",
      "/recover",
      "/operator/organizations",
      "/operator/organizations/new",
      "/operator/organizations/:id",
      "/operator/trail",
      "/operator/account",
      "/o/:slug/members",
      "/o/:slug/trail",
      "/stations",
      "/account/ssh-keys",
      "/identity-providers",
      "/delegate",
      "/account/tokens",
      "/deploy-keys",
      "/account",
    ]);
    // A production build has no Projects page, so the sidebar has no Projects entry; the rest of what is listed in Settings is
    // reached from there, not from the sidebar.
    expect(navigation().map((p) => p.nav.label)).toEqual([
      "Home",
      "Repositories",
      "Pipelines",
      "Stations",
      "API",
      "Learn",
      "Settings",
    ]);
    expect(settingsPages().map((p) => `${p.settings.section} ${p.settings.label}`)).toEqual([
      "installation This installation",
      "organization Members",
      "installation Organizations",
      "organization Audit trail",
      "organization Deploy keys",
      "organization Stations",
      "organization Identity providers",
      "installation Installation trail",
      "organization Your account",
      "organization SSH keys",
      "organization Access tokens",
      "installation Your operator account",
    ]);
    expect(pageAt("/sign-in")?.page.title).toBe("Sign in");
    expect(pageAt("/api-explorer/getHealth")?.params).toEqual({ operation: "getHealth" });
    expect(pageAt("/nowhere")).toBeUndefined();
  });

  it("finds a page by its pattern, with the parts of the address it names, and prefers an address written in full", () => {
    expect(pageAt("/operator/organizations/new")).toEqual({
      page: expect.objectContaining({ title: "Create an Organization" }),
      params: {},
    });
    expect(pageAt("/operator/organizations/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b")).toEqual({
      page: expect.objectContaining({ title: "Organization" }),
      params: { id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b" },
    });
    expect(pageAt("/o/acme/members")?.params).toEqual({ slug: "acme" });
    expect(pageAt("/o/acme/trail")?.page.title).toBe("Audit trail");
    expect(pageAt("/o/acme/members/more")).toBeUndefined();
  });
});

describe("match", () => {
  it("fills the parts a pattern names, decoded, and refuses a path of another shape", () => {
    expect(match("/a/:id/b", "/a/x%20y/b")).toEqual({ id: "x y" });
    expect(match("/a/:id", "/a/")).toBeNull();
    expect(match("/a/:id", "/a/b/c")).toBeNull();
    expect(match("/a/:id", "/b/c")).toBeNull();
    expect(match("/a/:id", "/a/%E0%A4%A")).toBeNull();
  });
});

function Shows() {
  return <p>{useParam("id")}</p>;
}

describe("useParam", () => {
  it("gives the part of the address the frame found, and throws for one the page does not have", () => {
    render(
      <Params value={{ id: "seven" }}>
        <Shows />
      </Params>,
    );
    expect(screen.getByText("seven")).toBeTruthy();
    cleanup();
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    render(
      <ErrorBoundary fallback={(e) => <p>{(e as Error).message}</p>}>
        <Shows />
      </ErrorBoundary>,
    );
    expect(screen.getByText("the address of this page has no part :id")).toBeTruthy();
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
  it("draws the page at the address in the frame and names the tab", async () => {
    operatorServer();
    await framed();
    expect(screen.getByRole("heading", { level: 1, name: "Home" })).toBeTruthy();
    expect(document.title).toBe("Home · Launchway");
    expect(screen.getByRole("link", { name: "Home" }).getAttribute("aria-current")).toBe("page");
  });

  it("moves the focus to the heading of a page reached through a link", async () => {
    fakeServer(nobody);
    render(<App />);
    await screen.findByRole("heading", { level: 1, name: "Your code’s runway to production." });
    fireEvent.click(screen.getAllByRole("link", { name: "Sign in" })[0] as HTMLElement);
    const heading = screen.getByRole("heading", { level: 1, name: "Sign in to an Organization" });
    expect(document.activeElement).toBe(heading);
    expect(document.title).toBe("Sign in to an Organization · Launchway");
  });

  it("moves the focus to the heading of a page that is loaded when it is first opened, once it arrives", async () => {
    operatorServer();
    await framed();
    fireEvent.click(screen.getByRole("link", { name: "API" }));
    const heading = await screen.findByRole("heading", { level: 1, name: "API explorer" });
    await waitFor(() => expect(document.activeElement).toBe(heading));
  });

  it("shows the failure page in place of a page that failed, and keeps the frame", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    operatorServer(() => Promise.resolve({}));
    render(<App />);
    expect(await screen.findByRole("heading", { level: 1, name: "This page failed" })).toBeTruthy();
    expect(screen.getByRole("navigation", { name: "Main" })).toBeTruthy();
  });

  it("hands a failure that is not the server's answer, while reading the session, to the boundary", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    vi.stubGlobal("fetch", () => Promise.resolve({}));
    render(
      <ErrorBoundary fallback={() => <p>caught</p>}>
        <App />
      </ErrorBoundary>,
    );
    expect(await screen.findByText("caught")).toBeTruthy();
  });

  it("shows the not-found page for an unknown address", () => {
    quietServer();
    window.history.replaceState(null, "", "/nowhere");
    render(<App />);
    expect(screen.getByRole("heading", { level: 1, name: "Page not found" })).toBeTruthy();
    expect(document.title).toBe("Not found · Launchway");
  });
});

describe("Layout", () => {
  it("opens and closes the navigation on a narrow screen, and closes it when the page changes", async () => {
    operatorServer();
    await framed();
    const menu = screen.getByRole("button", { name: "Menu" });
    const nav = document.getElementById(menu.getAttribute("aria-controls") ?? "");
    expect(menu.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(menu);
    expect(menu.getAttribute("aria-expanded")).toBe("true");
    expect(nav?.className).toBe("side open");
    fireEvent.click(menu);
    expect(nav?.className).toBe("side");
    fireEvent.click(menu);
    fireEvent.click(screen.getByRole("link", { name: "API" }));
    expect(screen.getByRole("button", { name: "Menu" }).getAttribute("aria-expanded")).toBe("false");
  });

  it("moves the focus into the drawer when it opens and back to the menu button when Escape or the scrim closes it", async () => {
    operatorServer();
    await framed();
    const menu = screen.getByRole("button", { name: "Menu" });
    const nav = document.getElementById(menu.getAttribute("aria-controls") ?? "");
    fireEvent.click(menu);
    expect(nav?.contains(document.activeElement)).toBe(true);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(document.activeElement).toBe(menu);
    fireEvent.click(menu);
    expect(nav?.contains(document.activeElement)).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Close the menu" }));
    expect(document.activeElement).toBe(menu);
  });

  it("changes the colors and remembers the choice", async () => {
    operatorServer();
    await framed();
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

describe("what the sidebar and the search list", () => {
  it("lists only pages the viewer can open", async () => {
    const { canOpen } = await import("./viewer.ts");
    const none = { operator: false, member: false, slug: null };
    expect(canOpen(undefined, none)).toBe(true);
    expect(canOpen("member", none)).toBe(false);
    expect(canOpen("member", { ...none, member: true })).toBe(true);
    expect(canOpen("operator", none)).toBe(false);
    expect(canOpen("operator", { ...none, operator: true })).toBe(true);
  });
});

describe("the ways to sign in at the foot of the sidebar", () => {
  const offered = () => ({
    operator: screen.queryByRole("link", { name: "Sign in" }) !== null,
    member: screen.queryByRole("link", { name: "Sign in to an Organization" }) !== null,
  });
  const none = { operator: false, member: false };

  it("are not drawn while the server has not said who is signed in", () => {
    quietServer();
    operatorSession.forget();
    memberSession.forget();
    render(<SessionMenu path="/" />);
    expect(offered()).toEqual(none);
  });

  it("wait for the person's session when the operator is known to be signed out", () => {
    quietServer();
    operatorSession.signedOut();
    memberSession.forget();
    render(<SessionMenu path="/" />);
    expect(offered()).toEqual(none);
  });

  it("are not drawn for a person's session the server failed to answer about", async () => {
    fakeServer({ ...nobody, "GET /v1/access/member/me": problem(503, "unavailable") });
    operatorSession.signedOut();
    memberSession.forget();
    await memberSession.read();
    render(<SessionMenu path="/" />);
    expect(offered()).toEqual(none);
  });

  it("are both drawn once both sessions are signed out", async () => {
    fakeServer(nobody);
    await operatorSession.read();
    await memberSession.read();
    render(<SessionMenu path="/" />);
    expect(offered()).toEqual({ operator: true, member: true });
  });

  it("offer a signed-in member no way to sign in", async () => {
    fakeServer(asMember);
    await operatorSession.read();
    await memberSession.read();
    render(<SessionMenu path="/" />);
    expect(offered()).toEqual(none);
  });
});
