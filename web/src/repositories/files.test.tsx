import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { fakeServer, type Reply } from "../api/testing.server.ts";
import { Params } from "../app/router.ts";
import { asMember } from "../pages/testing.member.ts";
import { ServerRepository } from "./ServerRepository.tsx";

afterEach(() => {
  vi.unstubAllGlobals();
  cleanup();
  window.history.replaceState(null, "", "/");
});

const base = "/v1/organizations/acme/git/repositories/payments";
const id = (n: number) => `${n}`.repeat(40).slice(0, 40);
const entry = (name: string, kind: "file" | "dir") => ({
  name,
  path: name,
  kind,
  mode: "100644",
  id: id(2),
  size: 10,
});
const blob = (path: string, content: string, extra: object = {}) => ({
  commit: id(1),
  path,
  id: id(4),
  mode: "100644",
  kind: "file",
  size: content.length,
  binary: false,
  truncated: false,
  encoding: "utf8",
  content,
  ...extra,
});
const ok = (body: unknown): Reply => ({ status: 200, body });

async function open(address: string, routes: Readonly<Record<string, Reply | readonly Reply[]>>) {
  window.history.replaceState(null, "", address);
  const sent = fakeServer({
    ...asMember,
    [`GET ${base}`]: ok({
      id: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70",
      name: "payments",
      visibility: "private",
      default_branch: "main",
      git_server: "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a01",
      archived: false,
      created_at: "2026-01-01T00:00:00Z",
      updated_at: "2026-01-02T00:00:00Z",
    }),
    [`GET ${base}/refs?kind=branch&limit=100`]: ok({ items: [{ name: "main", is_default: true }] }),
    ...routes,
  });
  await memberSession.read();
  render(
    <Params value={{ repository: "payments" }}>
      <ServerRepository />
    </Params>,
  );
  return sent;
}

const tree = (entries: object[]) =>
  ok({ commit: id(1), id: id(3), path: "", entries, truncated: false, last_bounded: false });

describe("a read-me", () => {
  it("is drawn under the files, the Markdown one first", async () => {
    await open("/repositories/payments", {
      [`GET ${base}/tree?last_commits=true`]: tree([entry("README", "file"), entry("Readme.md", "file")]),
      [`GET ${base}/blob?path=Readme.md`]: ok(blob("Readme.md", "# Payments\n\nRead [the code](a.go).")),
    });
    expect(await screen.findByRole("heading", { name: "Payments" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "the code" }).getAttribute("href")).toBe(
      "/repositories/payments?file=a.go",
    );
  });

  it("that is plain text is shown as it is", async () => {
    await open("/repositories/payments", {
      [`GET ${base}/tree?last_commits=true`]: tree([entry("README", "file")]),
      [`GET ${base}/blob?path=README`]: ok(blob("README", "# not a heading")),
    });
    expect((await screen.findByRole("region", { name: "Text of README" })).textContent).toBe("# not a heading");
  });
});

