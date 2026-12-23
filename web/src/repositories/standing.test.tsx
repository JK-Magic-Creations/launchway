import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { base, ok, open } from "./testing.pulls.tsx";

afterEach(cleanup);

const tip = (day: string) => ({
  id: "0123456789abcdef0123456789abcdef01234567",
  subject: "kept",
  author: "Ann",
  authored_at: `2026-01-${day}T00:00:00Z`,
});
const branch = (name: string, day: string) => ({ name, kind: "branch", is_default: false, tip: tip(day) });
const list = `GET ${base}/refs?kind=branch&limit=100`;
const tree = { commit: "c", path: "", id: "t", entries: [], truncated: false, last_bounded: false };

describe("a default branch with no commits", () => {
  it("says so, shows the newest other branch and offers to make it the default", async () => {
    await open("/repositories/payments", {
      [list]: ok({ items: [branch("old", "01"), branch("backup/laptop", "09")] }),
      [`GET ${base}/tree?ref=backup%2Flaptop&last_commits=true`]: ok(tree),
    });
    expect(await screen.findByRole("heading", { name: "main has no commits yet" })).toBeTruthy();
    expect(screen.getByText(/The newest other branch is/).textContent).toContain("backup/laptop");
    expect(await screen.findByText("Files on backup/laptop")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Make this the default branch" })).toBeTruthy();
  });

  it("says where the code is when there is one other branch, and on the other screens too", async () => {
    await open("/repositories/payments?tab=branches", { [list]: ok({ items: [branch("topic", "01")] }) });
    expect(await screen.findByText(/The code is on/)).toBeTruthy();
  });
});

describe("an empty repository", () => {
  it("leads from the other screens to the way to push", async () => {
    await open("/repositories/payments?tab=commits", {
      [list]: ok({ items: [] }),
      [`GET ${base}/refs?kind=tag&limit=1`]: ok({ items: [] }),
    });
    expect(await screen.findByRole("link", { name: "How to push to it" })).toBeTruthy();
  });
});

describe("a ref in the address that is not there", () => {
  it("is named, with links to the default branch and the branches", async () => {
    const detail = 'there is no branch, tag or commit "nope"; the default branch is main; the branches are main.';
    await open("/repositories/payments?ref=nope", {
      [list]: ok({ items: [{ ...branch("main", "01"), is_default: true }] }),
      [`GET ${base}/tree?ref=nope&last_commits=true`]: {
        status: 404,
        body: { type: "about:blank", title: "Not found", status: 404, code: "not_found", request_id: "r1", detail },
      },
    });
    expect(await screen.findByRole("heading", { name: "There is no branch, tag or commit “nope”" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "See all branches" }).getAttribute("href")).toBe(
      "/repositories/payments?tab=branches",
    );
    fireEvent.click(screen.getByRole("link", { name: "Open the default branch" }));
  });
});
