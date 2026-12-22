import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { MergeBox } from "./MergeBox.tsx";
import { MergeRecord } from "./MergeRecord.tsx";
import type { Blocker, Mergeability } from "./merge.ts";

afterEach(cleanup);

const ready: Mergeability = {
  head: "4f1c2a9d0e7b5c3a1f8e6d4b2a0c9e7f5d3b1a08",
  base: "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567",
  state: "ready",
  can_merge: true,
  blockers: [],
  conflicts: [],
  conflicts_more: false,
  checks_judged: false,
  checks_text: "Results of checks are not judged by this server yet.",
  methods: ["merge", "squash", "rebase"],
  default_method: "merge",
};
const show = (merge: Partial<Mergeability> = {}, onMerge = vi.fn(() => Promise.resolve())) => {
  render(<MergeBox merge={{ ...ready, ...merge }} title="Tax rounding" onMerge={onMerge} onAgain={vi.fn()} />);
  return onMerge;
};
const button = () => screen.queryByRole("button", { name: "Merge pull request" }) as HTMLButtonElement | null;

describe("the merge box", () => {
  it("merges the way chosen, with the message, deleting the branch only when asked", async () => {
    const onMerge = show();
    expect(screen.getByRole("heading", { name: "Ready to merge" })).toBeTruthy();
    expect(screen.getByText("Nothing is in the way.")).toBeTruthy();
    expect(screen.getByText(ready.checks_text)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Squash" }));
    fireEvent.change(screen.getByLabelText("Commit message"), { target: { value: "why" } });
    fireEvent.click(screen.getByRole("checkbox"));
    fireEvent.click(button() as HTMLButtonElement);
    expect(onMerge).toHaveBeenCalledWith({
      head: ready.head,
      method: "squash",
      delete_branch: true,
      title: "Tax rounding",
      body: "why",
    });
    fireEvent.click(screen.getByRole("button", { name: "Rebase" }));
    expect(screen.queryByLabelText("Commit title")).toBeNull();
    await waitFor(() => expect((button() as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(button() as HTMLButtonElement);
    expect(onMerge).toHaveBeenLastCalledWith({ head: ready.head, method: "rebase", delete_branch: true });
  });

  it.each([
    ["a check still running", "waiting", "Waiting", "check", "The test check has not finished."],
    ["a draft", "blocked", "Blocked", "draft", "It is a draft: mark it ready for review."],
    ["a failed rule", "blocked", "Blocked", "approvals", "It needs 1 more approval."],
    ["a branch that is gone", "blocked", "Blocked", "source_gone", "The branch is gone: nothing can be merged."],
    ["a developer into main", "blocked", "Blocked", "permission", "Ask a maintainer to approve or merge."],
    ["a rule not known yet", "blocked", "Blocked", "queue", "It waits in the queue."],
  ] as const)("shows %s, by whom it is to be cleared, and no merge button", (_, state, heading, code, text) => {
    show({ state, can_merge: false, blockers: [{ code: code as Blocker["code"], text, whose: "reviewers" }] });
    expect(screen.getByRole("heading", { name: heading })).toBeTruthy();
    expect(screen.getByText(text)).toBeTruthy();
    expect(screen.getByText("(For the reviewers)")).toBeTruthy();
    expect(button()).toBeNull();
  });

  it("asks to wait while Git looks, and names the files in conflict and that there are more", () => {
    show({ state: "checking", can_merge: false, conflicts: ["a/b.go"], conflicts_more: true });
    expect(screen.getByRole("status").textContent).toContain("Look again");
    expect(screen.getByText("a/b.go")).toBeTruthy();
    expect(screen.getByText("And more than are listed.")).toBeTruthy();
    expect(button()).toBeNull();
  });

  it("offers no button to one who may not merge, nor on a merged or closed one", () => {
    show({ can_merge: false });
    expect(screen.getByText("You may not merge it: ask somebody who may.")).toBeTruthy();
    expect(button()).toBeNull();
    for (const state of ["merged", "closed"] as const) {
      cleanup();
      show({ state, can_merge: false });
      expect(button()).toBeNull();
      expect(screen.queryByRole("list", { name: "What it still needs" })).toBeNull();
    }
  });

  it("says plainly that required checks are not judged, also to one who may not merge", () => {
    show({ can_merge: false, checks_text: "" });
    expect(screen.getByRole("note").textContent).toBe("Required checks are not judged yet.");
    cleanup();
    show({ checks_judged: true, checks_text: "" });
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("offers only the ways the repository allows", () => {
    show({ methods: ["squash"], default_method: "squash" });
    expect(screen.getByRole("button", { name: "Squash" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Rebase" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Merge commit" })).toBeNull();
  });

  it("says why a merge was refused", async () => {
    const refused = new ApiError({
      kind: "conflict",
      status: 409,
      code: "conflict",
      detail: "The head moved.",
      requestId: "req",
      violations: [],
      retryAfter: null,
    });
    show(
      {},
      vi.fn(() => Promise.reject(refused)),
    );
    fireEvent.click(button() as HTMLButtonElement);
    expect(await screen.findByText("It was not merged")).toBeTruthy();
  });

  it("keeps the record of how it was merged", () => {
    const at = "2026-03-01T10:00:00Z";
    render(<MergeRecord method="squash" commit="0123456789abcdef" by="me" at={at} me="me" />);
    expect(screen.getByRole("heading", { name: "Merged" }).closest("section")?.textContent).toContain(
      "Merged by squash as 0123456789, by you",
    );
    cleanup();
    render(<MergeRecord method={undefined} commit={undefined} by="x" at={undefined} me="me" />);
    expect(screen.getByText(/by another person/)).toBeTruthy();
  });
});