describe("a file", () => {
  const go = `GET ${base}/blob?path=a.go`;

  it("marks the lines the address points at, and a press with Shift marks a stretch", async () => {
    await open("/repositories/payments?file=a.go#L2", { [go]: ok(blob("a.go", "a\nb\nc\nd\n")) });
    const code = await screen.findByRole("region", { name: "Contents of a.go" });
    const marked = () => [...code.querySelectorAll("li.marked")].map((l) => l.id);
    expect(marked()).toEqual(["L2"]);
    expect(within(code).getByRole("link", { name: "Line 4" }).getAttribute("href")).toBe("#L4");
    fireEvent.click(within(code).getByRole("link", { name: "Line 4" }), { shiftKey: true });
    expect(window.location.hash).toBe("#L2-L4");
    expect(marked()).toEqual(["L2", "L3", "L4"]);
    expect(screen.getByRole("link", { name: "Link to this exact version" }).getAttribute("href")).toBe(
      `/repositories/payments?ref=${id(1)}&file=a.go&as=code#L2-L4`,
    );
  });

  it("is shown as raw text, and downloaded from the server at the version read", async () => {
    await open("/repositories/payments?file=a.go&as=raw", { [go]: ok(blob("a.go", "a <b>\n")) });
    expect((await screen.findByRole("region", { name: "Raw text of a.go" })).textContent).toBe("a <b>\n");
    expect(screen.getByRole("link", { name: "Download this file" }).getAttribute("href")).toBe(
      `${base}/raw?ref=${id(1)}&path=a.go`,
    );
  });

  it("that is binary can be downloaded, and one too large says to clone", async () => {
    await open("/repositories/payments?file=a.go", { [go]: ok(blob("a.go", "", { binary: true })) });
    expect(await screen.findByRole("link", { name: "Download this file" })).toBeTruthy();
    cleanup();
    await open("/repositories/payments?file=a.go", {
      [go]: ok(blob("a.go", "x", { truncated: true, size: 20 * 1024 * 1024 })),
    });
    expect(await screen.findByText(/too large to download here/)).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Download this file" })).toBeNull();
  });

  it("that is Markdown is drawn, and its lines are a choice", async () => {
    await open("/repositories/payments?file=R.md", { [`GET ${base}/blob?path=R.md`]: ok(blob("R.md", "# Hi\n")) });
    expect(await screen.findByRole("heading", { name: "Hi" })).toBeTruthy();
    act(() => {
      const ways = screen.getByRole("navigation", { name: "How the file is shown" });
      fireEvent.click(within(ways).getByRole("link", { name: "Code" }));
    });
    expect(await screen.findByRole("region", { name: "Contents of R.md" })).toBeTruthy();
  });

  it("says who changed each line, a part at a time, with the commit and the version before it", async () => {
    const part = (from: number, to: number) =>
      ok({
        commit: id(1),
        path: "a.go",
        total: 2,
        from,
        to,
        lines: [{ n: from, commit: id(5), text: `line ${from}`, origin: from }],
        commits: [
          { id: id(5), author: "Ann", at: "2026-03-01T10:00:00Z", subject: "Retry", previous: id(6), path: "old.go" },
        ],
      });
    await open("/repositories/payments?file=a.go&as=blame", {
      [go]: ok(blob("a.go", "line 1\nline 2\n")),
      [`GET ${base}/blame?ref=${id(1)}&path=a.go&from=1`]: part(1, 1),
      [`GET ${base}/blame?ref=${id(1)}&path=a.go&from=2`]: part(2, 2),
    });
    const list = await screen.findByRole("list", { name: "Who changed each line of a.go" });
    expect(within(list).getByRole("link", { name: "Retry" }).getAttribute("href")).toBe(
      `/repositories/payments?tab=commits&commit=${id(5)}`,
    );
    expect(
      within(list)
        .getByRole("link", { name: /Before this change/ })
        .getAttribute("href"),
    ).toBe(`/repositories/payments?ref=${id(6)}&file=old.go&as=blame`);
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    expect(await screen.findByRole("link", { name: "Line 2" })).toBeTruthy();
  });

  it("says why a blame could not be read, and reads it again on request", async () => {
    const lines = [{ n: 1, commit: id(5), text: "a", origin: 1 }];
    await open("/repositories/payments?file=a.go&as=blame", {
      [go]: ok(blob("a.go", "a\n")),
      [`GET ${base}/blame?ref=${id(1)}&path=a.go&from=1`]: [
        { status: 500, body: { type: "about:blank", title: "x", status: 500, code: "internal" } },
        ok({ commit: id(1), path: "a.go", total: 1, from: 1, to: 1, lines, commits: [] }),
      ],
    });
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    const list = await screen.findByRole("list", { name: "Who changed each line of a.go" });
    expect(within(list).getByRole("link", { name: "Line 1" }).getAttribute("href")).toBe("#L1");
  });
});
